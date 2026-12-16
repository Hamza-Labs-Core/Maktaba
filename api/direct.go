package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/url"
	"os"
	"strconv"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/cloudlink"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/directaccess"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/rules"
	"github.com/Hamza-Labs-Core/Maktaba/shared/go/ports"
)

// directService builds direct remote access (Epic 50 story 50.15) on the home that runs the
// relay agent: the supervisor passes the agent's admin address, the listener, the key's
// directory and the web port (MAKTABA_DIRECT_*). nil elsewhere (a machine, a home without the
// cloud link): cloud.direct's loops are then not declared.
func directService(db *sql.DB, agentAddr string, pub *directaccess.Public, logger *slog.Logger) *directaccess.Service {
	dir, listen := os.Getenv("MAKTABA_DIRECT_DIR"), os.Getenv("MAKTABA_DIRECT_LISTEN")
	up, err := url.Parse(os.Getenv("MAKTABA_DIRECT_UPSTREAM"))
	if agentAddr == "" || dir == "" || listen == "" || err != nil || up.Host == "" {
		return nil
	}
	files := &directaccess.Files{Dir: dir}
	if pub != nil {
		files = pub.Files // one key, one set of files
	}
	ids := &cloudlink.IdentitySource{Path: os.Getenv("MAKTABA_CLOUD_IDENTITY")}
	return &directaccess.Service{
		Public:   pub,
		Files:    files,
		Agent:    &directaccess.Agent{Addr: agentAddr},
		Listen:   listen,
		Upstream: up,
		ServerID: func() string {
			id, _, _ := ids.Load()
			return id.ServerID
		},
		Settings: func(ctx context.Context) (directaccess.Settings, error) { return directSettings(ctx, db) },
		Log:      logger.With("component", "cloud.direct"),
	}
}

// directSettings reads rules.direct. Offline (#640) direct access stays off: no mapping, no
// listener, nothing to the cloud.
func directSettings(ctx context.Context, db *sql.DB) (directaccess.Settings, error) {
	if ports.Offline() {
		return directaccess.Settings{}, nil
	}
	m, err := rules.Effective(ctx, db, "direct")
	if err != nil {
		return directaccess.Settings{}, err
	}
	var s directaccess.Settings
	s.Enabled, _ = m["enabled"].(bool)
	s.MapPort, _ = m["map_port"].(bool)
	if n, ok := m["manual_port"].(json.Number); ok {
		if v, err := n.Int64(); err == nil && v > 0 && v <= 65535 {
			s.ManualPort = int(v)
		}
	}
	return s, nil
}

// publicName builds the home's public name (Epic 50 story 50.37): every home, with or without
// the cloud link, while the supervisor passes the key's directory and the web port
// (MAKTABA_DIRECT_DIR, MAKTABA_DIRECT_UPSTREAM). nil elsewhere (a machine joined to a home).
func publicName(db *sql.DB, logger *slog.Logger) *directaccess.Public {
	dir := os.Getenv("MAKTABA_DIRECT_DIR")
	up, err := url.Parse(os.Getenv("MAKTABA_DIRECT_UPSTREAM"))
	if dir == "" || err != nil || up.Port() == "" {
		return nil
	}
	port, err := strconv.Atoi(up.Port())
	if err != nil {
		return nil
	}
	return &directaccess.Public{
		Files:   &directaccess.Files{Dir: dir},
		Cloud:   os.Getenv("MAKTABA_CLOUD_API_URL"),
		Enabled: func(ctx context.Context) bool { return publicNameOn(ctx, db) },
		WebPort: port,
		Log:     logger.With("component", "core.api", "loop", "public_name"),
	}
}

// publicNameOn reads rules.public_name: on by default, off offline (#640), when nothing goes
// to the cloud.
func publicNameOn(ctx context.Context, db *sql.DB) bool {
	if ports.Offline() {
		return false
	}
	m, err := rules.Effective(ctx, db, "public_name")
	if err != nil {
		return false
	}
	on, _ := m["enabled"].(bool)
	return on
}
