package cluster

// The storage check's fix button (System health → a machine's library storage):
// how each machine mounts the folders its path map reads, and the admin's
// request to remount one. Both live in app_settings, one key per machine
// ("home" or a node's id), as the pipeline keeps them
// (pipeline/src/maktaba_pipeline/cluster/remount.py):
//
//	storage.mounts.<machine>   {"mounts": [MountDef, ...]}  learnt from the live
//	                           mount by the machine's storage check, or written by an admin
//	storage.remount.<machine>  RemountRequest              the latest request
//	storage.auto_remount       {"on": false}               an admin turned the machines'
//	                           automatic reconnect off (absent: on)
//
// The machine's worker that checks the storage takes a request within 30 s,
// mounts with the stored definition and writes the outcome. Only NFS without
// credentials is stored: an SMB share needs its password, never kept here.
//
// It mounts only a folder of its path map, or a network folder: one an admin added
// in the folder picker, always <network root>/<name>/ (the machine's storage report
// says where its root is).

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// MountDef is how one folder is mounted:
// mount -t nfs -o <options> <host>:<export> <local>.
type MountDef struct {
	Local    string `json:"local"`
	Protocol string `json:"protocol"`
	Host     string `json:"host"`
	Export   string `json:"export"`
	Options  string `json:"options"`
	// Origin is "learned" (from the live mount) or "admin".
	Origin string `json:"origin"`
}

// RemountRequest is a machine's latest Remount and its outcome.
type RemountRequest struct {
	ID          string     `json:"id"`
	Local       string     `json:"local"`
	State       string     `json:"state"` // requested, running, done, failed
	Code        string     `json:"code,omitempty"`
	Message     *string    `json:"message,omitempty"`
	RequestedBy string     `json:"requested_by"`
	RequestedAt time.Time  `json:"requested_at"`
	StartedAt   *time.Time `json:"started_at,omitempty"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
}

// RemountStale is how long a request may stay requested or running before
// another may replace it (a machine that went away, a worker that died).
const RemountStale = 5 * time.Minute

// Pending says the request is still waiting for, or held by, its machine.
func (r *RemountRequest) Pending(now time.Time) bool {
	return r != nil && (r.State == "requested" || r.State == "running") && now.Sub(r.RequestedAt) < RemountStale
}

var (
	// ErrBadMount is returned for a definition that could not be handed to mount.
	ErrBadMount = errors.New("cluster: a mount is NFS: host, an absolute export path, options of letters, digits and =,._- and an absolute local folder")
	// ErrNoMount is returned for a remount of a folder with no definition.
	ErrNoMount = errors.New("cluster: no mount is defined for that folder on that machine")
	// ErrRemountPending is returned while the machine's last request waits.
	ErrRemountPending = errors.New("cluster: a remount of this machine is already waiting")
)

var (
	mountHostRE    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.\-]*$|^\[[0-9A-Fa-f:.]+\]$`)
	mountExportRE  = regexp.MustCompile(`^/[A-Za-z0-9._/\-]*$`)
	mountOptionsRE = regexp.MustCompile(`^[A-Za-z0-9=,._\-]*$`)
)

// refusedOptions never reach a mount: a share brings no set-user-id programs or
// device files onto the machine (the pipeline also always adds nosuid,nodev).
var refusedOptions = map[string]bool{"suid": true, "dev": true}

func hasRefusedOption(opts string) bool {
	for _, o := range strings.Split(opts, ",") {
		if refusedOptions[strings.ToLower(strings.TrimSpace(o))] {
			return true
		}
	}
	return false
}

// MountOptions is d's options with nosuid,nodev added, as the pipeline mounts it.
func MountOptions(d MountDef) string {
	out := []string{}
	have := map[string]bool{}
	for _, o := range strings.Split(d.Options, ",") {
		if o = strings.TrimSpace(o); o != "" {
			out = append(out, o)
			have[strings.ToLower(o)] = true
		}
	}
	for _, o := range []string{"nosuid", "nodev"} {
		if !have[o] {
			out = append(out, o)
		}
	}
	return strings.Join(out, ",")
}

func mountDir(p string) string {
	p = strings.ReplaceAll(strings.TrimSpace(p), `\`, "/")
	if !strings.HasSuffix(p, "/") {
		p += "/"
	}
	return p
}

// NormaliseMount trims the fields, gives the folder its trailing slash and
// checks what the pipeline checks before it runs mount (remount.validate).
func NormaliseMount(d MountDef) (MountDef, error) {
	d.Local = mountDir(d.Local)
	d.Host = strings.TrimSpace(d.Host)
	d.Export = strings.TrimSpace(d.Export)
	d.Options = strings.TrimSpace(d.Options)
	if d.Protocol == "" {
		d.Protocol = "nfs"
	}
	switch {
	case d.Protocol != "nfs",
		!mountHostRE.MatchString(d.Host) || len(d.Host) > 253,
		!mountExportRE.MatchString(d.Export) || len(d.Export) > 1024,
		!mountOptionsRE.MatchString(d.Options) || len(d.Options) > 512 || hasRefusedOption(d.Options),
		!strings.HasPrefix(d.Local, "/") || strings.Contains(d.Local, "\x00") ||
			strings.Contains(d.Local, "/../") || len(d.Local) > 1024:
		return d, ErrBadMount
	}
	return d, nil
}

// MountCommand is what to run on the machine to mount d by hand: the command the
// pipeline would run, each argument quoted for the shell. A definition that fails
// NormaliseMount (a stored row is data, not trusted) gives no command.
func MountCommand(d *MountDef, root bool) string {
	if d == nil || d.Protocol != "nfs" {
		return ""
	}
	n, err := NormaliseMount(*d)
	if err != nil {
		return ""
	}
	cmd := "mount -t nfs -o " + shellQuote(MountOptions(n)) + " " +
		shellQuote(n.Host+":"+n.Export) + " " + shellQuote(mountPoint(n.Local))
	if root {
		cmd = "sudo " + cmd
	}
	return cmd
}

// MkdirCommand makes d's mount point, for a folder that is not there yet.
func MkdirCommand(d *MountDef, root bool) string {
	if d == nil {
		return ""
	}
	n, err := NormaliseMount(*d)
	if err != nil {
		return ""
	}
	cmd := "mkdir -p " + shellQuote(mountPoint(n.Local))
	if root {
		cmd = "sudo " + cmd
	}
	return cmd
}

func mountPoint(local string) string {
	if p := strings.TrimSuffix(local, "/"); p != "" {
		return p
	}
	return "/"
}

// shellQuote leaves a plain word as it is and single-quotes anything else.
func shellQuote(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789=,._/:-@") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// HomeMounting is what the home's storage report (instance_identity.storage) says of
// mounting: whether its worker mounts by itself (Code says why not), and where its
// network folders go ("": none can be added).
type HomeMounting struct {
	Supported bool   `json:"supported"`
	Code      string `json:"code"`
	Root      string `json:"root"`
}

// CodeNotReady: the machine's worker has not said yet what it can mount.
const CodeNotReady = "not_ready"

// ParseMounting reads a storage report's mounting and path map.
func ParseMounting(report []byte) (HomeMounting, map[string]string) {
	var doc struct {
		Mounting *HomeMounting     `json:"mounting"`
		PathMap  map[string]string `json:"path_map"`
	}
	if len(report) == 0 || json.Unmarshal(report, &doc) != nil || doc.Mounting == nil {
		return HomeMounting{Code: CodeNotReady}, doc.PathMap
	}
	return *doc.Mounting, doc.PathMap
}

var networkNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._\-]{0,63}$`)

// IsNetworkFolder says local is one named folder directly under root
// (remount.is_network_folder).
func IsNetworkFolder(local, root string) bool {
	name, ok := strings.CutPrefix(mountDir(local), root)
	return ok && root != "" && networkNameRE.MatchString(strings.TrimSuffix(name, "/"))
}

var notNameRE = regexp.MustCompile(`[^A-Za-z0-9._\-]+`)

// NetworkFolder is the definition of an export an admin adds: the one this machine
// already has for the export (found), else a new folder under root named after it.
func NetworkFolder(defs []MountDef, root string, d MountDef) (def MountDef, found bool) {
	export := strings.TrimRight(d.Export, "/")
	for _, x := range defs {
		if strings.EqualFold(x.Host, d.Host) && strings.TrimRight(x.Export, "/") == export {
			return x, true
		}
	}
	base := notNameRE.ReplaceAllString(export[strings.LastIndex(export, "/")+1:], "-")
	if base = strings.TrimLeft(base, "._-"); base == "" {
		base = "share"
	}
	base = base[:min(len(base), 60)]
	name := base
	for i := 2; findMount(defs, root+name); i++ {
		name = fmt.Sprintf("%s-%d", base, i)
	}
	d.Local = root + name + "/"
	return d, false
}

// AutoRemountKey holds {"on": bool}: the machines mount their dropped shares again by
// themselves unless it is false.
const AutoRemountKey = "storage.auto_remount"

type autoDoc struct {
	On *bool `json:"on"`
}

func (a autoDoc) enabled() bool { return a.On == nil || *a.On }

// Shares is what the folder picker needs of a machine's mounts, read at once. It
// reads on SQLite too.
type Shares struct {
	Mounts  []MountDef
	Request *RemountRequest
	Auto    bool
}

// ReadShares reads a machine's Shares.
func ReadShares(ctx context.Context, db *sql.DB, machine string) (Shares, error) {
	out := Shares{Auto: true}
	rows, err := db.QueryContext(ctx, `SELECT key, value FROM app_settings WHERE key IN ($1, $2, $3)`,
		MountsKey(machine), RemountKey(machine), AutoRemountKey)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var key, raw string
		if err := rows.Scan(&key, &raw); err != nil {
			return out, err
		}
		switch key {
		case MountsKey(machine):
			var doc mountsDoc
			if json.Unmarshal([]byte(raw), &doc) == nil {
				out.Mounts = doc.Mounts
			}
		case RemountKey(machine):
			var r RemountRequest
			if json.Unmarshal([]byte(raw), &r) == nil && r.ID != "" {
				out.Request = &r
			}
		case AutoRemountKey:
			var doc autoDoc
			if json.Unmarshal([]byte(raw), &doc) == nil {
				out.Auto = doc.enabled()
			}
		}
	}
	return out, rows.Err()
}

// HomeMachine is the home's own name among the machines.
const HomeMachine = "home"

// MountsKey and RemountKey are the app_settings keys of a machine.
func MountsKey(machine string) string  { return "storage.mounts." + machine }
func RemountKey(machine string) string { return "storage.remount." + machine }

// MountStore keeps the mount definitions and the Remount requests.
type MountStore interface {
	Mounts(ctx context.Context, machine string) ([]MountDef, error)
	// PutMount stores an admin's definition (it replaces the folder's learnt one).
	PutMount(ctx context.Context, machine string, d MountDef) ([]MountDef, error)
	// DeleteMount forgets a folder's definition (ErrNoMount); it unmounts nothing.
	DeleteMount(ctx context.Context, machine, local string) error
	// SetAutoRemount turns the machines' automatic reconnect on or off.
	SetAutoRemount(ctx context.Context, on bool) error
	Remount(ctx context.Context, machine string) (*RemountRequest, error)
	// RequestRemount asks the machine to remount local (ErrNoMount,
	// ErrRemountPending).
	RequestRemount(ctx context.Context, machine, local, by string, now time.Time) (*RemountRequest, error)
}

func newRequestID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func findMount(defs []MountDef, local string) bool {
	local = mountDir(local)
	for _, d := range defs {
		if strings.EqualFold(d.Local, local) {
			return true
		}
	}
	return false
}

func withoutMount(defs []MountDef, local string) []MountDef {
	out := []MountDef{}
	for _, x := range defs {
		if !strings.EqualFold(x.Local, mountDir(local)) {
			out = append(out, x)
		}
	}
	return out
}

func withMount(defs []MountDef, d MountDef) []MountDef {
	out := append(withoutMount(defs, d.Local), d)
	sort.Slice(out, func(i, j int) bool { return out[i].Local < out[j].Local })
	return out
}

// PGMounts is the Postgres MountStore (app_settings).
type PGMounts struct{ DB *sql.DB }

var _ MountStore = (*PGMounts)(nil)

func (p *PGMounts) get(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, key string, lock bool, into any) (bool, error) {
	query := `SELECT value::text FROM app_settings WHERE key = $1`
	if lock {
		query += ` FOR UPDATE`
	}
	var raw string
	err := q.QueryRowContext(ctx, query, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal([]byte(raw), into)
}

func putSetting(ctx context.Context, tx *sql.Tx, key string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO app_settings (key, value, updated_at) VALUES ($1, $2::jsonb, now())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = EXCLUDED.updated_at`,
		key, string(raw))
	return err
}

type mountsDoc struct {
	Mounts []MountDef `json:"mounts"`
}

func (p *PGMounts) Mounts(ctx context.Context, machine string) ([]MountDef, error) {
	var doc mountsDoc
	if _, err := p.get(ctx, p.DB, MountsKey(machine), false, &doc); err != nil {
		return nil, err
	}
	if doc.Mounts == nil {
		return []MountDef{}, nil
	}
	return doc.Mounts, nil
}

func (p *PGMounts) PutMount(ctx context.Context, machine string, d MountDef) ([]MountDef, error) {
	d, err := NormaliseMount(d)
	if err != nil {
		return nil, err
	}
	d.Origin = "admin"
	tx, err := p.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var doc mountsDoc
	if _, err := p.get(ctx, tx, MountsKey(machine), true, &doc); err != nil {
		return nil, err
	}
	doc.Mounts = withMount(doc.Mounts, d)
	if err := putSetting(ctx, tx, MountsKey(machine), doc); err != nil {
		return nil, err
	}
	return doc.Mounts, tx.Commit()
}

func (p *PGMounts) DeleteMount(ctx context.Context, machine, local string) error {
	tx, err := p.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var doc mountsDoc
	if _, err := p.get(ctx, tx, MountsKey(machine), true, &doc); err != nil {
		return err
	}
	if !findMount(doc.Mounts, local) {
		return ErrNoMount
	}
	doc.Mounts = withoutMount(doc.Mounts, local)
	if err := putSetting(ctx, tx, MountsKey(machine), doc); err != nil {
		return err
	}
	return tx.Commit()
}

func (p *PGMounts) SetAutoRemount(ctx context.Context, on bool) error {
	tx, err := p.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := putSetting(ctx, tx, AutoRemountKey, autoDoc{On: &on}); err != nil {
		return err
	}
	return tx.Commit()
}

func (p *PGMounts) Remount(ctx context.Context, machine string) (*RemountRequest, error) {
	var r RemountRequest
	ok, err := p.get(ctx, p.DB, RemountKey(machine), false, &r)
	if err != nil || !ok {
		return nil, err
	}
	return &r, nil
}

func (p *PGMounts) RequestRemount(ctx context.Context, machine, local, by string, now time.Time) (*RemountRequest, error) {
	tx, err := p.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var doc mountsDoc
	if _, err := p.get(ctx, tx, MountsKey(machine), false, &doc); err != nil {
		return nil, err
	}
	if !findMount(doc.Mounts, local) {
		return nil, ErrNoMount
	}
	var prev RemountRequest
	had, err := p.get(ctx, tx, RemountKey(machine), true, &prev)
	if err != nil {
		return nil, err
	}
	if had && prev.Pending(now) {
		return &prev, ErrRemountPending
	}
	r := &RemountRequest{ID: newRequestID(), Local: mountDir(local), State: "requested", RequestedBy: by, RequestedAt: now.UTC()}
	if err := putSetting(ctx, tx, RemountKey(machine), r); err != nil {
		return nil, err
	}
	return r, tx.Commit()
}

// MemoryMounts is the in-memory MountStore (SQLite homes, tests).
type MemoryMounts struct {
	mu      sync.Mutex
	Defs    map[string][]MountDef
	Request map[string]*RemountRequest
	AutoOff bool
}

var _ MountStore = (*MemoryMounts)(nil)

func (m *MemoryMounts) Mounts(_ context.Context, machine string) ([]MountDef, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]MountDef{}, m.Defs[machine]...), nil
}

func (m *MemoryMounts) PutMount(_ context.Context, machine string, d MountDef) ([]MountDef, error) {
	d, err := NormaliseMount(d)
	if err != nil {
		return nil, err
	}
	d.Origin = "admin"
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Defs == nil {
		m.Defs = map[string][]MountDef{}
	}
	m.Defs[machine] = withMount(m.Defs[machine], d)
	return append([]MountDef{}, m.Defs[machine]...), nil
}

func (m *MemoryMounts) DeleteMount(_ context.Context, machine, local string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !findMount(m.Defs[machine], local) {
		return ErrNoMount
	}
	m.Defs[machine] = withoutMount(m.Defs[machine], local)
	return nil
}

func (m *MemoryMounts) SetAutoRemount(_ context.Context, on bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.AutoOff = !on
	return nil
}

func (m *MemoryMounts) Remount(_ context.Context, machine string) (*RemountRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r := m.Request[machine]; r != nil {
		c := *r
		return &c, nil
	}
	return nil, nil
}

func (m *MemoryMounts) RequestRemount(_ context.Context, machine, local, by string, now time.Time) (*RemountRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !findMount(m.Defs[machine], local) {
		return nil, ErrNoMount
	}
	if prev := m.Request[machine]; prev.Pending(now) {
		c := *prev
		return &c, ErrRemountPending
	}
	if m.Request == nil {
		m.Request = map[string]*RemountRequest{}
	}
	r := &RemountRequest{ID: newRequestID(), Local: mountDir(local), State: "requested", RequestedBy: by, RequestedAt: now.UTC()}
	m.Request[machine] = r
	c := *r
	return &c, nil
}
