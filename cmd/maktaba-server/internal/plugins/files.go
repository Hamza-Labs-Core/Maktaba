// Package plugins is the supervisor's half of Epic 54's lifecycle (stories 54.07, 54.37,
// 54.38): it puts installed plugins on disk, keeps the files following plugin_installs,
// merges the plugins' catalog entries into the reconciler, and reports each plugin's
// files part in component_status.
//
// The API never writes a plugin folder: it streams a package to this machine's supervisor
// (POST /plugins/install on the loopback admin, the per-boot token), which unpacks it with
// the safe reader (componentpack.UnpackPlugin), validates its manifest, preloads it in the
// sandboxed host (maktaba-plugind --preload) and renames it into
// <state>/plugins/<id>/<version>_<sha12 of files.json>/, on Epic 51's packs layout. The
// API then writes plugin_installs and the desired row; this package's Runner follows them.
package plugins

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/packs"
	"github.com/Hamza-Labs-Core/Maktaba/shared/go/componentpack"
	"github.com/Hamza-Labs-Core/Maktaba/shared/plugins/pluginmanifest"
	"github.com/Hamza-Labs-Core/Maktaba/shared/plugins/pluginsettings"
	"github.com/Hamza-Labs-Core/Maktaba/shared/plugins/pluginsig"
)

// wordsOf are a package's i18n words by language.
func wordsOf(files func(string) ([]byte, bool)) map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, lang := range []string{"en", "ar"} {
		out[lang] = map[string]string{}
		b, ok := files("i18n/" + lang + ".json")
		if !ok {
			continue
		}
		var words map[string]any
		_ = json.Unmarshal(b, &words)
		for k, v := range words {
			if s, ok := v.(string); ok {
				out[lang][k] = s
			}
		}
	}
	return out
}

// Reasons of a refused install (the API passes them on; each has words,
// plugins.error.<code>). The packs reasons are 51.16's.
const (
	ReasonUnpackRefused = packs.ReasonUnpackRefused
	ReasonDiskSpace     = packs.ReasonDiskSpace
	ReasonBusy          = packs.ReasonBusy
	// ReasonPreloadUnavailable: the host could not be started for the preload.
	ReasonPreloadUnavailable = "plugin_preload_unavailable"
)

// Refusal is an install this machine refused: its code (a manifest or package code, a
// host load code such as plugin_forbidden_import, or a reason above) and the detail.
type Refusal struct {
	Code   string `json:"error"`
	Detail string `json:"detail"`
	// Reason is the status reason it maps to (unpack_refused, disk_space, busy).
	Reason string `json:"reason"`
	// Step is the chain's step a signature refusal names (54.14 §3: root, store_keys,
	// store_sig, developer_sig, digest).
	Step string `json:"step,omitempty"`
}

func (r *Refusal) Error() string { return r.Code + ": " + r.Detail }

func refuse(code, reason, format string, args ...any) *Refusal {
	return &Refusal{Code: code, Reason: reason, Detail: fmt.Sprintf(format, args...)}
}

// Installed is a package on disk.
type Installed struct {
	PluginID string `json:"plugin_id"`
	Version  string `json:"version"`
	// Digest is the sha256 of the package's files.json (what a signature covers).
	Digest string `json:"digest"`
	// Folder is <version>_<sha12>; Path the whole folder.
	Folder string `json:"folder"`
	Path   string `json:"path"`
	// Manifest is the normalised manifest (the four validators' one text).
	Manifest json.RawMessage `json:"manifest"`
	// Signed: the package carries a developer signature.
	Signed bool `json:"signed"`
	// ReviewLevel is what its signatures prove (54.14 §2): none, developer, automated or
	// reviewed; DeveloperKeyID the key that signed it, ReviewedAt the store's review time.
	ReviewLevel    string     `json:"review_level"`
	DeveloperKeyID string     `json:"developer_key_id,omitempty"`
	ReviewedAt     *time.Time `json:"reviewed_at,omitempty"`
	// Already: this version and digest were on disk; nothing was written.
	Already bool `json:"already"`
}

// Files puts plugin packages on disk under Layout.Root (<state>/plugins).
type Files struct {
	Layout packs.Layout
	// Preload checks a package folder in the sandboxed host (nil: HostPreload's).
	Preload func(ctx context.Context, id, version, dir string) *Refusal
	// Trust checks the package's signatures (nil: the embedded root, with the state and
	// lists beside Layout.Root).
	Trust *Trust
	// Maktaba is what a store package of a Maktaba plugin is checked against (story 54.45
	// §3); nil: this machine installs none (InstallMaktaba refuses).
	Maktaba *MaktabaTrust
}

func (f *Files) trust() *Trust {
	if f.Trust != nil {
		return f.Trust
	}
	return &Trust{StateDir: filepath.Dir(f.Layout.Root)}
}

// newStaging is a hidden folder name in the root for an unpack whose id is not known yet.
func newStaging() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return packs.StagingPrefix + hex.EncodeToString(b)
}

// staged is a package unpacked into a hidden folder of the root, not placed yet: files
// reads one of its files, and close deletes the folder unless place moved it.
type staged struct {
	dir   string
	pkg   *componentpack.PluginPackage
	moved bool
}

func (s *staged) files(p string) ([]byte, bool) {
	if !componentpack.SafePluginPath(p) {
		return nil, false
	}
	b, err := os.ReadFile(filepath.Join(s.dir, filepath.FromSlash(p)))
	return b, err == nil
}

func (s *staged) close() {
	if !s.moved {
		_ = os.RemoveAll(s.dir)
	}
}

// stage unpacks r with the safe reader.
func (f *Files) stage(r io.Reader) (*staged, error) {
	if err := os.MkdirAll(f.Layout.Root, 0o755); err != nil {
		return nil, err
	}
	tmp := filepath.Join(f.Layout.Root, newStaging())
	pkg, err := componentpack.UnpackPlugin(r, tmp, componentpack.PluginExpect{})
	if err != nil {
		if errors.Is(err, syscall.ENOSPC) {
			return nil, refuse(ReasonDiskSpace, ReasonDiskSpace, "%v", err)
		}
		code := componentpack.PluginCode(err)
		if code == componentpack.CodePackageDigestMismatch && pkg != nil && (len(pkg.DeveloperSig) > 0 || len(pkg.StoreSig) > 0) {
			// a signed package whose file does not match the signed list: the chain's last
			// step (54.14 §3)
			ref := refuse(pluginsig.CodeSignatureInvalid, ReasonUnpackRefused, "%s: %v", pluginsig.StepDigest, err)
			ref.Step = pluginsig.StepDigest
			return nil, ref
		}
		if code != "" {
			return nil, refuse(code, ReasonUnpackRefused, "%v", err)
		}
		return nil, err
	}
	return &staged{dir: tmp, pkg: pkg}, nil
}

// installed is what a checked package answers, before it is placed.
func (s *staged) installed(m map[string]any, sig *pluginsig.Result) *Installed {
	id, _ := m["id"].(string)
	version, _ := m["version"].(string)
	out := &Installed{PluginID: id, Version: version, Digest: s.pkg.FilesSHA256,
		Folder: packs.PackFolder(version, s.pkg.FilesSHA256), Manifest: pluginmanifest.Normalised(m),
		Signed: len(s.pkg.DeveloperSig) > 0, ReviewLevel: sig.Level, DeveloperKeyID: sig.DeveloperKeyID}
	if !sig.ReviewedAt.IsZero() {
		at := sig.ReviewedAt
		out.ReviewedAt = &at
	}
	return out
}

// place moves the staged package to out's folder (the caller holds the id's lock); a
// folder already there is answered Already and left as it is.
func (f *Files) place(s *staged, out *Installed) *Refusal {
	dest := filepath.Join(f.Layout.Dir(out.PluginID), out.Folder)
	out.Path = dest
	if info, err := os.Stat(dest); err == nil && info.IsDir() {
		out.Already = true
		return nil
	}
	if err := os.Rename(s.dir, dest); err != nil {
		return refuse(ReasonBusy, ReasonBusy, "rename %s: %v", dest, err)
	}
	s.moved = true
	return nil
}

// Install unpacks, validates and preloads the package r and moves it into place. A
// version and digest already on disk is answered Already, untouched. The plugin's current
// pointer is set only when it has none (a first install): an update's switch is the
// Runner's, once plugin_installs names the new folder.
func (f *Files) Install(ctx context.Context, r io.Reader) (*Installed, error) {
	s, err := f.stage(r)
	if err != nil {
		return nil, err
	}
	defer s.close()
	m, errs := pluginmanifest.Validate(s.pkg.Manifest, s.files)
	if len(errs) > 0 {
		return nil, refuse(errs[0].Code, ReasonUnpackRefused, "%s", errs.Error())
	}
	if set, ok := m["settings"].(map[string]any); ok {
		// story 54.11 §1: the settings schema's subset (no secret field, defaults, words)
		raw, _ := s.files(set["schema"].(string))
		if _, err := pluginsettings.Parse(raw, wordsOf(s.files)); err != nil {
			var se *pluginsettings.Error
			if errors.As(err, &se) {
				return nil, refuse(se.Code, ReasonUnpackRefused, "%s", se.Error())
			}
			return nil, err
		}
	}
	id, _ := m["id"].(string)
	version, _ := m["version"].(string)
	sig, ref := f.verify(s.pkg, m, id, version)
	if ref != nil {
		return nil, ref
	}
	out := s.installed(m, sig)
	unlock, err := f.Layout.Lock(ctx, id)
	if err != nil {
		return nil, refuse(ReasonBusy, ReasonBusy, "%v", err)
	}
	defer unlock()
	if ref := f.place(s, out); ref != nil {
		return nil, ref
	}
	if out.Already {
		return out, nil
	}
	if ref := f.preload(ctx, id, version, out.Path); ref != nil {
		_ = os.RemoveAll(out.Path)
		return nil, ref
	}
	if f.Layout.Current(id) == "" {
		if err := f.Layout.SetCurrent(id, out.Folder); err != nil {
			_ = os.RemoveAll(out.Path)
			return nil, err
		}
	}
	return out, nil
}

// verify checks the package's signatures (54.14 §3) after the safe reader checked every
// file against files.json: no signature is level none; any signature present must verify.
func (f *Files) verify(pkg *componentpack.PluginPackage, m map[string]any, id, version string) (*pluginsig.Result, *Refusal) {
	caps, err := pluginsig.CapabilitiesSHA256(m["capabilities"])
	if err != nil {
		return nil, refuse(pluginsig.CodeSignatureInvalid, ReasonUnpackRefused, "capabilities: %v", err)
	}
	var keys *pluginsig.StoreKeys
	if len(pkg.StoreSig) > 0 {
		keys = f.trust().StoreKeys()
	}
	res, err := pluginsig.VerifyPackage(pluginsig.Package{FilesJSON: pkg.FilesJSON, DeveloperSig: pkg.DeveloperSig,
		StoreSig: pkg.StoreSig, PluginID: id, Version: version, CapabilitiesSHA256: caps}, keys)
	if err != nil {
		code, step := pluginsig.CodeOf(err)
		if code == "" {
			code = pluginsig.CodeSignatureInvalid
		}
		ref := refuse(code, ReasonUnpackRefused, "%v", err)
		ref.Step = step
		return nil, ref
	}
	return res, nil
}

func (f *Files) preload(ctx context.Context, id, version, dir string) *Refusal {
	if f.Preload == nil {
		return nil
	}
	return f.Preload(ctx, id, version, dir)
}

// Discard removes a folder of id that is neither its current one nor kept (an install the
// API refused after the files were placed): true when it was removed.
func (f *Files) Discard(ctx context.Context, id, folder string, keep ...string) (bool, error) {
	if folder == "" || strings.ContainsAny(folder, `/\`) || strings.HasPrefix(folder, ".") {
		return false, fmt.Errorf("plugins: not a folder name: %q", folder)
	}
	unlock, err := f.Layout.Lock(ctx, id)
	if err != nil {
		return false, err
	}
	defer unlock()
	if f.Layout.Current(id) == folder {
		return false, nil
	}
	for _, k := range keep {
		if k == folder {
			return false, nil
		}
	}
	// one path element each, checked where they meet the disk
	if strings.Contains(id, "..") || strings.ContainsAny(id, `/\`) || strings.Contains(folder, "..") {
		return false, fmt.Errorf("plugins: not a plugin folder: %q/%q", id, folder)
	}
	dir := filepath.Join(f.Layout.Dir(id), folder)
	if _, err := os.Stat(dir); err != nil {
		return false, nil
	}
	return true, os.RemoveAll(dir)
}

// Remove deletes every file of id (an uninstall, want absent): marked removing first, so
// a crash midway is finished at the next start.
func (f *Files) Remove(ctx context.Context, id string) error {
	unlock, err := f.Layout.Lock(ctx, id)
	if err != nil {
		return err
	}
	if err := f.Layout.MarkRemoving(id); err != nil {
		unlock()
		return err
	}
	unlock() // the lock file is inside the folder that goes
	return os.RemoveAll(f.Layout.Dir(id))
}

// HostPreload is the Files.Preload that runs bin --preload in the host's sandbox, with
// the host's own folders (the compile cache is filled for its first job).
func HostPreload(bin string, args func(dir, id, version string) []string) func(ctx context.Context, id, version, dir string) *Refusal {
	return func(ctx context.Context, id, version, dir string) *Refusal {
		cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(cctx, bin, args(dir, id, version)...)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		var ans struct {
			OK        bool   `json:"ok"`
			ErrorCode string `json:"error_code"`
			Detail    string `json:"detail"`
		}
		line := bytes.TrimSpace(stdout.Bytes())
		if i := bytes.LastIndexByte(line, '\n'); i >= 0 {
			line = line[i+1:]
		}
		if jerr := json.Unmarshal(line, &ans); jerr != nil {
			msg := strings.TrimSpace(stderr.String())
			if err != nil && msg == "" {
				msg = err.Error()
			}
			return refuse(ReasonPreloadUnavailable, ReasonUnpackRefused, "the plugin host did not check the package: %s", msg)
		}
		if !ans.OK {
			return refuse(ans.ErrorCode, ReasonUnpackRefused, "%s", ans.Detail)
		}
		return nil
	}
}
