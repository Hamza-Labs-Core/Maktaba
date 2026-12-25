package plugins

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/Hamza-Labs-Core/Maktaba/shared/components"
	"github.com/Hamza-Labs-Core/Maktaba/shared/plugins/fppackage"
	"github.com/Hamza-Labs-Core/Maktaba/shared/plugins/pluginmanifest"
)

// Maktaba's own plugins from the store (stories 54.45 §3, 54.46): a tv.maktaba.* package is
// checked by fppackage.CheckStore, never by the third-party rules. Its code is not run from
// its folder: until the code leaves the pipeline's wheel (54.47 to 54.51) every home has it
// in the pipeline this machine runs, the runner checks those files against that
// installation's RECORD before it imports one, and the package is trusted only when its
// wheel is the same code by the same RECORD. So a plugin installed from the store runs
// exactly as the one the release carries, and what installing changes is its component's
// want (the API's) and the package kept here.

// MaktabaTrust is what this machine knows of its own release.
type MaktabaTrust struct {
	// Version is this server's version (a package of any other is refused).
	Version string
	// Switchable says whether an Epic 51 component has a switch (core has none).
	Switchable func(component string) bool
	// Record answers the installed pipeline's RECORD, path to "sha256=..." (PipelineRecord).
	Record func() (map[string]string, error)
}

// InstallMaktaba puts a store package of a Maktaba plugin on disk and makes it current:
// one version is kept, this server's. Nothing is preloaded, since it holds no component of
// the sandboxed host.
func (f *Files) InstallMaktaba(ctx context.Context, r io.Reader) (*Installed, error) {
	if f.Maktaba == nil {
		return nil, refuse(fppackage.CodeTrustedUnsigned, ReasonUnpackRefused, "this machine installs no Maktaba plugin from the store")
	}
	s, err := f.stage(r)
	if err != nil {
		return nil, err
	}
	defer s.close()
	version := components.CleanVersion(f.Maktaba.Version)
	record, err := f.Maktaba.Record()
	if err != nil {
		return nil, refuse(fppackage.CodeTrustedUnsigned, ReasonUnpackRefused,
			"this server's pipeline cannot be compared with the package: %v", err)
	}
	paths := make([]string, 0, len(s.pkg.Files))
	for _, p := range s.pkg.Files {
		paths = append(paths, p.Path)
	}
	res, err := fppackage.CheckStore(fppackage.Unpacked{Dir: s.dir, Manifest: s.pkg.Manifest, Files: paths},
		fppackage.Signed{FilesJSON: s.pkg.FilesJSON, DeveloperSig: s.pkg.DeveloperSig, StoreSig: s.pkg.StoreSig},
		f.trust().StoreKeys(), version, f.Maktaba.Switchable, record)
	if err != nil {
		var fe *fppackage.Error
		var me pluginmanifest.Errors
		switch {
		case errors.As(err, &fe):
			return nil, refuse(fe.Code, ReasonUnpackRefused, "%s", fe.Detail)
		case errors.As(err, &me) && len(me) > 0:
			return nil, refuse(me[0].Code, ReasonUnpackRefused, "%s", me.Error())
		}
		return nil, err
	}
	// CheckStore proved the manifest equal to the embedded plugin's but for its version
	// lines, which are this server's
	m, err := maktabaManifest(s.pkg.Manifest, version)
	if err != nil {
		return nil, err
	}
	out := s.installed(m, res)
	unlock, err := f.Layout.Lock(ctx, out.PluginID)
	if err != nil {
		return nil, refuse(ReasonBusy, ReasonBusy, "%v", err)
	}
	defer unlock()
	if ref := f.place(s, out); ref != nil {
		return nil, ref
	}
	if err := f.Layout.SetCurrent(out.PluginID, out.Folder); err != nil {
		if !out.Already {
			_ = os.RemoveAll(out.Path)
		}
		return nil, err
	}
	for _, old := range f.Layout.Folders(out.PluginID) {
		if old != out.Folder {
			_ = os.RemoveAll(filepath.Join(f.Layout.Dir(out.PluginID), old))
		}
	}
	return out, nil
}

// maktabaManifest is the embedded manifest of the plugin src names, at this version.
func maktabaManifest(src []byte, version string) (map[string]any, error) {
	var head struct {
		ID string `toml:"id"`
	}
	if _, err := toml.Decode(string(src), &head); err != nil {
		return nil, err
	}
	e := fppackage.ByID(head.ID)
	if e == nil {
		return nil, fmt.Errorf("plugins: %q is not a Maktaba plugin", head.ID)
	}
	m := map[string]any{}
	for k, v := range e.Manifest {
		m[k] = v
	}
	m["version"], m["maktaba"] = version, "="+version
	return m, nil
}

// RemoveMaktaba deletes a Maktaba plugin's store package from this machine (its removal,
// 54.46 §3). Only an id under tv.maktaba. is taken: a third-party plugin's files go with its
// drained jobs, by the Runner.
func (f *Files) RemoveMaktaba(ctx context.Context, id string) (bool, error) {
	if fppackage.ByID(id) == nil {
		return false, fmt.Errorf("plugins: %q is not a Maktaba plugin", id)
	}
	if len(f.Layout.Folders(id)) == 0 {
		return false, nil
	}
	return true, f.Remove(ctx, id)
}

// PipelineRecord reads the RECORD of the maktaba-pipeline installation in sites (an
// environment's site-packages folders): the list the plugin runner itself checks its files
// against (maktaba_plugin_runner.trust). It is refused when there is none, when there are
// two, when it is another version than the server's (an environment of another release), and
// for an editable installation (a checkout, whose files no RECORD lists).
// Rows without a digest and the bytecode an installer adds are left out, as the runner does.
func PipelineRecord(sites []string, version string) (map[string]string, error) {
	var infos []string
	for _, site := range sites {
		l, _ := filepath.Glob(filepath.Join(site, "maktaba_pipeline-*.dist-info"))
		infos = append(infos, l...)
	}
	if len(infos) != 1 {
		return nil, fmt.Errorf("%d installations of maktaba-pipeline in %s, not one", len(infos), strings.Join(sites, ", "))
	}
	have := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(infos[0]), "maktaba_pipeline-"), ".dist-info")
	if version = components.CleanVersion(version); have != version {
		return nil, fmt.Errorf("the pipeline installed is %s, and this server is %s", have, version)
	}
	if b, err := os.ReadFile(filepath.Join(infos[0], "direct_url.json")); err == nil {
		var u struct {
			DirInfo struct {
				Editable bool `json:"editable"`
			} `json:"dir_info"`
		}
		if json.Unmarshal(b, &u) == nil && u.DirInfo.Editable {
			return nil, errors.New("the pipeline is an editable installation (a developer's checkout)")
		}
	}
	fh, err := os.Open(filepath.Join(infos[0], "RECORD"))
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	rows, err := csv.NewReader(fh).ReadAll()
	if err != nil {
		return nil, fmt.Errorf("RECORD: %w", err)
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		if len(r) != 3 {
			return nil, fmt.Errorf("RECORD: a row of %d fields", len(r))
		}
		p := filepath.ToSlash(r[0])
		if r[1] == "" || strings.HasSuffix(p, ".pyc") || strings.HasSuffix(p, ".pyo") {
			continue
		}
		out[p] = r[1]
	}
	if len(out) == 0 {
		return nil, errors.New("RECORD lists no file")
	}
	return out, nil
}
