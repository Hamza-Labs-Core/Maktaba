package plugins

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	svc "github.com/Hamza-Labs-Core/Maktaba/api/internal/components"
	pl "github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/inventory"
)

// Epic 62 story 62.06 §4: DELETE /api/plugins/{id}?purge=true answers 409
// plugin_delete_itemised with the data page's path for any plugin, a Maktaba plugin (whether
// another component needs it or not) or any other, and nothing changes. A plain removal of a
// Maktaba plugin another component needs is still refused with what needs it.
func TestPurgeIsRefusedForEveryPlugin(t *testing.T) {
	db := sqliteComponentsDB(t)
	s := svc.NewService(db)
	l := &pl.Lifecycle{DB: db, Components: s}
	r := chi.NewRouter()
	(&Admin{L: l}).Mount(r)
	admin := &principal.Principal{UserID: "00000000-0000-0000-0000-0000000000a1", IsAdmin: true, AccessAllLibraries: true}

	call := func(method, path string) (int, map[string]any) {
		t.Helper()
		req := httptest.NewRequest(method, path, nil)
		req = req.WithContext(principal.WithPrincipal(req.Context(), admin))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}

	ctx := context.Background()
	actor := svc.Actor{By: "owner", Source: "web"}
	for _, cid := range []string{"transcription", "subtitles"} {
		if _, err := s.Apply(ctx, svc.Request{Changes: []svc.Change{{ID: cid, Want: "enabled"}}}, actor); err != nil {
			t.Fatalf("enable %s: %v", cid, err)
		}
	}

	for _, id := range []string{"tv.maktaba.transcription", "tv.maktaba.thumbnails", "dev.example.tagger"} {
		code, got := call(http.MethodDelete, "/api/plugins/"+id+"?purge=true")
		if code != http.StatusConflict || got["code"] != inventory.CodeItemised ||
			got["data_page"] != "/settings/plugins/"+id+"/data" || got["plugin"] != id {
			t.Fatalf("purge %s: %d %v, want 409 %s", id, code, got, inventory.CodeItemised)
		}
	}
	for _, cid := range []string{"transcription", "media.thumbnails"} {
		if d, err := s.Show(ctx, cid); err != nil || d.Want != "enabled" {
			t.Fatalf("a refused purge changed %s: %+v %v", cid, d.Want, err)
		}
	}
	var audits int
	_ = db.QueryRow(`SELECT count(*) FROM audit_log WHERE action NOT LIKE 'component.%'`).Scan(&audits)
	if audits != 0 {
		t.Fatalf("a refused purge wrote %d audit rows", audits)
	}

	// a plain removal of a plugin subtitles needs: component_required_by, as before
	code, got := call(http.MethodDelete, "/api/plugins/tv.maktaba.transcription")
	if code != http.StatusConflict || got["code"] != svc.CodeRequiredBy {
		t.Fatalf("remove a required plugin: %d %v, want 409 %s", code, got, svc.CodeRequiredBy)
	}
	reqBy, _ := got["required_by"].([]any)
	names := make([]string, 0, len(reqBy))
	for _, x := range reqBy {
		names = append(names, x.(string))
	}
	if !slices.Contains(names, "subtitles") {
		t.Fatalf("required_by = %v, want subtitles", names)
	}
}
