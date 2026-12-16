package supervisor

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/config"
)

// relayHome isolates the keys directory and makes this machine a home.
func relayHome(t *testing.T) config.Config {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("MAKTABA_CONFIG", filepath.Join(dir, "server.toml"))
	t.Setenv("MAKTABA_ROLE", "")
	prev := nodeConfig
	t.Cleanup(func() { nodeConfig = prev })
	nodeConfig = func() config.NodeConfig { return config.NodeConfig{} }
	var cfg config.Config
	cfg.Server.Listen = "0.0.0.0:8082"
	return cfg
}

// The relay agent runs on the home only, while [cloud] is enabled and the home has its
// credentials, or a claim code and slug to get them.
func TestTheRelayRunsOnTheHomeWithItsCredentials(t *testing.T) {
	cfg := relayHome(t)
	if RelayWanted(cfg) {
		t.Fatal("[cloud] off, yet the relay runs")
	}
	cfg.Cloud.Enabled = true
	if RelayWanted(cfg) {
		t.Fatal("no credentials and no claim, yet the relay runs")
	}
	cfg.Cloud.ClaimCode, cfg.Cloud.Slug = "ABCD1234", "my-library"
	if !RelayWanted(cfg) {
		t.Fatal("a claim to make, yet the relay does not run")
	}
	cfg.Cloud.ClaimCode, cfg.Cloud.Slug = "", ""
	if err := os.WriteFile(RelayCredPath(), []byte("sealed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !RelayWanted(cfg) {
		t.Fatal("credentials kept, yet the relay does not run")
	}
	// a machine joined to a home runs none: the home's tunnel is the home's
	nodeConfig = func() config.NodeConfig { return config.NodeConfig{DatabaseURL: "postgres://n@home/maktaba"} }
	if RelayWanted(cfg) {
		t.Fatal("a joined machine runs the relay")
	}
	// the API checks the agent's state once a switch made this machine the home
	nodeConfig = func() config.NodeConfig { return config.NodeConfig{} }
	if m := envMap(childEnvOK(RoleAPI, cfg)); m["MAKTABA_CLOUDLINK_STATUS_URL"] != "http://127.0.0.1:8765/admin/cloud-link" {
		t.Fatalf("the API's relay status address: %q", m["MAKTABA_CLOUDLINK_STATUS_URL"])
	}
	// Epic 50 story 50.15: direct access beside the agent, on :8444 unless [direct] listen says
	m := envMap(childEnvOK(RoleAPI, cfg))
	if m["MAKTABA_DIRECT_LISTEN"] != ":8444" || m["MAKTABA_DIRECT_DIR"] != filepath.Join(config.KeysDir(), "direct") ||
		m["MAKTABA_DIRECT_UPSTREAM"] == "" {
		t.Fatalf("direct access env: %q %q %q", m["MAKTABA_DIRECT_LISTEN"], m["MAKTABA_DIRECT_DIR"], m["MAKTABA_DIRECT_UPSTREAM"])
	}
	cfg.Direct.Listen = ":9444"
	if m := envMap(childEnvOK(RoleAPI, cfg)); m["MAKTABA_DIRECT_LISTEN"] != ":9444" {
		t.Fatalf("[direct] listen: %q", m["MAKTABA_DIRECT_LISTEN"])
	}
	// Epic 50 story 50.37: the public name's directory and the web port with no relay too,
	// and no listener; a joined machine has none
	cfg.Cloud.Enabled = false
	m = envMap(childEnvOK(RoleAPI, cfg))
	if m["MAKTABA_DIRECT_DIR"] != filepath.Join(config.KeysDir(), "direct") || m["MAKTABA_DIRECT_UPSTREAM"] == "" ||
		m["MAKTABA_DIRECT_LISTEN"] != "" {
		t.Fatalf("public name env without the relay: %q %q %q", m["MAKTABA_DIRECT_DIR"], m["MAKTABA_DIRECT_UPSTREAM"], m["MAKTABA_DIRECT_LISTEN"])
	}
	nodeConfig = func() config.NodeConfig { return config.NodeConfig{DatabaseURL: "postgres://n@home/maktaba"} }
	if m := envMap(childEnvOK(RoleAPI, cfg)); m["MAKTABA_DIRECT_DIR"] != "" {
		t.Fatalf("a joined machine's public name: %q", m["MAKTABA_DIRECT_DIR"])
	}
	nodeConfig = func() config.NodeConfig { return config.NodeConfig{} }
}

// Story 51.04: a home with its credentials and [cloud] off builds the agent dormant, so
// enabling cloud.link starts it live; one with nothing to link with builds none, and one
// that runs the agent anyway gets no second copy.
func TestTheRelayIsBuiltDormantWhenItCouldLink(t *testing.T) {
	cfg := relayHome(t)
	t.Setenv("MAKTABA_CLOUDLINK_BIN", os.Args[0])
	opts := Options{Config: cfg}
	if _, ok := BuildHeldRelay(opts); ok {
		t.Fatal("no credentials and no claim, yet a dormant relay is built")
	}
	if err := os.WriteFile(RelayCredPath(), []byte("sealed"), 0o600); err != nil {
		t.Fatal(err)
	}
	p, ok := BuildHeldRelay(opts)
	if !ok || !p.Dormant || p.Role != RoleRelay {
		t.Fatalf("credentials kept and [cloud] off: dormant relay %v, %+v", ok, p)
	}
	opts.Config.Cloud.Enabled = true
	if _, ok := BuildHeldRelay(opts); ok {
		t.Fatal("[cloud] on runs the relay already, yet a dormant one is built too")
	}
}

// The relay reaches the whole home (web UI, /api, /stream/) through the web port on
// loopback; the API port only on a machine with no web UI.
func TestTheRelayReachesTheWebPort(t *testing.T) {
	cfg := relayHome(t)
	cfg.Server.WebListen = "0.0.0.0:8099"
	if got := envMap(relayEnv(cfg, "k"))["MAKTABA_LOCAL_API"]; got != "http://127.0.0.1:8099" {
		t.Fatalf("MAKTABA_LOCAL_API = %q, want the web port", got)
	}
	cfg.Server.WebListen = ""
	if got := envMap(relayEnv(cfg, "k"))["MAKTABA_LOCAL_API"]; got != "http://127.0.0.1:8082" {
		t.Fatalf("MAKTABA_LOCAL_API with no web UI = %q, want the API port", got)
	}
}

// The agent's key is made once (0600) and kept; it reaches this machine's API on
// loopback; the claim goes to its first run only.
func TestTheRelaysEnvironment(t *testing.T) {
	cfg := relayHome(t)
	cfg.Cloud = config.CloudSection{Enabled: true, ClaimCode: "ABCD1234", Slug: "my-library", RelayWS: "wss://relay.example/ws"}
	k1, err := relayKey()
	if err != nil {
		t.Fatal(err)
	}
	k2, err := relayKey()
	if err != nil || k1 != k2 || len(k1) != 64 {
		t.Fatalf("the key: %q then %q (%v)", k1, k2, err)
	}
	if info, err := os.Stat(RelayKeyPath()); err != nil {
		t.Fatal(err)
	} else if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("the key's mode: %v", info.Mode().Perm())
	}
	m := envMap(relayEnv(cfg, k1))
	if m["MAKTABA_LOCAL_API"] != "http://127.0.0.1:8082" || m["MAKTABA_CRED_KEY_HEX"] != k1 ||
		m["MAKTABA_CRED_FILE"] != RelayCredPath() || m["MAKTABA_RELAY_WS"] != "wss://relay.example/ws" ||
		m["MAKTABA_CLAIM_CODE"] != "ABCD1234" || m["MAKTABA_SERVER_SLUG"] != "my-library" {
		t.Fatalf("the first run's environment: %v", m)
	}
	if err := os.WriteFile(RelayCredPath(), []byte("sealed"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, kv := range relayEnv(cfg, k1) {
		if strings.HasPrefix(kv, "MAKTABA_CLAIM_CODE=") {
			t.Fatal("the claim code goes to a run that has its credentials")
		}
	}
	// a key that is not one is an error, never replaced
	if err := os.WriteFile(RelayKeyPath(), []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := relayKey(); err == nil {
		t.Fatal("a broken key was taken")
	}
}
