// Package directjobs is the worker's part of direct remote access (Epic 50 story 50.15): it
// issues the certificates homes asked for (their CSRs, by DNS-01 against the responder) and
// checks from outside that each home is reachable, every 15 minutes or when its admin asks.
// The relays hand the results to the homes over their tunnels. Homes named by their key (story
// 50.37, with or without an account) are issued the same way, read their chains from the api,
// and are forgotten 120 days after their last request when no account holds them.
package directjobs

import (
	"context"
	"log/slog"
	"net/netip"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/cloud/internal/direct"
	"github.com/Hamza-Labs-Core/Maktaba/cloud/internal/stores"
)

// Issuer orders a certificate (direct.Issuer in production).
type Issuer interface {
	Issue(ctx context.Context, csr []byte, homeID, domain, ca string) ([]byte, time.Time, error)
}

// Checker checks a home from outside (direct.Checker in production).
type Checker interface {
	Check(ctx context.Context, ip netip.Addr, port int, name, serverID string) string
}

// Jobs runs both.
type Jobs struct {
	Store      *stores.Direct
	Issuer     Issuer
	Checker    Checker
	CheckEvery time.Duration
	Logger     *slog.Logger
	// Overflow is told when a first certificate came from an overflow CA (an alert).
	Overflow func(domain, ca string)
	// Now is the clock (tests); nil: time.Now.
	Now       func() time.Time
	lastPurge time.Time
}

// KeepKeyHomes is how long a home named by its key, with no account, is kept after its last
// request (story 50.37): its certificate has run out by then.
const KeepKeyHomes = 120 * 24 * time.Hour

func (j *Jobs) now() time.Time {
	if j.Now != nil {
		return j.Now()
	}
	return time.Now()
}

// order is one CSR to issue, from either table.
type order struct {
	who, homeID, domain, ca string
	csr                     []byte
	renewal                 bool
	issued                  func(ca, chain string, notAfter time.Time) error
	failed                  func(why string) error
}

// issue orders o: a first certificate tries its CA, then the next overflow CA if that one
// refuses; a renewal stays with the CA it came from.
func (j *Jobs) issue(ctx context.Context, o order) bool {
	ca := o.ca
	for {
		chain, notAfter, err := j.Issuer.Issue(ctx, o.csr, o.homeID, o.domain, ca)
		if err == nil {
			if err := o.issued(ca, string(chain), notAfter); err != nil {
				j.Logger.Warn("direct: keeping a certificate", "home", o.who, "err", err)
				return false
			}
			if ca != direct.CALetsEncrypt && !o.renewal && j.Overflow != nil {
				j.Overflow(o.domain, ca)
			}
			j.Logger.Info("direct: certificate issued", "home", o.who, "domain", o.domain, "ca", ca,
				"not_after", notAfter, "event", "direct_cert_issued")
			return true
		}
		next := direct.NextCA(ca)
		if o.renewal || next == "" {
			_ = o.failed(err.Error())
			j.Logger.Warn("direct: issuing failed", "home", o.who, "ca", ca, "err", err, "event", "direct_cert_failed")
			return false
		}
		j.Logger.Warn("direct: a CA refused; the next", "home", o.who, "ca", ca, "next", next, "err", err)
		ca = next
	}
}

// IssueOnce orders the pending CSRs: the tunnel's homes' (direct_certs) and the homes named by
// their key (direct_homes).
func (j *Jobs) IssueOnce(ctx context.Context) int {
	done := 0
	pending, err := j.Store.PendingCSRs(ctx, 20)
	if err != nil {
		j.Logger.Warn("direct: pending CSRs", "err", err)
	}
	for _, c := range pending {
		c := c
		if j.issue(ctx, order{who: c.ServerID, homeID: c.HomeID, domain: c.Domain, ca: c.CA, csr: c.CSR, renewal: c.IssuedAt.Valid,
			issued: func(ca, chain string, notAfter time.Time) error {
				return j.Store.SetIssued(ctx, c.ServerID, ca, chain, notAfter)
			},
			failed: func(why string) error { return j.Store.SetIssueError(ctx, c.ServerID, why) }}) {
			done++
		}
	}
	homes, err := j.Store.PendingKeyHomes(ctx, 20)
	if err != nil {
		j.Logger.Warn("direct: pending CSRs of homes named by their key", "err", err)
	}
	for _, h := range homes {
		h := h
		if j.issue(ctx, order{who: "key:" + h.HomeID, homeID: h.HomeID, domain: h.Domain, ca: h.CA, csr: h.CSR, renewal: h.IssuedAt.Valid,
			issued: func(ca, chain string, notAfter time.Time) error {
				return j.Store.SetKeyHomeIssued(ctx, h.HomeID, ca, chain, notAfter)
			},
			failed: func(why string) error { return j.Store.SetKeyHomeIssueError(ctx, h.HomeID, why) }}) {
			done++
		}
	}
	return done
}

// PurgeOnce forgets the homes named by their key, with no account, not heard from in
// KeepKeyHomes.
func (j *Jobs) PurgeOnce(ctx context.Context) int64 {
	n, err := j.Store.PurgeKeyHomes(ctx, j.now().Add(-KeepKeyHomes))
	if err != nil {
		j.Logger.Warn("direct: forgetting lapsed homes", "err", err)
		return 0
	}
	if n > 0 {
		j.Logger.Info("direct: lapsed homes forgotten", "homes", n, "event", "direct_homes_purged")
	}
	return n
}

// CheckOnce checks the homes that are due.
func (j *Jobs) CheckOnce(ctx context.Context) int {
	every := j.CheckEvery
	if every <= 0 {
		every = 15 * time.Minute
	}
	due, err := j.Store.DueChecks(ctx, every, 50)
	if err != nil {
		j.Logger.Warn("direct: due checks", "err", err)
		return 0
	}
	for _, d := range due {
		result := j.Checker.Check(ctx, d.IP, d.Port, direct.Name(d.IP, d.HomeID, d.Domain), d.ServerID)
		if err := j.Store.SetCheck(ctx, d.ServerID, result, d.Port); err != nil {
			j.Logger.Warn("direct: keeping a check", "server_id", d.ServerID, "err", err)
		}
	}
	return len(due)
}

// Run issues and checks every 30 s until ctx ends.
func (j *Jobs) Run(ctx context.Context) {
	tk := time.NewTicker(30 * time.Second)
	defer tk.Stop()
	for {
		j.IssueOnce(ctx)
		j.CheckOnce(ctx)
		if j.now().Sub(j.lastPurge) >= time.Hour {
			j.lastPurge = j.now()
			j.PurgeOnce(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
		}
	}
}
