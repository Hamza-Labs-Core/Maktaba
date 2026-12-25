package router

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	clusters "github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/components"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/queues"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/systemstatus"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/tv"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/tvcluster"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/secrets"
)

// StatusDeps wires the System health page's status (GET /api/admin/system/status).
type StatusDeps struct {
	DB        *sql.DB
	Version   string
	StartTime time.Time
	// PipelineAddr is the pipeline's gRPC address as main.go resolved it
	// (MAKTABA_PIPELINE_ADDR, else MAKTABA_PIPELINE_GRPC_ADDR).
	PipelineAddr  string
	SupervisorURL string
	Secrets       secrets.Store
	// DataDir is Maktaba's data folder (MAKTABA_DATA_DIR): its disk and the startup disk are
	// checked for space; "": the startup disk alone.
	DataDir string
}

// MountStatus wires GET /api/admin/system/status (admin only). The streaming
// addresses come from the same variables the Live TV pages use.
func MountStatus(r chi.Router, d StatusDeps) *systemstatus.Handler {
	cluster := tvcluster.New(d.DB)
	h := &systemstatus.Handler{
		DB:            d.DB,
		Version:       d.Version,
		StartTime:     d.StartTime,
		StreamingURL:  cluster.StreamingURL,
		StreamingAddr: strings.TrimSpace(os.Getenv("MAKTABA_STREAMING_ADDR")),
		PipelineAddr:  d.PipelineAddr,
		SupervisorURL: d.SupervisorURL,
		Queues:        &queues.Handler{DB: d.DB},
		HostLoad:      HostLoad.State,
		Disks:         func() []systemstatus.Disk { return systemstatus.Disks(d.DataDir) },
		TVCluster:     cluster,
		TV:            &tv.Handler{DB: d.DB, Secrets: d.Secrets},
	}
	if d.DB != nil {
		h.Components = components.New(d.DB)
	}
	// each joined machine's way to the home, as the Machines page shows it (none before the
	// cluster is mounted, or on a home without one)
	h.MachinePaths = func(ctx context.Context) ([]clusters.MachinePath, error) {
		c := dashboardMachines.Load()
		if c == nil || c.Store == nil {
			return nil, nil
		}
		return c.MachinePaths(ctx)
	}
	h.Mount(r)
	return h
}
