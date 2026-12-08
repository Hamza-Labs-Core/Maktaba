package plugins

// The host op route (Epic 62 story 62.09): a first-party plugin's runner asks the API to
// run one of this release's host operations, for the job it is running.
//
//	trusted/hostop  {op, input} -> the op's result
//
// Fix everywhere's stage (review_fix) moves a run page by page this way: the edits are Go
// code (transcript.ApplyEdit, its follow-up subtitles and index jobs), never a statement a
// plugin could compose. The op must be one the manifest's [trusted] host_ops lists and one
// the registry marks Runner (else 403 plugin_capability); an op that needs Postgres answers
// 409 plugin_action_needs_postgres on a SQLite home. The op learns the job (its id, stage
// and subject) from the token, never from the input, and checks the rows it touches are the
// job's subject's. Only the home serves it: a joined machine's plugin API has no home
// database to run it on (a stage placed "home" never runs there).

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/hostops"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components/store"
)

// CodeNeedsPostgres is a host op that needs Postgres, on a SQLite home (the actions door's
// code too).
const CodeNeedsPostgres = "plugin_action_needs_postgres"

type hostopRequest struct {
	Op    string          `json:"op"`
	Input json.RawMessage `json:"input"`
}

// hostops answers the registry the route runs (nil HostOps: the release's).
func (s *Server) hostops() hostops.Registry {
	if s.HostOps != nil {
		return s.HostOps
	}
	return hostops.Default()
}

func (s *Server) sqlite() bool {
	if s.SQLite != nil {
		return s.SQLite()
	}
	return store.IsSQLite(s.DB)
}

func (s *Server) hostopRoute() {
	s.routes["trusted/hostop"] = func(c *call) (any, *Refusal) {
		var req hostopRequest
		if ref := c.decode(&req); ref != nil {
			return nil, ref
		}
		if s.Tokens != nil && s.Tokens.Remote != nil {
			return nil, &Refusal{Status: http.StatusForbidden, Code: CodeCapability,
				Detail: "host operations run on the home only"}
		}
		op, ok := s.hostops()[req.Op]
		if c.inv.FirstParty == nil || !slices.Contains(c.inv.FirstParty.Trusted.HostOps, req.Op) || !ok || !op.Runner {
			return nil, &Refusal{Status: http.StatusForbidden, Code: CodeCapability,
				Detail: "the plugin's runner may not call the host op " + clipText(req.Op, 60)}
		}
		if op.Postgres && s.sqlite() {
			return nil, &Refusal{Status: http.StatusConflict, Code: CodeNeedsPostgres,
				Detail: req.Op + " needs a Postgres home"}
		}
		var in any
		if op.Input != nil {
			in = op.Input()
			body := []byte(req.Input)
			if len(bytes.TrimSpace(body)) == 0 {
				body = []byte("{}")
			}
			dec := json.NewDecoder(bytes.NewReader(body))
			dec.DisallowUnknownFields()
			if err := dec.Decode(in); err != nil {
				return nil, &Refusal{Status: http.StatusBadRequest, Code: CodeInvalid, Detail: err.Error()}
			}
		}
		hc := &hostops.Caller{PluginID: c.inv.PluginID, Action: "hostop:" + req.Op, DB: s.DB,
			Job: &hostops.Job{ID: c.inv.JobID, Stage: c.inv.Stage, SubjectKind: c.inv.SubjectKind, SubjectID: c.inv.SubjectID}}
		var tx *sql.Tx
		if op.Writes {
			var err error
			if tx, err = s.DB.BeginTx(c.ctx, nil); err != nil {
				return nil, &Refusal{Status: http.StatusServiceUnavailable, Code: "plugin_database", Detail: "begin"}
			}
			defer func() { _ = tx.Rollback() }()
			hc.Tx = tx
		}
		res, _, err := op.Run(c.ctx, hc, in)
		if err != nil {
			var ref *hostops.Refusal
			var herr *httperror.Error
			switch {
			case errors.As(err, &ref):
				return nil, &Refusal{Status: ref.Status, Code: ref.Code, Detail: ref.Detail}
			case errors.As(err, &herr):
				return nil, &Refusal{Status: herr.Status, Code: CodeInvalid, Detail: herr.Detail}
			}
			s.logger().Error("plugin_hostop_failed", "plugin", c.inv.PluginID, "op", req.Op, "err", err)
			return nil, &Refusal{Status: http.StatusInternalServerError, Code: "plugin_hostop_failed", Detail: req.Op + " failed"}
		}
		if tx != nil {
			if err := tx.Commit(); err != nil {
				return nil, &Refusal{Status: http.StatusServiceUnavailable, Code: "plugin_database", Detail: "commit"}
			}
		}
		return res, nil
	}
}
