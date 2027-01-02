package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/config"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/supervisor"
	"github.com/Hamza-Labs-Core/Maktaba/shared/go/ports"
)

// cloudFixture is a home whose restarts are counted; the keys directory is the temp
// server.toml's folder (config.KeysDir).
func cloudFixture(t *testing.T, body string) (*configAdmin, http.Handler, string, *int) {
	t.Helper()
	t.Setenv("MAKTABA_ROLE", "")
	t.Setenv(ports.EnvOffline, "")
	c, h, path := configAdminFixture(t, body)
	n := 0
	c.reload = func() { n++ }
	return c, h, path, &n
}

func cloudGet(t *testing.T, h http.Handler) (cloudDoc, string) {
	t.Helper()
	rec := configCall(h, "GET", "/config/cloud", "tok", "")
	var d cloudDoc
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &d) != nil {
		t.Fatalf("GET /config/cloud: %d %s", rec.Code, rec.Body)
	}
	return d, rec.Body.String()
}

func claimHome(t *testing.T) {
	t.Helper()
	if err := os.WriteFile(supervisor.RelayCredPath(), []byte("sealed"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCloudConnect(t *testing.T) {
	_, h, path, restarts := cloudFixture(t, "[server]\nlisten = \"0.0.0.0:8080\"\nunknown_knob = 1\n")
	if d, _ := cloudGet(t, h); d != (cloudDoc{CanConnect: true, CanRestart: true}) {
		t.Fatalf("a home never connected: %+v", d)
	}
	rec := configCall(h, "POST", "/config/cloud/connect", "tok",
		`{"claim_code":" abcd2345 ","slug":"our-house","name":" Our house "}`)
	if rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), `"restarting":true`) || *restarts != 1 {
		t.Fatalf("connect: %d %s (restarts %d)", rec.Code, rec.Body, *restarts)
	}
	cfg, _, err := config.LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Cloud.Enabled || cfg.Cloud.ClaimCode != "ABCD2345" || cfg.Cloud.Slug != "our-house" || cfg.Cloud.Name != "Our house" {
		t.Fatalf("saved: %+v", cfg.Cloud)
	}
	if !supervisor.RelayWanted(cfg) {
		t.Fatal("the next start would not run the relay agent")
	}
	if raw, _ := os.ReadFile(path); !strings.Contains(string(raw), "unknown_knob") {
		t.Errorf("another key was lost:\n%s", raw)
	}

	// waiting for the cloud: configured, not claimed, and the code is never given back
	d, body := cloudGet(t, h)
	if !d.Configured || d.Claimed || !d.Enabled || d.Slug != "our-house" || d.Name != "Our house" || !d.CanConnect {
		t.Errorf("waiting: %+v", d)
	}
	if strings.Contains(body, "ABCD2345") || strings.Contains(body, "claim_code") {
		t.Errorf("the claim code is in the answer: %s", body)
	}

	// the cloud refused it: another code and name replace it, and no name keeps the last
	rec = configCall(h, "POST", "/config/cloud/connect", "tok", `{"claim_code":"WXYZ6789","slug":"our-home"}`)
	cfg, _, _ = config.LoadFrom(path)
	if rec.Code != http.StatusAccepted || cfg.Cloud.ClaimCode != "WXYZ6789" || cfg.Cloud.Slug != "our-home" || cfg.Cloud.Name != "Our house" {
		t.Fatalf("again: %d %+v", rec.Code, cfg.Cloud)
	}
}

func TestCloudConnectRefusesBadValues(t *testing.T) {
	_, h, path, restarts := cloudFixture(t, "")
	before, _ := os.ReadFile(path)
	for _, c := range []struct{ body, fields string }{
		{`{}`, "claim_code slug"},
		{`{"claim_code":"ABC","slug":"home"}`, "claim_code"},
		{`{"claim_code":"ABCD-345","slug":"home"}`, "claim_code"},
		{`{"claim_code":"ABCDÉÉ","slug":"home"}`, "claim_code"}, // 8 bytes, 6 characters
		{`{"claim_code":"ABCD2345","slug":"h"}`, "slug"},
		{`{"claim_code":"ABCD2345","slug":"-home"}`, "slug"},
		{`{"claim_code":"ABCD2345","slug":"home-"}`, "slug"},
		{`{"claim_code":"ABCD2345","slug":"Our Home"}`, "slug"},
		{`{"claim_code":"ABCD2345","slug":"` + strings.Repeat("a", 31) + `"}`, "slug"},
		{`{"claim_code":"ABCD2345","slug":"home","name":"two\nlines"}`, "name"},
		{`{"claim_code":"ABCD2345","slug":"home","name":"` + strings.Repeat("ب", 61) + `"}`, "name"},
	} {
		rec := configCall(h, "POST", "/config/cloud/connect", "tok", c.body)
		var out struct {
			Errors []config.FieldError `json:"errors"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		var got []string
		for _, e := range out.Errors {
			got = append(got, e.Field)
		}
		if rec.Code != http.StatusUnprocessableEntity || strings.Join(got, " ") != c.fields {
			t.Errorf("%s: %d %s", c.body, rec.Code, rec.Body)
		}
	}
	if rec := configCall(h, "POST", "/config/cloud/connect", "tok", `not json`); rec.Code != http.StatusBadRequest {
		t.Errorf("not json: %d", rec.Code)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) || *restarts != 0 {
		t.Errorf("a refused connect changed the file or restarted (%d)", *restarts)
	}
	// the longest and shortest subdomains the cloud takes
	for _, slug := range []string{"ab", strings.Repeat("a", 30)} {
		if rec := configCall(h, "POST", "/config/cloud/connect", "tok", `{"claim_code":"ABCD2345","slug":"`+slug+`"}`); rec.Code != http.StatusAccepted {
			t.Errorf("slug %q: %d %s", slug, rec.Code, rec.Body)
		}
	}
}

// What cannot be connected answers 409 with why, says so in GET, and changes nothing.
func TestCloudConnectRefusals(t *testing.T) {
	const good = `{"claim_code":"ABCD2345","slug":"home"}`
	refused := func(t *testing.T, h http.Handler, path, code string) {
		t.Helper()
		rec := configCall(h, "POST", "/config/cloud/connect", "tok", good)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"error":"`+code+`"`) {
			t.Errorf("connect: %d %s, want %s", rec.Code, rec.Body, code)
		}
		if cfg, _, _ := config.LoadFrom(path); cfg.Cloud.ClaimCode != "" {
			t.Errorf("the code was saved: %+v", cfg.Cloud)
		}
	}
	t.Run("already claimed", func(t *testing.T) {
		_, h, path, _ := cloudFixture(t, "[cloud]\nenabled = true\nslug = \"home\"\n")
		claimHome(t)
		if d, _ := cloudGet(t, h); !d.Claimed || !d.Configured || d.Slug != "home" {
			t.Errorf("claimed: %+v", d)
		}
		refused(t, h, path, "already_claimed")
	})
	t.Run("a joined machine", func(t *testing.T) {
		_, h, path, _ := cloudFixture(t, "")
		node := filepath.Join(t.TempDir(), "node.json")
		if err := os.WriteFile(node, []byte(`{"node_id":"n1","private_key":"k","database_url":"postgres://n@home/maktaba"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("MAKTABA_NODE_CONFIG", node)
		if d, _ := cloudGet(t, h); d.CanConnect {
			t.Errorf("a joined machine: %+v", d)
		}
		refused(t, h, path, "joined_node")
	})
	t.Run("offline", func(t *testing.T) {
		_, h, path, _ := cloudFixture(t, "")
		t.Setenv(ports.EnvOffline, "1")
		if d, _ := cloudGet(t, h); d.CanConnect {
			t.Errorf("offline: %+v", d)
		}
		refused(t, h, path, "offline")
	})
	t.Run("one role", func(t *testing.T) {
		c, h, path, _ := cloudFixture(t, "")
		c.singleRole = true
		refused(t, h, path, "not_here")
	})
	t.Run("no restart", func(t *testing.T) {
		c, h, path, _ := cloudFixture(t, "")
		c.reload = nil
		if d, _ := cloudGet(t, h); d.CanConnect || d.CanRestart {
			t.Errorf("no restart: %+v", d)
		}
		refused(t, h, path, "cannot_restart")
	})
}

// Under the launcher the restart is the launcher's; one it cannot take is said.
func TestCloudConnectRestartsThroughTheLauncher(t *testing.T) {
	c, h, _, reloads := cloudFixture(t, "")
	asked := 0
	c.restart = func() error { asked++; return nil }
	const good = `{"claim_code":"ABCD2345","slug":"home"}`
	if rec := configCall(h, "POST", "/config/cloud/connect", "tok", good); rec.Code != http.StatusAccepted || asked != 1 || *reloads != 0 {
		t.Fatalf("launcher: %d, asked %d, reloads %d", rec.Code, asked, *reloads)
	}
	c.restart = func() error { return errors.New("disk full") }
	if rec := configCall(h, "POST", "/config/cloud/connect", "tok", good); rec.Code != http.StatusInternalServerError {
		t.Fatalf("a restart that failed: %d %s", rec.Code, rec.Body)
	}
}

func TestCloudRoutesMethodsAndToken(t *testing.T) {
	_, h, _, _ := cloudFixture(t, "")
	for _, r := range []struct {
		method, path, token string
		want                int
	}{
		{"GET", "/config/cloud", "", http.StatusForbidden},
		{"POST", "/config/cloud/connect", "wrong", http.StatusForbidden},
		{"PUT", "/config/cloud", "tok", http.StatusMethodNotAllowed},
		{"GET", "/config/cloud/connect", "tok", http.StatusMethodNotAllowed},
		{"GET", "/config/cloud/other", "tok", http.StatusNotFound},
	} {
		if rec := configCall(h, r.method, r.path, r.token, `{}`); rec.Code != r.want {
			t.Errorf("%s %s: %d, want %d", r.method, r.path, rec.Code, r.want)
		}
	}
}
