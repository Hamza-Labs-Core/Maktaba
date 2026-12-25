package firstparty

// Package firstparty is Maktaba's own first-party plugins (Epic 54, story 54.22): the trusted manifest and what
// makes a package trusted.
//
// The first-party plugins this server may run are the ones built into it: the bundle
// shared/plugins/firstparty.json (tools/plugins/bundle.py) is embedded in this binary,
// which the release signs, and the same bytes ride in the release's signed pipeline wheel
// for the runner. Only a manifest from the embedded bundle is read with its [trusted]
// table (pluginmanifest.ValidateTrusted), its version is this server's, and its
// statements are the only SQL the plugin API ever runs for it. There is no setting, flag
// or environment variable that marks anything else trusted.
//
// A first-party package found on disk (the release's payload, story 54.27 §2) is checked
// by CheckPackage against the release's verified checksums: its files.json digest must be
// listed there, its version must be the server's and its id under tv.maktaba.; otherwise
// plugin_trusted_unsigned or plugin_trusted_version, and it is refused.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/statements"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components"
	"github.com/Hamza-Labs-Core/Maktaba/shared/go/releaseverify"
	sharedplugins "github.com/Hamza-Labs-Core/Maktaba/shared/plugins"
	"github.com/Hamza-Labs-Core/Maktaba/shared/plugins/fppackage"
	"github.com/Hamza-Labs-Core/Maktaba/shared/plugins/pluginmanifest"
)

// The trust refusals (Epic 51 reason codes too, story 54.37 §3), shared with the home's
// check of a package from the store (shared/plugins/fppackage).
const (
	CodeTrustedUnsigned = fppackage.CodeTrustedUnsigned
	CodeTrustedVersion  = fppackage.CodeTrustedVersion
)

// FirstPartyPrefix is the id prefix only Maktaba's own plugins use.
const FirstPartyPrefix = fppackage.Prefix

// Error is a refused package: plugin_trusted_unsigned or plugin_trusted_version.
type Error = fppackage.Error

// FirstParty is one of Maktaba's own plugins as this release built it.
type FirstParty struct {
	ID      string
	Folder  string
	Version string
	Digest  string
	// Manifest is the normalised manifest (defaults filled).
	Manifest map[string]any
	Trusted  Trusted
	Stages   []string
	// ModelRules maps a stage to the rules section whose model server and model it asks
	// (its manifest's model_rules, story 54.31 §2); stages without one are absent.
	ModelRules map[string]string
	Strings    map[string]map[string]string
	Statements []statements.Statement
	// Files are the package files its screens, actions and data name (ui/screens/*.json,
	// actions/*.json, queries/*.sql), as the bundle carries them: the screens API serves the
	// screens and checks each action's input against its schema (story 62.02).
	Files map[string]string
}

// Trusted is a manifest's [trusted] table (README §15.4).
type Trusted struct {
	Runner     string   `json:"runner"`
	Component  string   `json:"component"`
	DBRead     []string `json:"db_read"`
	DBWrite    []string `json:"db_write"`
	Statements string   `json:"statements"`
	Settings   []string `json:"settings"`
	FilesRead  []string `json:"files_read"`
	FilesWrite []string `json:"files_write"`
	Exec       []string `json:"exec"`
	GPU        string   `json:"gpu"`
	Net        []string `json:"net"`
	Service    []string `json:"service"`
	Compute    []string `json:"compute"`
	// Epic 62 story 62.01: the tables it owns, the host operations its actions call, and
	// its screens, actions, data categories and catch-up statements.
	Owns    []string          `json:"owns"`
	HostOps []string          `json:"host_ops"`
	Screens []Screen          `json:"screen"`
	Actions []Action          `json:"action"`
	Data    []DataCategory    `json:"data"`
	Catchup map[string]string `json:"catchup"`
}

// Screen is one [[trusted.screen]] (Epic 62 story 62.01): a page the web app renders from
// its screen@1 file at a path no core route takes.
type Screen struct {
	ID   string   `json:"id"`
	Path string   `json:"path"`
	File string   `json:"file"`
	Role string   `json:"role"`
	Apps []string `json:"apps"`
	Nav  *Nav     `json:"nav,omitempty"`
	DB   string   `json:"db"`
}

// Nav is a screen's place in the web app's navigation.
type Nav struct {
	Section string `json:"section"`
	Label   string `json:"label"`
	Icon    string `json:"icon"`
	Order   int    `json:"order"`
	Badge   string `json:"badge"`
}

// Action is one [[trusted.action]]: a statement or a host operation a screen calls.
type Action struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Statement string `json:"statement"`
	Op        string `json:"op"`
	Role      string `json:"role"`
	Input     string `json:"input"`
	Undo      string `json:"undo"`
	Confirm   string `json:"confirm"`
	DB        string `json:"db"`
}

// DataCategory is one [[trusted.data]]: rows the plugin keeps that Settings can count and
// delete.
type DataCategory struct {
	ID       string   `json:"id"`
	Label    string   `json:"label"`
	What     string   `json:"what"`
	OnDelete string   `json:"on_delete"`
	Tables   []string `json:"tables"`
	Estimate []string `json:"estimate"`
	Groups   string   `json:"groups"`
	GroupKey string   `json:"group_key"`
	Count    string   `json:"count"`
	Examples string   `json:"examples"`
	Delete   []string `json:"delete"`
	Batch    int      `json:"batch"`
}

// Capabilities answers what the Plugins page's "What it can do" sheet lists, as
// fp.trusted.<capability> keys with their parameter: the trusted set, then the public
// capabilities (story 54.22 §4).
func (fp *FirstParty) Capabilities() []map[string]string {
	var out []map[string]string
	add := func(k, p string) { out = append(out, map[string]string{"key": "fp.trusted." + k, "param": p}) }
	if len(fp.Trusted.DBRead)+len(fp.Trusted.DBWrite) > 0 {
		add("db.statements", strings.Join(fp.Trusted.DBWrite, ", "))
	}
	for _, s := range fp.Trusted.Settings {
		add("settings.read", s)
	}
	for _, a := range fp.Trusted.FilesRead {
		add("files.read", a)
	}
	for _, a := range fp.Trusted.FilesWrite {
		add("files.write", a)
	}
	for _, x := range fp.Trusted.Exec {
		add("exec", x)
	}
	if fp.Trusted.GPU != "" && fp.Trusted.GPU != "none" {
		add("gpu", fp.Trusted.GPU)
	}
	if len(fp.Trusted.Net) > 0 {
		add("net", strings.Join(fp.Trusted.Net, ", "))
	}
	for _, s := range fp.Trusted.Service {
		add("service", s)
	}
	for _, c := range fp.Trusted.Compute {
		add("compute."+c, "")
	}
	add("graph.internal", "")
	if caps, ok := fp.Manifest["capabilities"].(map[string]any); ok {
		for _, list := range []string{"required", "optional"} {
			l, _ := caps[list].([]any)
			for _, c := range l {
				out = append(out, map[string]string{"key": "plugins.cap." + fmt.Sprint(c), "param": ""})
			}
		}
	}
	return out
}

type bundleDoc struct {
	Schema  int    `json:"schema"`
	Digest  string `json:"digest"`
	Plugins []struct {
		ID         string                       `json:"id"`
		Folder     string                       `json:"folder"`
		Manifest   string                       `json:"manifest"`
		Strings    map[string]map[string]string `json:"strings"`
		Statements []statements.Statement       `json:"statements"`
		Digest     string                       `json:"digest"`
		Files      map[string]string            `json:"files"`
	} `json:"plugins"`
}

var (
	fpOnce   sync.Once
	fpList   []*FirstParty
	fpErr    error
	fpDigest string
)

// Plugins answers the plugins of the embedded bundle, each checked with
// ValidateTrusted (a bundle that fails is a broken build: none is answered, and the error
// says why).
func Plugins() ([]*FirstParty, error) {
	fpOnce.Do(func() { fpList, fpDigest, fpErr = parseBundle(sharedplugins.FirstParty) })
	return fpList, fpErr
}

// BundleDigest is the embedded bundle's digest: the runner's copy must have the same
// (story 54.23 §1 step 1).
func BundleDigest() string {
	_, _ = Plugins()
	return fpDigest
}

func parseBundle(raw []byte) ([]*FirstParty, string, error) {
	var doc bundleDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, "", fmt.Errorf("plugins: firstparty.json: %w", err)
	}
	var out []*FirstParty
	seen := map[string]bool{}
	for _, p := range doc.Plugins {
		m, errs := pluginmanifest.ValidateTrusted([]byte(p.Manifest), fppackage.BundleFiles(p.Strings, p.Files))
		if len(errs) > 0 {
			return nil, "", fmt.Errorf("plugins: first-party %s: %w", p.Folder, errs)
		}
		id, _ := m["id"].(string)
		if id != p.ID || seen[id] {
			return nil, "", fmt.Errorf("plugins: first-party %s: id %q twice or not its own", p.Folder, id)
		}
		seen[id] = true
		fp := &FirstParty{ID: id, Folder: p.Folder, Digest: p.Digest, Manifest: m, Strings: p.Strings, Statements: p.Statements,
			Files: p.Files}
		fp.Version, _ = m["version"].(string)
		trusted, err := trustedOf(m)
		if err != nil {
			return nil, "", fmt.Errorf("plugins: first-party %s: %w", p.Folder, err)
		}
		fp.Trusted = trusted
		for _, s := range m["stage"].([]any) {
			st := s.(map[string]any)
			name := st["name"].(string)
			fp.Stages = append(fp.Stages, name)
			if mr, _ := st["model_rules"].(string); mr != "" {
				if fp.ModelRules == nil {
					fp.ModelRules = map[string]string{}
				}
				fp.ModelRules[name] = mr
			}
		}
		out = append(out, fp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, doc.Digest, nil
}

func strs(v any) []string {
	l, _ := v.([]any)
	out := make([]string, 0, len(l))
	for _, x := range l {
		out = append(out, fmt.Sprint(x))
	}
	return out
}

func trustedOf(m map[string]any) (Trusted, error) {
	t, _ := m["trusted"].(map[string]any)
	db, _ := t["db"].(map[string]any)
	files, _ := t["files"].(map[string]any)
	s := func(k string) string { v, _ := t[k].(string); return v }
	out := Trusted{Runner: s("runner"), Component: s("component"), DBRead: strs(db["read"]), DBWrite: strs(db["write"]),
		Statements: s("statements"), Settings: strs(t["settings"]), FilesRead: strs(files["read"]),
		FilesWrite: strs(files["write"]), Exec: strs(t["exec"]), GPU: s("gpu"), Net: strs(t["net"]),
		Service: strs(t["service"]), Compute: strs(t["compute"])}
	if t["owns"] != nil {
		out.Owns = strs(t["owns"])
	}
	if t["host_ops"] != nil {
		out.HostOps = strs(t["host_ops"])
	}
	// the validated tables read as their structs (Epic 62 story 62.01)
	part := map[string]any{}
	for _, k := range []string{"screen", "action", "data", "catchup"} {
		if v, ok := t[k]; ok {
			part[k] = v
		}
	}
	raw, err := json.Marshal(part)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	return out, err
}

// ByID answers one embedded first-party plugin.
func ByID(id string) *FirstParty {
	l, _ := Plugins()
	for _, fp := range l {
		if fp.ID == id {
			return fp
		}
	}
	return nil
}

// ByStage answers the first-party plugin that defines a stage.
func ByStage(stage string) *FirstParty {
	l, _ := Plugins()
	for _, fp := range l {
		for _, s := range fp.Stages {
			if s == stage {
				return fp
			}
		}
	}
	return nil
}

// Package is a first-party package found on disk: its manifest's id and version, and the
// sha256 of its files.json.
type Package struct {
	ID        string
	Version   string
	FilesJSON []byte
}

// CheckPackage is story 54.22 §2: a first-party package is trusted when its files.json
// digest is the one the running release's verified checksums list under that package's own
// name (FilesJSONName of its id and the server's version, story 54.27 §2), its version is
// the server's, and its id is under tv.maktaba.. A digest listed under any other name
// (another plugin's files.json, any other release file) trusts nothing. The verified
// checksums come from releaseverify (the updater's own check); nil checksums trust nothing.
func CheckPackage(p Package, checksums releaseverify.Checksums, serverVersion string) error {
	if !strings.HasPrefix(p.ID, FirstPartyPrefix) {
		return &Error{Code: CodeTrustedUnsigned, Detail: p.ID + " is not a Maktaba id"}
	}
	serverVersion = components.CleanVersion(serverVersion)
	if p.Version != serverVersion {
		return &Error{Code: CodeTrustedVersion, Detail: p.ID + " " + p.Version + " is not " + serverVersion}
	}
	sum := sha256.Sum256(p.FilesJSON)
	name := FilesJSONName(p.ID, serverVersion)
	if d, ok := checksums[name]; !ok || !strings.EqualFold(d, hex.EncodeToString(sum[:])) {
		return &Error{Code: CodeTrustedUnsigned, Detail: p.ID + ": files.json is not the release's " + name}
	}
	return nil
}
