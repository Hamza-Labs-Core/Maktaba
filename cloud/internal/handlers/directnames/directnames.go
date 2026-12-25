// Package directnames gives every home its direct name and certificate, with or without an
// account (Epic 50 story 50.37):
//
//	POST /v1/direct/names                    {csr}: the name of the CSR's key, assigned on the
//	                                         first ask -> {home_id, domain, name}
//	POST /v1/direct/certificates             {csr} for exactly *.<home id>.<domain>: queued for
//	                                         the worker -> 202 {state: pending}
//	GET  /v1/direct/certificates/{home_id}   {state, chain, not_after, error}: the chain is
//	                                         public (it is in the CT logs anyway)
//
// A home is known by its key: its home ID is the key's (direct.KeyHomeID), and every request that
// changes anything carries a CSR the key signed, the proof that the sender holds it. There is no
// account, token or secret. The limits keep what anyone can spend small: per network (a /24 or a
// /56, in this process's memory only, never written down) 120 requests an hour and 5 new homes a
// day; across the cloud direct.anonymous_daily_new new homes a day; per home one CSR when one is
// due, at most each 6 hours. The worker issues the CSRs as it issues a linked home's.
package directnames

import (
	"context"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"encoding/pem"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Hamza-Labs-Core/Maktaba/cloud/internal/direct"
	"github.com/Hamza-Labs-Core/Maktaba/cloud/internal/ratelimit"
	"github.com/Hamza-Labs-Core/Maktaba/cloud/internal/stores"
)

const (
	// RequestsPerHour is each network's requests to /v1/direct/* in an hour (a home polls once a
	// minute only while its certificate is pending).
	RequestsPerHour = 120
	// NewPerDay is each network's new homes in a day: a home asks its name once in its life.
	NewPerDay = 5
	// CSREvery is the least time between two CSRs of one home.
	CSREvery = 6 * time.Hour
)

// Store is the homes' rows (stores.Direct).
type Store interface {
	KeyHome(ctx context.Context, homeID string) (stores.KeyHome, error)
	NameKeyHome(ctx context.Context, homeID string, spki []byte, pick func([]direct.DomainUse) (string, string, bool), now time.Time) (stores.KeyHome, bool, bool, error)
	NewKeyHomesSince(ctx context.Context, t time.Time) (int, error)
	PutKeyHomeCSR(ctx context.Context, homeID string, csr []byte) error
	SeenKeyHome(ctx context.Context, homeID string) error
}

// Deps wires the routes.
type Deps struct {
	Store Store
	// On says the routes answer: direct names on, homes with no account allowed, a domain set.
	On       func() bool
	Domains  func() []string
	Budget   int // new certificates a domain a week from Let's Encrypt (direct.weekly_budget)
	DailyNew int // new homes a day across the cloud (direct.anonymous_daily_new)
	// Overflow is told when a new home was given an overflow CA (an alert).
	Overflow func(domain, ca string)
	Logger   *slog.Logger
	Now      func() time.Time
	// Requests and NewHomes are the per-network limits (NewDeps makes them); Key the network.
	Requests, NewHomes *ratelimit.Limiter
	Key                func(*http.Request) string
}

// NewDeps returns Deps with the limits of this package.
func NewDeps(st Store, on func() bool, domains func() []string, budget, dailyNew int, logger *slog.Logger) *Deps {
	return &Deps{Store: st, On: on, Domains: domains, Budget: budget, DailyNew: dailyNew, Logger: logger,
		Requests: ratelimit.NewLimiter(RequestsPerHour, RequestsPerHour/3600.0),
		NewHomes: ratelimit.NewLimiter(NewPerDay, NewPerDay/86400.0),
		Key:      ratelimit.NetKey}
}

// Mount wires the routes on r (no account: the CSR is the credential).
func Mount(r chi.Router, d *Deps) {
	r.Post("/v1/direct/names", d.names)
	r.Post("/v1/direct/certificates", d.certificate)
	r.Get("/v1/direct/certificates/{home_id}", d.read)
}

func (d *Deps) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

func (d *Deps) log() *slog.Logger {
	if d.Logger != nil {
		return d.Logger
	}
	return slog.Default()
}

// open answers direct_off or direct_busy when the request can't go on.
func (d *Deps) open(w http.ResponseWriter, r *http.Request) bool {
	if d.On == nil || !d.On() {
		writeErr(w, http.StatusNotFound, "direct_off", "this cloud gives no direct names")
		return false
	}
	if d.Requests != nil && !d.Requests.Allow(d.Key(r)) {
		busy(w, d.Requests.RetryAfter())
		return false
	}
	return true
}

type csrReq struct {
	CSR []byte `json:"csr"` // DER, base64 in JSON
}

// signed reads the request's CSR and checks its signature (400 direct_bad_csr otherwise).
func (d *Deps) signed(w http.ResponseWriter, r *http.Request) (direct.SignedCSR, bool) {
	var req csrReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2*direct.MaxCSR+1024)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "direct_bad_csr", "the body is {\"csr\": \"<base64 DER>\"}")
		return direct.SignedCSR{}, false
	}
	s, err := direct.ParseSignedCSR(req.CSR)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "direct_bad_csr", err.Error())
		return direct.SignedCSR{}, false
	}
	return s, true
}

type nameResp struct {
	HomeID string `json:"home_id"`
	Domain string `json:"domain"`
	Name   string `json:"name"`
}

func (d *Deps) pick(use []direct.DomainUse) (string, string, bool) {
	budget := d.Budget
	if budget <= 0 {
		budget = direct.WeeklyBudget
	}
	return direct.Pick(d.Domains(), use, budget)
}

func (d *Deps) names(w http.ResponseWriter, r *http.Request) {
	if !d.open(w, r) {
		return
	}
	s, ok := d.signed(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	h, err := d.Store.KeyHome(ctx, s.HomeID)
	switch {
	case err == nil:
		_ = d.Store.SeenKeyHome(ctx, s.HomeID)
	case !errors.Is(err, sql.ErrNoRows):
		d.fail(w, "reading a home", err)
		return
	default:
		// a new home: the network's and the cloud's limits first
		if d.NewHomes != nil && !d.NewHomes.Allow(d.Key(r)) {
			busy(w, d.NewHomes.RetryAfter())
			return
		}
		now := d.now().UTC()
		day := now.Truncate(24 * time.Hour)
		if d.DailyNew > 0 {
			n, err := d.Store.NewKeyHomesSince(ctx, day)
			if err != nil {
				d.fail(w, "counting today's homes", err)
				return
			}
			if n >= d.DailyNew {
				d.log().Warn("direct: the day's new homes are all named", "cap", d.DailyNew, "event", "direct_daily_cap")
				busy(w, int(day.Add(24*time.Hour).Sub(now).Seconds())+1)
				return
			}
		}
		var created, overflow bool
		h, created, overflow, err = d.Store.NameKeyHome(ctx, s.HomeID, s.SPKI, d.pick, now)
		if err != nil {
			d.fail(w, "naming a home", err)
			return
		}
		if created {
			d.log().Info("direct: a home named by its key", "home_id", h.HomeID, "domain", h.Domain, "ca", h.CA, "event", "direct_home_named")
		}
		if overflow && d.Overflow != nil {
			d.Overflow(h.Domain, h.CA)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, nameResp{HomeID: h.HomeID, Domain: h.Domain, Name: direct.Wildcard(h.HomeID, h.Domain)})
}

// leaf is the chain's first certificate (nil: none, or unreadable).
func leaf(chainPEM string) *x509.Certificate {
	b, _ := pem.Decode([]byte(chainPEM))
	if b == nil {
		return nil
	}
	c, err := x509.ParseCertificate(b.Bytes)
	if err != nil {
		return nil
	}
	return c
}

// due says whether h may have a new certificate now: none yet, one for another name, or two
// thirds of its life gone.
func due(h stores.KeyHome, now time.Time) bool {
	c := leaf(h.CertPEM)
	if c == nil || c.VerifyHostname("x."+h.HomeID+"."+h.Domain) != nil {
		return true
	}
	life := c.NotAfter.Sub(c.NotBefore)
	return !now.Before(c.NotBefore.Add(life * 2 / 3))
}

func (d *Deps) certificate(w http.ResponseWriter, r *http.Request) {
	if !d.open(w, r) {
		return
	}
	s, ok := d.signed(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	h, err := d.Store.KeyHome(ctx, s.HomeID)
	if errors.Is(err, sql.ErrNoRows) {
		writeErr(w, http.StatusBadRequest, "direct_bad_csr", "no home has this key: ask its name first (POST /v1/direct/names)")
		return
	}
	if err != nil {
		d.fail(w, "reading a home", err)
		return
	}
	if err := s.For(h.Domain); err != nil {
		writeErr(w, http.StatusBadRequest, "direct_bad_csr", err.Error())
		return
	}
	now := d.now()
	switch {
	case h.CSR != nil:
		writeErr(w, http.StatusConflict, "direct_not_due", "a CSR of this home is already waiting")
		return
	case h.CSRAt.Valid && now.Sub(h.CSRAt.Time) < CSREvery:
		writeErr(w, http.StatusConflict, "direct_not_due", "one CSR each 6 hours")
		return
	case !due(h, now):
		writeErr(w, http.StatusConflict, "direct_not_due", "the certificate has more than a third of its life left")
		return
	}
	if err := d.Store.PutKeyHomeCSR(ctx, h.HomeID, s.DER); err != nil {
		d.fail(w, "queueing a CSR", err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusAccepted, map[string]string{"state": "pending"})
}

type certResp struct {
	State    string     `json:"state"` // none, pending, issued, failed
	Chain    string     `json:"chain,omitempty"`
	NotAfter *time.Time `json:"not_after,omitempty"`
	Error    string     `json:"error,omitempty"`
}

func (d *Deps) read(w http.ResponseWriter, r *http.Request) {
	if !d.open(w, r) {
		return
	}
	id := chi.URLParam(r, "home_id")
	if !direct.IsHomeID(id) {
		writeErr(w, http.StatusNotFound, "direct_unknown", "no such home")
		return
	}
	ctx := r.Context()
	h, err := d.Store.KeyHome(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		writeErr(w, http.StatusNotFound, "direct_unknown", "no such home")
		return
	}
	if err != nil {
		d.fail(w, "reading a home", err)
		return
	}
	_ = d.Store.SeenKeyHome(ctx, id)
	resp := certResp{State: "none", Chain: h.CertPEM, Error: h.Error}
	switch {
	case h.CSR != nil:
		resp.State = "pending"
	case h.CertPEM != "":
		resp.State = "issued"
	case h.Error != "":
		resp.State = "failed"
	}
	if h.NotAfter.Valid {
		t := h.NotAfter.Time.UTC()
		resp.NotAfter = &t
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, resp)
}

func (d *Deps) fail(w http.ResponseWriter, what string, err error) {
	d.log().Error("direct: "+what, "err", err, "event", "direct_names_failed")
	writeErr(w, http.StatusInternalServerError, "direct_failed", "")
}

func busy(w http.ResponseWriter, retryAfter int) {
	if retryAfter < 1 {
		retryAfter = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
	writeErr(w, http.StatusTooManyRequests, "direct_busy", "try again later")
}

func writeJSON(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}

func writeErr(w http.ResponseWriter, code int, kind, msg string) {
	writeJSON(w, code, map[string]string{"error": kind, "message": msg})
}
