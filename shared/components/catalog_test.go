package components

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func load(t *testing.T, name string) error {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	_, err = Load(b)
	return err
}

// T01: the real catalog loads, with about 30 switchable components besides the Hunspell
// languages (Epic 52: one asset each, generated from a list), and requirements come first.
func TestDefaultLoads(t *testing.T) {
	c := Default()
	switchable := 0
	for _, comp := range c.Components() {
		if comp.Switchable && !strings.HasPrefix(comp.ID, "lang.hunspell.") {
			switchable++
		}
	}
	if switchable < 25 || switchable > 60 {
		t.Fatalf("%d switchable components, want about 30", switchable)
	}
	order := c.Order()
	// Story 54.53: everything that runs says whether a person waits on it
	for id, want := range map[string]string{"search.semantic": ResponseInteractive, "llm": ResponseInteractive,
		"transcription": ResponseBackground, "model.whisper-turbo": ""} {
		if comp, _ := c.Get(id); comp.Response != want {
			t.Errorf("%s: response %q, want %q", id, comp.Response, want)
		}
	}
	if len(order) != len(c.IDs()) {
		t.Fatalf("order has %d ids, catalog %d", len(order), len(c.IDs()))
	}
	before := func(a, b string) {
		t.Helper()
		ia, ib := slices.Index(order, a), slices.Index(order, b)
		if ia < 0 || ib < 0 || ia > ib {
			t.Errorf("Order(): %s (%d) must come before %s (%d)", a, ia, b, ib)
		}
	}
	before("runtime.ml", "transcription")
	before("model.whisper-turbo", "transcription")
	before("transcription", "subtitles")
	before("livetv", "livetv.slots")
	before("cloud.link", "cloud.relay")
}

func TestAccessors(t *testing.T) {
	c := Default()
	cases := []struct {
		got  func() (*Component, bool)
		want string
	}{
		{func() (*Component, bool) { return c.ByStage("transcribe") }, "transcription"},
		{func() (*Component, bool) { return c.ByStage("scan") }, "core.pipeline"},
		{func() (*Component, bool) { return c.ByStage("plex_livetv") }, "ext.plex"},
		{func() (*Component, bool) { return c.ByProcess("pipeline", "stt-3") }, "transcription"},
		{func() (*Component, bool) { return c.ByProcess("pipeline", "") }, "core.pipeline"},
		{func() (*Component, bool) { return c.ByProcess("pipeline", "index") }, "search.semantic"},
		{func() (*Component, bool) { return c.ByProcess("tv-slot", "amber") }, "livetv.slots"},
		{func() (*Component, bool) { return c.ByProcess("ollama", "") }, "llm"},
		{func() (*Component, bool) { return c.ByLoop("api", "tvchange_controller") }, "livetv"},
		{func() (*Component, bool) { return c.ByLoop("pipeline", "channel-topup") }, "livetv"},
		{func() (*Component, bool) { return c.Get("llm") }, "llm"},
	}
	for i, tc := range cases {
		comp, ok := tc.got()
		if !ok || comp.ID != tc.want {
			t.Errorf("case %d: got %v, want %s", i, comp, tc.want)
		}
	}
	if _, ok := c.ByStage("nonsense"); ok {
		t.Error("an unknown stage has a component")
	}
	if _, ok := c.ByProcess("pipeline", "stt"); ok && len(c.MatchProcesses("pipeline", "stt")) != 0 {
		t.Error("stt-* must not match a bare stt")
	}
	reqs := c.Requires("transcription")
	if len(reqs) != 2 || !slices.Equal(reqs[0].AnyOf, []string{"runtime.ml"}) ||
		!slices.Equal(reqs[1].AnyOf, []string{"model.whisper-turbo", "model.whisper-large-v3", "model.whisper-medium", "model.whisper-small", "model.whisper-base", "model.whisper-tiny"}) {
		t.Fatalf("Requires(transcription) = %v", reqs)
	}
	if deps := c.Dependents("livetv"); !slices.Contains(deps, "livetv.slots") || !slices.Contains(deps, "ext.cloudflare_stream") {
		t.Fatalf("Dependents(livetv) = %v", deps)
	}
	tr, _ := c.Get("transcription")
	if tr.Drain.GraceS != 120 || !tr.Drain.Checkpoint {
		t.Fatalf("transcription drain = %+v", tr.Drain)
	}
	lv, _ := c.Get("livetv")
	if lv.StopGraceS != DefaultStopGraceS {
		t.Fatalf("a loop's stop grace defaults to %d, got %d", DefaultStopGraceS, lv.StopGraceS)
	}
	th, _ := c.Get("media.thumbnails")
	if th.Drain.GraceS != DefaultDrainGraceS || th.StopGraceS != 0 {
		t.Fatalf("defaults: %+v %d", th.Drain, th.StopGraceS)
	}
	wt, _ := c.Get("model.whisper-turbo")
	if !strings.Contains(wt.SourceFor("darwin-arm64"), "mlx-community") || !strings.Contains(wt.SourceFor("linux-amd64"), "faster-whisper") {
		t.Fatalf("whisper-turbo sources: %q / %q", wt.SourceFor("darwin-arm64"), wt.SourceFor("linux-amd64"))
	}
	if !c.IsReason("dependency_off") || c.IsReason("nonsense") || !c.IsPhase(PhaseRunning) {
		t.Fatal("IsReason / IsPhase")
	}
	full := c.InBundle("full")
	if !slices.Contains(full, "transcription") || slices.Contains(c.InBundle("core"), "transcription") {
		t.Fatalf("bundles: full %v", full)
	}
}

// T02: a requirement cycle is a load error that names it.
func TestCycleIsAnError(t *testing.T) {
	err := load(t, "cycle.toml")
	if err == nil || !strings.Contains(err.Error(), "requires cycle: a -> b -> a") {
		t.Fatalf("got %v", err)
	}
}

// T03: an unknown field names the field (and the component).
func TestUnknownFieldIsAnError(t *testing.T) {
	err := load(t, "unknown_field.toml")
	if err == nil || !strings.Contains(err.Error(), `unknown field "stagez"`) || !strings.Contains(err.Error(), "(a)") {
		t.Fatalf("got %v", err)
	}
}

// T10: core.* is never switchable.
func TestCoreSwitchableIsAnError(t *testing.T) {
	err := load(t, "core_switchable.toml")
	if err == nil || !strings.Contains(err.Error(), "core.* components must have switchable = false") {
		t.Fatalf("got %v", err)
	}
}

// T11: conflicts are listed on both sides.
func TestConflictsOnOneSideIsAnError(t *testing.T) {
	err := load(t, "conflicts_one_side.toml")
	if err == nil || !strings.Contains(err.Error(), "conflicts must be listed on both sides") {
		t.Fatalf("got %v", err)
	}
}

// A stage in two components names both.
func TestStageInTwoComponentsIsAnError(t *testing.T) {
	err := load(t, "stage_twice.toml")
	if err == nil || !strings.Contains(err.Error(), `stage "thumbnail" is in both a and b`) {
		t.Fatalf("got %v", err)
	}
}

func TestFieldRules(t *testing.T) {
	base, err := os.ReadFile(filepath.Join("testdata", "conflicts_one_side.toml"))
	if err != nil {
		t.Fatal(err)
	}
	fixed := strings.Replace(string(base), `conflicts = ["b"]`, "", 1)
	if _, err := Load([]byte(fixed)); err != nil {
		t.Fatalf("the fixed fixture must load: %v", err)
	}
	cases := map[string]struct{ from, to, want string }{
		"bad kind":             {`kind      = "loop"`, `kind      = "loop+stages"`, `bad kind`},
		"kind without list":    {`kind      = "loop"`, `kind      = "stages+loop"`, `but no stages`},
		"bad group":            {`group     = "system"`, `group     = "nope"`, `bad group`},
		"bad title key":        {`title_key = "components.a.title"`, `title_key = "x"`, `title_key must be`},
		"bad platform":         {`platforms = ["linux-amd64"]`, `platforms = ["beos"]`, `bad platforms entry`},
		"unknown requirement":  {`since     = "0.3.66"`, "since = \"0.3.66\"\nrequires = [\"zz\"]", `requires unknown component "zz"`},
		"bad since":            {`since     = "0.3.66"`, `since     = "soon"`, `since must be`},
		"only core unswitched": {`since     = "0.3.66"`, "since = \"0.3.66\"\nswitchable = false", `only core.*`},
		"no starts":            {"starts    = [\"work\"]\n", "", `starts is required`},
		"no gives":             {"gives     = [\"metadata\"]\n", "", `gives is required`},
		"bad starts":           {`starts    = ["work"]`, `starts    = ["magic"]`, `not "magic"`},
		"bad gives":            {`gives     = ["metadata"]`, `gives     = ["magic"]`, `not "magic"`},
		"an asset's":           {"kind      = \"loop\"\nstarts    = [\"work\"]", "kind      = \"asset\"\nstarts    = [\"work\"]", `is not for an asset`},
		"bad loop host":        {`loops     = ["api:a"]`, `loops     = ["web:a"]`, `bad loops entry`},
		"asset with loops":     {`kind      = "loop"`, `kind      = "asset"`, `an asset has no loops`},
		"source on non-asset":  {`since     = "0.3.66"`, "since = \"0.3.66\"\nsource = \"hf:x\"", `for assets only`},
		"unknown feature":      {`since     = "0.3.66"`, "since = \"0.3.66\"\nfeatures = [\"nope\"]", `bad features entry`},
		"bad phases":           {`"failed"]`, `"failed", "zz"]`, `phases must be exactly`},
	}
	for name, tc := range cases {
		src := strings.Replace(fixed, tc.from, tc.to, 1)
		if src == fixed {
			t.Fatalf("%s: the replacement did not apply", name)
		}
		_, err := Load([]byte(src))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
	}
}

// T09 (Go side): the dump of the embedded catalog is testdata/catalog.dump.json, which
// the pipeline's loader must answer too ("make catalog-sync" rewrites it).
func TestDumpMatchesTheSharedFixture(t *testing.T) {
	got, err := Default().Dump()
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join("testdata", "catalog.dump.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("testdata/catalog.dump.json is stale: run make catalog-sync")
	}
}

// Every licence a component names is a flag of the API's declarations.
func TestLicencesAreDeclaredFlags(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "api", "internal", "flags", "declarations.go"))
	if err != nil {
		t.Skipf("the API's flag declarations are not beside this module: %v", err)
	}
	for _, comp := range Default().Components() {
		if comp.Licence == "" {
			continue
		}
		if !regexp.MustCompile(`=\s*"` + regexp.QuoteMeta(comp.Licence) + `"`).Match(b) {
			t.Errorf("%s: licence %q is not a flag in api/internal/flags/declarations.go", comp.ID, comp.Licence)
		}
	}
}

// The copy the pipeline embeds is this file, byte for byte (T05, Go side).
func TestPipelineCopyIsCurrent(t *testing.T) {
	copyPath := filepath.Join("..", "..", "pipeline", "src", "maktaba_pipeline", "components", "catalog.toml")
	b, err := os.ReadFile(copyPath)
	if err != nil {
		t.Skipf("no pipeline beside this module: %v", err)
	}
	if !bytes.Equal(b, Raw()) {
		t.Fatal("pipeline/src/maktaba_pipeline/components/catalog.toml differs: run make catalog-sync")
	}
}

// Story 51.15 T11: a model's source is pinned to a commit (or an ollama digest) and has
// its files; a branch, an unpinned source or a file of no source is refused, naming the
// entry.
func TestModelSourcesArePinned(t *testing.T) {
	raw := string(Raw())
	const medium = `source     = "hf:Systran/faster-whisper-medium@08e178d48790749d25932bbc082711ddcfdfbc4f"`
	if !strings.Contains(raw, medium) {
		t.Fatal("the test's anchor is gone from the catalog")
	}
	for name, c := range map[string]struct{ old, new, want string }{
		"branch": {medium, `source     = "hf:Systran/faster-whisper-medium@main"`,
			`component model.whisper-medium: source "hf:Systran/faster-whisper-medium@main" must be pinned`},
		"unpinned": {medium, `source     = "hf:Systran/faster-whisper-medium"`, "must be pinned"},
		"other commit, no files": {`darwin-arm64 = "hf:mlx-community/whisper-large-v3-turbo@a4aaeec0636e6fef84abdcbe3544cb2bf7e9f6fb" }`,
			`darwin-arm64 = "hf:mlx-community/whisper-large-v3-turbo@` + strings.Repeat("1", 40) + `" }`, "has no files"},
		"ollama tag":         {`"ollama:qwen2.5:7b@sha256:`, `"ollama:qwen2.5:7b@latest`, "must be pinned as ollama"},
		"gated not an asset": {`kind      = "loop"`, "kind      = \"loop\"\ngated     = true", "for assets only"},
	} {
		src := strings.Replace(raw, c.old, c.new, 1)
		if src == raw {
			t.Fatalf("%s: nothing replaced", name)
		}
		_, err := Load([]byte(src))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v; want %q", name, err, c.want)
		}
	}
	m, _ := Default().Get("model.whisper-turbo")
	if len(m.FilesOf(m.SourceFor("darwin-arm64"))) == 0 || len(m.FilesOf(m.Source)) == 0 {
		t.Fatal("model.whisper-turbo has no files for one of its sources")
	}
	if c, _ := Default().Get("model.cohere-arabic"); !c.Gated {
		t.Fatal("model.cohere-arabic is gated")
	}
}

// Epic 52 (story 52.16): word review owns word_check (and, story 62.09, Fix everywhere's
// review_fix), needs runtime.lang, wants the Arabic
// and English packs and the CAMeL database; every Hunspell language is an asset no bundle
// installs.
func TestWordReviewComponents(t *testing.T) {
	c := Default()
	byID := map[string]*Component{}
	for _, comp := range c.Components() {
		byID[comp.ID] = comp
	}
	rw, ok := byID["review.words"]
	if !ok {
		t.Fatal("no review.words")
	}
	if rw.Kind != "stages" || strings.Join(rw.Stages, ",") != "word_check,review_fix" {
		t.Fatalf("review.words: %+v", rw)
	}
	if strings.Join(rw.Requires, ",") != "runtime.lang" ||
		strings.Join(rw.Wants, ",") != "lang.ar,lang.en,model.refine" {
		t.Fatalf("review.words requirements: %v wants %v", rw.Requires, rw.Wants)
	}
	for _, id := range []string{"runtime.lang", "lang.ar", "lang.en", "lang.hunspell.fr", "lang.hunspell.de"} {
		comp, ok := byID[id]
		if !ok {
			t.Fatalf("no %s", id)
		}
		if comp.Kind != "asset" {
			t.Fatalf("%s: %+v", id, comp)
		}
		if strings.HasPrefix(id, "lang.hunspell.") && len(comp.Bundles) != 0 {
			t.Fatalf("%s is in bundles %v", id, comp.Bundles)
		}
	}
}

// Epic 53 story 53.05: safe mode's set is catalog ids, and the env turns it on.
func TestSafeModeComponentsAreInTheCatalog(t *testing.T) {
	cat := Default()
	for _, id := range SafeModeComponents {
		if id == "logs.index" {
			continue // joins the catalog with the log index role (story 53.18, with 53.09)
		}
		if _, ok := cat.Get(id); !ok {
			t.Errorf("safe mode names %s, which the catalog does not have", id)
		}
	}
	if !SafeModeAllows("core.api") || SafeModeAllows("core.pipeline") {
		t.Error("safe mode runs the api, not the pipeline")
	}
	t.Setenv(EnvSafeMode, "1")
	if !SafeModeOn() {
		t.Error("MAKTABA_COMPONENTS_SAFE_MODE=1 is safe mode")
	}
	t.Setenv(EnvSafeMode, "")
	if SafeModeOn() {
		t.Error("unset is no safe mode")
	}
}

// Story 54.27 §3: a component with stages names the first-party plugin that implements
// them; a plugin field elsewhere, or a third-party id, is an error.
func TestPluginField(t *testing.T) {
	err := load(t, "plugin_field.toml")
	if err == nil || !strings.Contains(err.Error(), "livetv.inprocess: plugin names a first-party plugin") {
		t.Fatalf("got %v", err)
	}
	if strings.Contains(err.Error(), "classify:") {
		t.Fatalf("a valid plugin field refused: %v", err)
	}
	// story 54.55: an extension may name its plugin with no stage of its own; a loop may not
	src := string(mustRead(t, "plugin_field.toml"))
	src = strings.Replace(src, "kind       = \"loop\"", "kind       = \"extension\"", 1)
	src = strings.Replace(src, "loops      = [\"pipeline:x\"]\n", "", 1)
	src = strings.Replace(src, "dev.example.x", "tv.maktaba.x", 1)
	if _, err := Load([]byte(src)); err != nil && strings.Contains(err.Error(), "plugin names") {
		t.Fatalf("an extension's plugin refused: %v", err)
	}
	src = strings.Replace(src, "kind       = \"extension\"", "kind       = \"loop\"", 1)
	if _, err := Load([]byte(src)); err == nil || !strings.Contains(err.Error(), "livetv.inprocess: plugin names") {
		t.Fatalf("a loop's plugin taken: %v", err)
	}
	if c, ok := Default().Get("transcription.tinyasr"); !ok || c.Plugin != "tv.maktaba.tinyasr" || len(c.Stages) != 0 {
		t.Fatalf("transcription.tinyasr: %+v", c)
	}
	for _, c := range Default().Components() {
		if c.Plugin != "" && !strings.HasPrefix(c.Plugin, "tv.maktaba.") {
			t.Fatalf("%s: plugin %s", c.ID, c.Plugin)
		}
	}
}

// Story 50.35 T03: feature_any is read, and refused for a feature that isn't one, an id the
// catalog lacks, a member that doesn't list the feature, or an id in two groups of a feature.
// The pipeline's loader reads the same fixtures.
func TestFeatureAny(t *testing.T) {
	cat, err := Load(mustRead(t, "feature_any_ok.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if g := cat.FeatureAny["live_tv"]; len(g) != 1 || !slices.Equal(g[0], []string{"a", "b"}) {
		t.Fatalf("feature_any %v", cat.FeatureAny)
	}
	for file, want := range map[string]string{
		"feature_any_unknown_feature.toml": `feature_any: "nope" is not a feature`,
		"feature_any_unknown_id.toml":      `feature_any.live_tv: unknown component "zz"`,
		"feature_any_not_listed.toml":      `feature_any.youtube: component a does not list the feature youtube`,
		"feature_any_two_groups.toml":      `feature_any.live_tv: component b is in two groups`,
	} {
		if _, err := Load(mustRead(t, file)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", file, err, want)
		}
	}
	// story 50.15: remote_access is the relay or direct access
	if g := Default().FeatureAny["remote_access"]; len(g) != 1 || !slices.Equal(g[0], []string{"cloud.relay", "cloud.direct"}) {
		t.Errorf("the embedded catalog's feature_any is %v", Default().FeatureAny)
	}
}

func mustRead(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// story 35.17: the home's web certificate is kept by a loop no bundle can leave out, so
// the apps reach a home over HTTPS with or without its cluster component
func TestTheWebCertificateLoopIsAlwaysOn(t *testing.T) {
	comp, ok := Default().ByLoop("api", "home_web_cert")
	if !ok {
		t.Fatal("api:home_web_cert is not in the catalog")
	}
	if comp.ID != "core.api" || comp.Switchable {
		t.Fatalf("api:home_web_cert belongs to %s (switchable %v), want core.api", comp.ID, comp.Switchable)
	}
	for _, b := range Bundles {
		if !slices.Contains(comp.Bundles, b) {
			t.Fatalf("api:home_web_cert is not in bundle %s", b)
		}
	}
}
