package plugins

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster/clustertest"
	svc "github.com/Hamza-Labs-Core/Maktaba/api/internal/components"
	pl "github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/catalog"
	"github.com/Hamza-Labs-Core/Maktaba/shared/plugins/pluginsig"
)

// cdnFiles is the store's files.
type cdnFiles map[string][]byte

func (c cdnFiles) Get(_ context.Context, name string) ([]byte, error) {
	if b, ok := c[name]; ok {
		return b, nil
	}
	return nil, errors.New("404 " + name)
}

// placing is a supervisor that places any package it is handed: its bytes are "id version".
type placing struct{ packages }

func (p *placing) InstallMaktaba(_ context.Context, r io.Reader) (*pl.Installed, error) {
	b, _ := io.ReadAll(r)
	id, version, _ := strings.Cut(string(b), " ")
	return &pl.Installed{PluginID: id, Version: version, Digest: strings.Repeat("e", 64), Path: "/x", ReviewLevel: "reviewed"}, nil
}

// storeOf is a store that lists one free version of a plugin, signed by TEST keys (made from
// public labels; no real build trusts them).
func storeOf(t *testing.T, id, version string) (cdnFiles, *pluginsig.Root) {
	t.Helper()
	now := time.Now()
	key := func(label string) pluginsig.Signer {
		seed := sha256.Sum256([]byte("maktaba-plugins TEST KEY, never for production: " + label))
		return pluginsig.NewSigner(seed[:])
	}
	sign := func(kind string, signed any, by pluginsig.Signer) []byte {
		t.Helper()
		raw, err := pluginsig.SignEnvelope(kind, signed, by)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	at := func(d time.Duration) string { return pluginsig.FormatTime(now.Add(d)) }
	rootKey, storeKey := key("root-1"), key("store-1")
	root, err := pluginsig.ParseRoot(sign(pluginsig.KindRoot, pluginsig.RootSigned{Version: 1, Threshold: 1,
		Keys: []pluginsig.RootKey{{ID: rootKey.ID, Public: rootKey.Public()}}}, rootKey))
	if err != nil {
		t.Fatal(err)
	}
	body := []byte(id + " " + version)
	sum := sha256.Sum256(body)
	h := hex.EncodeToString(sum[:])
	return cdnFiles{
		h + ".mkplugin": body,
		"store-keys.json": sign(pluginsig.KindStoreKeys, pluginsig.StoreKeysSigned{Version: 1, Expires: at(300 * 24 * time.Hour),
			Keys: []pluginsig.StoreKey{{ID: storeKey.ID, Public: storeKey.Public(), Use: pluginsig.UseStore,
				NotBefore: at(-24 * time.Hour), NotAfter: at(300 * 24 * time.Hour)}}}, rootKey),
		"revoked.json": sign(pluginsig.KindRevoked, pluginsig.RevokedSigned{Version: 1, Issued: at(-time.Minute),
			Expires: at(47 * time.Hour), Entries: []pluginsig.RevocationEntry{}}, storeKey),
		"catalog-1.json": sign(pluginsig.KindCatalog, pluginsig.CatalogSigned{Version: 1, Issued: at(-time.Minute),
			Expires: at(6 * 24 * time.Hour), APIMajor: 1, Plugins: []pluginsig.CatalogPlugin{{ID: id, Developer: "Maktaba",
				Names: map[string]string{"en": "P", "ar": "ب"}, Summaries: map[string]string{"en": "", "ar": ""}, Tags: []string{},
				Price: "free", Machine: []string{}, Versions: []pluginsig.CatalogVersion{{Version: version, SHA256: h, Size: int64(len(body)),
					URL: "https://plugins-cdn.maktaba.tv/" + h + ".mkplugin", Maktaba: "=" + version, PluginAPI: "1.0", Platforms: []string{"any"},
					Capabilities: []string{}, ReviewLevel: "reviewed", Released: at(-time.Hour)}}}}}, storeKey),
	}, root
}

// Stories 54.45 and 54.46 §2: on a home that never opened the store, a tagged release that does
// not carry a plugin installs it from the store. The answer says what really happened: a
// plugin that cannot be turned on is installed and off, with why and what is in its way; once
// nothing is, it is on.
func TestInstallingFromTheStoreAnswersWhetherItIsOn(t *testing.T) {
	const id = "tv.maktaba.livetv-slots"
	ctx := context.Background()
	db, _ := clustertest.ScratchDB(t)
	s := svc.NewService(db)
	l := &pl.Lifecycle{DB: db, Components: s, Sup: &placing{}, Version: "v0.3.90", Bundled: func(string) bool { return false }}
	s.Plugins = l
	files, root := storeOf(t, id, "0.3.90")
	r := chi.NewRouter()
	(&Admin{L: l, Catalog: &catalog.Service{DB: db, Store: files, StateDir: t.TempDir(), Root: root}}).Mount(r)
	f := &pubFixture{t: t, r: r, s: s, admin: &principal.Principal{IsAdmin: true}}
	owner := svc.Actor{By: "owner", Source: "web"}
	want := func(cid, w string) {
		t.Helper()
		if _, err := s.Apply(ctx, svc.Request{Changes: []svc.Change{{ID: cid, Want: w}}}, owner); err != nil {
			t.Fatal(err)
		}
	}
	want("livetv.slots", "absent")
	want("livetv.inprocess", "enabled")
	code, got := f.send(f.admin, http.MethodPost, "/api/plugins/"+id+"/install", `{"enable": true}`)
	res, _ := got["result"].(map[string]any)
	if code != http.StatusOK || got["id"] != id || got["want"] != "installed" || got["source"] != "store" || got["version"] != "0.3.90" {
		t.Fatalf("install beside a conflict: %d %v", code, got)
	}
	if res["enabled"] != false || res["enable_error"] != "component_conflicts" || byComponent(res["enable_conflicts"], "livetv.inprocess") == nil {
		t.Fatalf("the install's result hides that it is off: %v", res)
	}
	want("livetv.inprocess", "installed")
	code, got = f.send(f.admin, http.MethodPost, "/api/plugins/"+id+"/install", `{"enable": true}`)
	res, _ = got["result"].(map[string]any)
	if code != http.StatusOK || got["want"] != "enabled" || res["enabled"] != true || res["enable_error"] != nil {
		t.Fatalf("install with nothing in the way: %d %v", code, got)
	}
}
