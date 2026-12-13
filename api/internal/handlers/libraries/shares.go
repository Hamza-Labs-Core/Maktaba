package libraries

// The picker's network shares: a place that is a share's mount point says whether
// the share is connected. A dropped mount leaves its empty folder behind, which
// would otherwise list as a folder with nothing in it. The picker offers to connect
// it again (POST /api/cluster/storage/remount, the machine's worker mounts it) or,
// where the worker cannot, shows the command to run.

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/libpaths"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/safego"
)

const (
	shareConnected    = "connected"
	shareDisconnected = "disconnected"
	shareNotAnswering = "not_answering"
)

// PlaceShare is the network share behind a place.
type PlaceShare struct {
	State string `json:"state"` // connected, disconnected, not_answering
	// Network is an added network folder (it can be forgotten), not a path map's.
	Network bool              `json:"network"`
	Mount   *cluster.MountDef `json:"mount"`
	// Supported: the server connects it by itself; Code says why not (no_definition:
	// its address is not known yet).
	Supported bool   `json:"supported"`
	Code      string `json:"code"`
	// Command is what to run on the server instead.
	Command string `json:"command,omitempty"`
	// Request is the latest request to connect it, with its outcome.
	Request *cluster.RemountRequest `json:"request"`
}

// NetworkOffer is whether a network folder can be added on this machine.
type NetworkOffer struct {
	Available bool   `json:"available"`
	Code      string `json:"code"`
	// Auto: dropped shares are connected again by themselves.
	Auto bool `json:"auto"`
}

// PlacesResponse is GET /api/libraries/folders with no path.
type PlacesResponse struct {
	Places  []Place      `json:"places"`
	Network NetworkOffer `json:"network"`
}

// networkShares is what the home's worker and its settings say of the shares.
type networkShares struct {
	offer    NetworkOffer
	mounting cluster.HomeMounting
	defs     map[string]cluster.MountDef // by clean, lower-case folder
	mapped   map[string]bool             // the path map's folders, the same way
	folders  []string                    // the shares' folders, beside the path map's own
	request  *cluster.RemountRequest
}

func folderKey(local string) string { return strings.ToLower(filepath.Clean(local)) }

// networkShares reads the settings; a home without them (an older schema) has no
// shares to tell of, and the picker works as before.
func (h *Handler) networkShares(ctx context.Context) networkShares {
	n := networkShares{defs: map[string]cluster.MountDef{}, mapped: map[string]bool{}}
	var report sql.NullString
	_ = h.DB.QueryRowContext(ctx, `SELECT storage FROM instance_identity WHERE id = 1`).Scan(&report)
	var pathMap map[string]string
	n.mounting, pathMap = cluster.ParseMounting([]byte(report.String))
	shares, _ := cluster.ReadShares(ctx, h.DB, cluster.HomeMachine)
	n.request = shares.Request
	n.offer = NetworkOffer{Available: n.mounting.Root != "", Code: n.mounting.Code, Auto: shares.Auto}
	for _, p := range libpaths.Pairs() {
		n.mapped[folderKey(p.Local)] = true
	}
	// the worker's own map: an admin's override is not in the server's settings file
	for _, local := range pathMap {
		n.mapped[folderKey(local)] = true
	}
	for _, d := range shares.Mounts {
		// only a folder the worker would mount is a place
		if n.mapped[folderKey(d.Local)] || d.Origin == "admin" && cluster.IsNetworkFolder(d.Local, n.mounting.Root) {
			n.defs[folderKey(d.Local)] = d
			n.folders = append(n.folders, d.Local)
		}
	}
	return n
}

// share is the place's share (nil: an ordinary folder) and whether it is a place at
// all: a folder that cannot be opened is one only as a share that can come back.
func (n networkShares) share(local string, l lookState, roots []string) (*PlaceShare, bool) {
	k := folderKey(local)
	def, defined := n.defs[k]
	if !defined && !n.mapped[k] {
		return nil, l == lookFiles || l == lookEmpty || l == lookMounted
	}
	s := &PlaceShare{Network: defined && !n.mapped[k], Supported: n.mounting.Supported, Code: n.mounting.Code}
	switch l {
	case lookFiles:
		return nil, true // a folder of this machine, whatever was mounted there before
	case lookMounted:
		s.State = shareConnected
	case lookHung:
		s.State = shareNotAnswering
	case lookMissing, lookEmpty:
		if !defined && !holdsLibrary(local, roots) {
			return nil, l == lookEmpty
		}
		s.State = shareDisconnected
	default:
		return nil, false
	}
	if defined {
		s.Mount = &def
	} else {
		s.Supported = false
		if n.mounting.Supported {
			s.Code = "no_definition"
		}
	}
	if s.State == shareDisconnected {
		if r := n.request; r != nil && folderKey(r.Local) == k {
			s.Request = r
		}
		if defined && !s.Supported {
			root := s.Code == "needs_root" || s.Code == "container"
			s.Command = cluster.MountCommand(&def, root)
			if s.Command != "" && l == lookMissing {
				s.Command = cluster.MkdirCommand(&def, root) + " && " + s.Command
			}
		}
	}
	return s, true
}

func holdsLibrary(local string, roots []string) bool {
	for _, r := range roots {
		if r == local || strings.HasPrefix(r, strings.TrimSuffix(local, string(filepath.Separator))+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// shareOf is the share local is in: the innermost place's that has one.
func shareOf(local string, places []Place) *PlaceShare {
	var best *Place
	for i, p := range places {
		if p.Share != nil && insidePlaces(local, places[i:i+1]) && (best == nil || len(p.LocalPath) > len(best.LocalPath)) {
			best = &places[i]
		}
	}
	if best == nil {
		return nil
	}
	return best.Share
}

type lookState int

const (
	lookNothing lookState = iota // not a folder, or not readable here
	lookMissing
	lookEmpty
	lookFiles
	lookMounted
	lookHung // did not answer in time, or a dead mount's error
)

// placeLookTimeout bounds the look at every place together. A variable for the tests.
var placeLookTimeout = 2 * time.Second

// lookFolder looks at one folder. A variable so the tests can stand in a dead mount.
var lookFolder = func(local string) lookState {
	fi, err := os.Stat(local)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return lookMissing
	case errors.Is(err, fs.ErrPermission):
		return lookNothing
	case err != nil:
		return lookHung
	case !fi.IsDir():
		return lookNothing
	case isMountPoint(local, fi):
		return lookMounted
	}
	f, err := os.Open(local) //nolint:gosec // one of the picker's own places
	if err != nil {
		return lookFiles // there, and opening it says why it cannot be read
	}
	defer f.Close()
	for {
		names, err := f.Readdirnames(16)
		for _, name := range names {
			if !leftOver(name) {
				return lookFiles
			}
		}
		if errors.Is(err, io.EOF) {
			return lookEmpty
		}
		if err != nil {
			return lookFiles
		}
	}
}

// leftOver is a file that does not make an empty mount point a folder with files:
// Finder's, and the storage check's own write probe.
func leftOver(name string) bool {
	return name == ".DS_Store" || strings.HasPrefix(name, ".maktaba-") && strings.HasSuffix(name, ".tmp")
}

// look is one look at a folder; state is set before done is closed.
type look struct {
	done  chan struct{}
	state lookState
}

// looking are the looks that have not come back: a dead mount holds one goroutine,
// and every page that asks meanwhile waits for that one.
var looking = struct {
	sync.Mutex
	at map[string]*look
}{at: map[string]*look{}}

func startLook(local string) *look {
	looking.Lock()
	defer looking.Unlock()
	if l := looking.at[local]; l != nil {
		return l
	}
	l := &look{done: make(chan struct{})}
	looking.at[local] = l
	see := lookFolder // read once here: the goroutine may outlive the request
	go func() {
		defer safego.Recover(nil, "library_place_look")
		defer func() {
			looking.Lock()
			delete(looking.at, local)
			looking.Unlock()
			close(l.done)
		}()
		l.state = see(local)
	}()
	return l
}

// lookAll looks at every folder at once; one that has not answered within
// placeLookTimeout is lookHung.
func lookAll(locals []string) map[string]lookState {
	looks := make([]*look, len(locals))
	for i, local := range locals {
		looks[i] = startLook(local)
	}
	ctx, cancel := context.WithTimeout(context.Background(), placeLookTimeout)
	defer cancel()
	out := make(map[string]lookState, len(locals))
	for i, local := range locals {
		out[local] = lookHung
		select {
		case <-looks[i].done:
			out[local] = looks[i].state
		case <-ctx.Done():
			select { // it came back just as the time ran out
			case <-looks[i].done:
				out[local] = looks[i].state
			default:
			}
		}
	}
	return out
}
