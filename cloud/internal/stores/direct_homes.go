package stores

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/cloud/internal/direct"
)

// Story 50.37: the names of homes known by their key (direct_homes), with or without an account.

// KeyHome is a home's row in direct_homes.
type KeyHome struct {
	HomeID, Domain, CA string
	PublicKey          []byte
	ServerID           sql.NullString // a linked home that bound its key
	CSR                []byte
	CSRAt              sql.NullTime
	CertPEM            string
	IssuedAt, NotAfter sql.NullTime
	Error              string
	CreatedAt          time.Time
}

// KeyHome reads a home by its home ID (sql.ErrNoRows: none).
func (d *Direct) KeyHome(ctx context.Context, homeID string) (KeyHome, error) {
	var h KeyHome
	var pem, errText sql.NullString
	err := d.DB.QueryRowContext(ctx, `
        SELECT home_id, domain, ca, public_key, server_id::text, csr, csr_at, cert_pem, issued_at, not_after, error, created_at
          FROM direct_homes WHERE home_id = $1`, homeID).
		Scan(&h.HomeID, &h.Domain, &h.CA, &h.PublicKey, &h.ServerID, &h.CSR, &h.CSRAt, &pem, &h.IssuedAt, &h.NotAfter, &errText, &h.CreatedAt)
	h.CertPEM, h.Error = pem.String, errText.String
	return h, err
}

// NewKeyHomesSince counts the homes named since t (the daily cap).
func (d *Direct) NewKeyHomesSince(ctx context.Context, t time.Time) (int, error) {
	var n int
	err := d.DB.QueryRowContext(ctx, `SELECT count(*)::int FROM direct_homes WHERE created_at >= $1`, t).Scan(&n)
	return n, err
}

// NameKeyHome gives the home of spki its name: a known home its own (seen now), a new one a
// domain and CA chosen by pick (the most room this week). created says the row is new; overflow
// that the week's budgets were all used (an alert).
func (d *Direct) NameKeyHome(ctx context.Context, homeID string, spki []byte, pick func([]direct.DomainUse) (string, string, bool), now time.Time) (h KeyHome, created, overflow bool, err error) {
	h, err = d.KeyHome(ctx, homeID)
	if err == nil {
		_, err = d.DB.ExecContext(ctx, `UPDATE direct_homes SET last_seen_at = now() WHERE home_id = $1`, homeID)
		return h, false, false, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return KeyHome{}, false, false, err
	}
	use, err := d.DomainUse(ctx, now)
	if err != nil {
		return KeyHome{}, false, false, err
	}
	domain, ca, overflow := pick(use)
	if domain == "" {
		return KeyHome{}, false, false, errors.New("no direct-name domain is configured")
	}
	res, err := d.DB.ExecContext(ctx, `
        INSERT INTO direct_homes (home_id, public_key, domain, ca) VALUES ($1, $2, $3, $4)
        ON CONFLICT (home_id) DO NOTHING`, homeID, spki, domain, ca)
	if err != nil {
		return KeyHome{}, false, false, err
	}
	n, _ := res.RowsAffected()
	// a concurrent ask may have won: the row is the answer
	h, err = d.KeyHome(ctx, homeID)
	return h, n == 1, overflow && n == 1, err
}

// PutKeyHomeCSR queues a home's CSR for the worker.
func (d *Direct) PutKeyHomeCSR(ctx context.Context, homeID string, csr []byte) error {
	_, err := d.DB.ExecContext(ctx, `
        UPDATE direct_homes SET csr = $2, csr_at = now(), error = NULL, last_seen_at = now(), updated_at = now()
         WHERE home_id = $1`, homeID, csr)
	return err
}

// SeenKeyHome records a request from the home (its row is kept 120 days after the last).
func (d *Direct) SeenKeyHome(ctx context.Context, homeID string) error {
	_, err := d.DB.ExecContext(ctx, `UPDATE direct_homes SET last_seen_at = now() WHERE home_id = $1`, homeID)
	return err
}

// PendingKeyHomes are the CSRs waiting for the worker, oldest first.
func (d *Direct) PendingKeyHomes(ctx context.Context, limit int) ([]KeyHome, error) {
	rows, err := d.DB.QueryContext(ctx, `
        SELECT home_id FROM direct_homes WHERE csr IS NOT NULL ORDER BY updated_at LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	_ = rows.Close()
	out := make([]KeyHome, 0, len(ids))
	for _, id := range ids {
		h, err := d.KeyHome(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, nil
}

// SetKeyHomeIssued keeps a chain: the first counts against the domain's week, a renewal doesn't.
func (d *Direct) SetKeyHomeIssued(ctx context.Context, homeID, ca, chainPEM string, notAfter time.Time) error {
	_, err := d.DB.ExecContext(ctx, `
        UPDATE direct_homes SET cert_pem = $2, ca = $3, not_after = $4, csr = NULL, error = NULL,
               issued_at = COALESCE(issued_at, now()),
               renewed_at = CASE WHEN issued_at IS NULL THEN NULL ELSE now() END,
               updated_at = now()
         WHERE home_id = $1`, homeID, chainPEM, ca, notAfter)
	return err
}

// SetKeyHomeIssueError keeps why issuing failed. The CSR is dropped: the home sends another when
// it reads the failure (at most one each 6 hours), so a CA that refuses is not asked again and
// again for nothing.
func (d *Direct) SetKeyHomeIssueError(ctx context.Context, homeID, why string) error {
	_, err := d.DB.ExecContext(ctx, `UPDATE direct_homes SET error = $2, csr = NULL, updated_at = now() WHERE home_id = $1`, homeID, why)
	return err
}

// BindKeyHome attaches a home's key row to the server whose tunnel proved it holds the key. A row
// attached to another server is never moved (false); a row the server had before (an old key) is
// let go.
func (d *Direct) BindKeyHome(ctx context.Context, homeID, serverID string) (bool, error) {
	tx, err := d.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	// the row, locked: free or already this server's (a row bound to another never moves)
	var free bool
	err = tx.QueryRowContext(ctx, `
        SELECT server_id IS NULL OR server_id = $2 FROM direct_homes WHERE home_id = $1 FOR UPDATE`,
		homeID, serverID).Scan(&free)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !free) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// the server's old row lets go first: server_id is unique
	if _, err := tx.ExecContext(ctx, `UPDATE direct_homes SET server_id = NULL WHERE server_id = $1 AND home_id <> $2`, serverID, homeID); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE direct_homes SET server_id = $2, last_seen_at = now() WHERE home_id = $1`, homeID, serverID); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// PurgeKeyHomes deletes the homes with no server not heard from since before.
func (d *Direct) PurgeKeyHomes(ctx context.Context, before time.Time) (int64, error) {
	res, err := d.DB.ExecContext(ctx, `DELETE FROM direct_homes WHERE server_id IS NULL AND last_seen_at < $1`, before)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
