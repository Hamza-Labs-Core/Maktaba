package plugins

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	svc "github.com/Hamza-Labs-Core/Maktaba/api/internal/components"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components"
)

// Stories 54.45 and 54.46: a Maktaba plugin installed from its store package is its
// component's want, with no install, grant or plugin.<id> row; where it came from is shown;
// a refused package changes nothing; and removing it, or taking it back from the release,
// forgets the package.
func TestAMaktabaPluginFromTheStore(t *testing.T) {
	const id = "tv.maktaba.subtitles"
	f := newLC(t)
	ctx := context.Background()
	want := func() string {
		t.Helper()
		d, err := f.l.Components.Show(ctx, "subtitles")
		if err != nil {
			t.Fatal(err)
		}
		return d.Want
	}
	source := func() string {
		t.Helper()
		d, err := f.l.Show(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return d.Source
	}
	set := func(w string) {
		t.Helper()
		if _, err := f.l.Components.Apply(ctx, svc.Request{Changes: []svc.Change{{ID: "subtitles", Want: w}}}, admin); err != nil {
			t.Fatal(err)
		}
	}
	install := func(enable bool) (*InstallResult, error) {
		return f.l.InstallPublished(ctx, InstallRequest{Package: strings.NewReader(id), ExpectID: id, Enable: enable}, admin)
	}
	set(components.WantAbsent)
	if in, err := f.l.PublishedInstalled(ctx); err != nil || in[id] != "" || in["tv.maktaba.thumbnails"] != "0.3.83" {
		t.Fatalf("installed: %v %v", in, err)
	}

	// the supervisor refuses the package: nothing changes
	f.sup.refuse = problem(http.StatusBadRequest, "plugin_trusted_unsigned", "no")
	if _, err := install(true); asProblem(err) == nil || asProblem(err).Code != "plugin_trusted_unsigned" || want() != components.WantAbsent {
		t.Fatalf("a refused package: %v, want %s", err, want())
	}
	f.sup.refuse = nil

	// a version the store withdrew: its files go, and it stays away
	f.l.Revoked = func(rid, v, _ string) (string, bool) { return "malware", rid == id && v == "0.3.83" }
	if _, err := install(true); asProblem(err) == nil || asProblem(err).Code != CodeRevoked || want() != components.WantAbsent ||
		!slices.Equal(f.sup.removed, []string{id}) {
		t.Fatalf("a withdrawn version: %v, want %s, removed %v", err, want(), f.sup.removed)
	}
	f.l.Revoked, f.sup.removed = nil, nil

	// installed, off
	r, err := install(false)
	if err != nil || r.Already || r.Updated || r.Enabled || want() != components.WantInstalled || source() != SourceStore {
		t.Fatalf("install: %+v %v, want %s, source %s", r, err, want(), source())
	}
	// again, and turned on
	if r, err = install(true); err != nil || !r.Enabled || r.EnableError != "" || want() != components.WantEnabled {
		t.Fatalf("install and turn on: %+v %v", r, err)
	}
	// one that is on stays on
	if r, err = install(false); err != nil || !r.Enabled || want() != components.WantEnabled {
		t.Fatalf("install over one that is on: %+v %v", r, err)
	}
	if n := f.count(t, `SELECT (SELECT count(*) FROM plugin_installs) + (SELECT count(*) FROM plugin_grants)
		+ (SELECT count(*) FROM components WHERE id LIKE 'plugin.%')`); n != 0 {
		t.Fatalf("%d third-party rows for a Maktaba plugin", n)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'plugin.install' AND payload->'after'->>'source' = 'store'`); n != 3 {
		t.Fatalf("%d install audits", n)
	}
	if len(f.sup.removed) != 0 {
		t.Fatalf("removed %v", f.sup.removed)
	}

	// forgotten once; a plugin with no package is left alone
	for range 2 {
		if err := f.l.DropStorePackage(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(f.sup.removed, []string{id}) || source() != SourceRelease {
		t.Fatalf("dropped: removed %v, source %s", f.sup.removed, source())
	}

	// a release that does not carry it: it can only come from the store, and says so
	f.l.Bundled = func(string) bool { return false }
	set(components.WantAbsent)
	if source() != SourceStore {
		t.Fatalf("source of a plugin this release does not carry: %s", source())
	}
	f.l.Sup = nil
	if _, err := install(false); asProblem(err) == nil || asProblem(err).Code != CodeNoSupervisor {
		t.Fatalf("no supervisor: %v", err)
	}
}

// Story 54.45: what is kept of a store package commits with its component's change. When it
// cannot be written, the plugin is not half installed: its component stays away, its files
// go, and an install over one that is here leaves that one's want alone.
func TestAFailedStoreInstallLeavesNothing(t *testing.T) {
	const id = "tv.maktaba.subtitles"
	f := newLC(t)
	ctx := context.Background()
	want := func() string {
		t.Helper()
		d, err := f.l.Components.Show(ctx, "subtitles")
		if err != nil {
			t.Fatal(err)
		}
		return d.Want
	}
	install := func() error {
		_, err := f.l.InstallPublished(ctx, InstallRequest{Package: strings.NewReader(id), ExpectID: id, Enable: true}, admin)
		return err
	}
	set := func(w string) {
		t.Helper()
		if _, err := f.l.Components.Apply(ctx, svc.Request{Changes: []svc.Change{{ID: "subtitles", Want: w}}}, admin); err != nil {
			t.Fatal(err)
		}
	}
	rows := func() int {
		return f.count(t, `SELECT (SELECT count(*) FROM app_settings WHERE key LIKE 'plugins.package.%')
			+ (SELECT count(*) FROM audit_log WHERE action = 'plugin.install')`)
	}
	for _, table := range []string{"app_settings", "audit_log"} {
		set(components.WantAbsent)
		f.sup.removed = nil
		// the audit's failure is the last write's: what came before it goes back too
		when := map[string]string{"app_settings": `NEW.key LIKE 'plugins.package.%'`, "audit_log": `NEW.action = 'plugin.install'`}[table]
		if _, err := f.db.Exec(`CREATE FUNCTION no_` + table + `() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'disk full'; END $$;
			CREATE TRIGGER no_` + table + ` BEFORE INSERT ON ` + table + ` FOR EACH ROW WHEN (` + when + `) EXECUTE FUNCTION no_` + table + `()`); err != nil {
			t.Fatal(err)
		}
		if err := install(); err == nil || want() != components.WantAbsent || rows() != 0 || !slices.Equal(f.sup.removed, []string{id}) {
			t.Fatalf("%s refused: %v, want %s, %d rows, removed %v", table, err, want(), rows(), f.sup.removed)
		}
		set(components.WantEnabled)
		if err := install(); err == nil || want() != components.WantEnabled || rows() != 0 {
			t.Fatalf("%s refused over one that is on: %v, want %s, %d rows", table, err, want(), rows())
		}
		if _, err := f.db.Exec(`DROP TRIGGER no_` + table + ` ON ` + table); err != nil {
			t.Fatal(err)
		}
	}
	set(components.WantAbsent)
	if err := install(); err != nil || want() != components.WantEnabled || rows() != 2 {
		t.Fatalf("after the failures: %v, want %s, %d rows", err, want(), rows())
	}
}

// A server's version is its packages' whatever the release's tag says.
func TestAMaktabaPluginsVersionHasNoV(t *testing.T) {
	f := newLC(t)
	f.l.Version = "v0.3.83"
	if in, err := f.l.PublishedInstalled(context.Background()); err != nil || in["tv.maktaba.thumbnails"] != "0.3.83" {
		t.Fatalf("installed: %v %v", in["tv.maktaba.thumbnails"], err)
	}
}
