package cluster

// The storage check's fix button (System health → a machine's library storage):
// how each machine mounts the folders its path map reads, and the admin's
// request to remount one. Both live in app_settings, one key per machine
// ("home" or a node's id), as the pipeline keeps them
// (pipeline/src/maktaba_pipeline/cluster/remount.py):
//
//	storage.mounts.<machine>   {"mounts": [MountDef, ...]}  learnt from the live
//	                           mount by the machine's storage check, or written by an admin
//	storage.remount.<machine>  RemountRequest              the latest request
//
// The machine's worker that checks the storage takes a request within 30 s,
// mounts with the stored definition and writes the outcome. Only NFS without
// credentials is stored: an SMB share needs its password, never kept here.

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// MountDef is how one folder is mounted:
// mount -t nfs -o <options> <host>:<export> <local>.
type MountDef struct {
	Local    string `json:"local"`
	Protocol string `json:"protocol"`
	Host     string `json:"host"`
	Export   string `json:"export"`
	Options  string `json:"options"`
	// Origin is "learned" (from the live mount) or "admin".
	Origin string `json:"origin"`
}

// RemountRequest is a machine's latest Remount and its outcome.
type RemountRequest struct {
	ID          string     `json:"id"`
	Local       string     `json:"local"`
	State       string     `json:"state"` // requested, running, done, failed
	Code        string     `json:"code,omitempty"`
	Message     *string    `json:"message,omitempty"`
	RequestedBy string     `json:"requested_by"`
	RequestedAt time.Time  `json:"requested_at"`
	StartedAt   *time.Time `json:"started_at,omitempty"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
}

// RemountStale is how long a request may stay requested or running before
// another may replace it (a machine that went away, a worker that died).
const RemountStale = 5 * time.Minute

// Pending says the request is still waiting for, or held by, its machine.
func (r *RemountRequest) Pending(now time.Time) bool {
	return r != nil && (r.State == "requested" || r.State == "running") && now.Sub(r.RequestedAt) < RemountStale
}

var (
	// ErrBadMount is returned for a definition that could not be handed to mount.
	ErrBadMount = errors.New("cluster: a mount is NFS: host, an absolute export path, options of letters, digits and =,._- and an absolute local folder")
	// ErrNoMount is returned for a remount of a folder with no definition.
	ErrNoMount = errors.New("cluster: no mount is defined for that folder on that machine")
	// ErrRemountPending is returned while the machine's last request waits.
	ErrRemountPending = errors.New("cluster: a remount of this machine is already waiting")
)

var (
	mountHostRE    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.\-]*$|^\[[0-9A-Fa-f:.]+\]$`)
	mountExportRE  = regexp.MustCompile(`^/[A-Za-z0-9._/\-]*$`)
	mountOptionsRE = regexp.MustCompile(`^[A-Za-z0-9=,._\-]*$`)
)

// refusedOptions never reach a mount: a share brings no set-user-id programs or
// device files onto the machine (the pipeline also always adds nosuid,nodev).
var refusedOptions = map[string]bool{"suid": true, "dev": true}

func hasRefusedOption(opts string) bool {
	for _, o := range strings.Split(opts, ",") {
		if refusedOptions[strings.ToLower(strings.TrimSpace(o))] {
			return true
		}
	}
	return false
}

// MountOptions is d's options with nosuid,nodev added, as the pipeline mounts it.
func MountOptions(d MountDef) string {
	out := []string{}
	have := map[string]bool{}
	for _, o := range strings.Split(d.Options, ",") {
		if o = strings.TrimSpace(o); o != "" {
			out = append(out, o)
			have[strings.ToLower(o)] = true
		}
	}
	for _, o := range []string{"nosuid", "nodev"} {
		if !have[o] {
			out = append(out, o)
		}
	}
	return strings.Join(out, ",")
}

func mountDir(p string) string {
	p = strings.ReplaceAll(strings.TrimSpace(p), `\`, "/")
	if !strings.HasSuffix(p, "/") {
		p += "/"
	}
	return p
}

// NormaliseMount trims the fields, gives the folder its trailing slash and
// checks what the pipeline checks before it runs mount (remount.validate).
func NormaliseMount(d MountDef) (MountDef, error) {
	d.Local = mountDir(d.Local)
	d.Host = strings.TrimSpace(d.Host)
	d.Export = strings.TrimSpace(d.Export)
	d.Options = strings.TrimSpace(d.Options)
	if d.Protocol == "" {
		d.Protocol = "nfs"
	}
	switch {
	case d.Protocol != "nfs",
		!mountHostRE.MatchString(d.Host) || len(d.Host) > 253,
		!mountExportRE.MatchString(d.Export) || len(d.Export) > 1024,
		!mountOptionsRE.MatchString(d.Options) || len(d.Options) > 512 || hasRefusedOption(d.Options),
		!strings.HasPrefix(d.Local, "/") || strings.Contains(d.Local, "\x00") ||
			strings.Contains(d.Local, "/../") || len(d.Local) > 1024:
		return d, ErrBadMount
	}
	return d, nil
}

// MountsKey and RemountKey are the app_settings keys of a machine.
func MountsKey(machine string) string  { return "storage.mounts." + machine }
func RemountKey(machine string) string { return "storage.remount." + machine }

// MountStore keeps the mount definitions and the Remount requests.
type MountStore interface {
	Mounts(ctx context.Context, machine string) ([]MountDef, error)
	// PutMount stores an admin's definition (it replaces the folder's learnt one).
	PutMount(ctx context.Context, machine string, d MountDef) ([]MountDef, error)
	Remount(ctx context.Context, machine string) (*RemountRequest, error)
	// RequestRemount asks the machine to remount local (ErrNoMount,
	// ErrRemountPending).
	RequestRemount(ctx context.Context, machine, local, by string, now time.Time) (*RemountRequest, error)
}

func newRequestID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func findMount(defs []MountDef, local string) bool {
	local = mountDir(local)
	for _, d := range defs {
		if strings.EqualFold(d.Local, local) {
			return true
		}
	}
	return false
}

func withMount(defs []MountDef, d MountDef) []MountDef {
	out := []MountDef{}
	for _, x := range defs {
		if !strings.EqualFold(x.Local, d.Local) {
			out = append(out, x)
		}
	}
	out = append(out, d)
	sort.Slice(out, func(i, j int) bool { return out[i].Local < out[j].Local })
	return out
}

// PGMounts is the Postgres MountStore (app_settings).
type PGMounts struct{ DB *sql.DB }

var _ MountStore = (*PGMounts)(nil)

func (p *PGMounts) get(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, key string, lock bool, into any) (bool, error) {
	query := `SELECT value::text FROM app_settings WHERE key = $1`
	if lock {
		query += ` FOR UPDATE`
	}
	var raw string
	err := q.QueryRowContext(ctx, query, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal([]byte(raw), into)
}

func putSetting(ctx context.Context, tx *sql.Tx, key string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO app_settings (key, value, updated_at) VALUES ($1, $2::jsonb, now())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = EXCLUDED.updated_at`,
		key, string(raw))
	return err
}

type mountsDoc struct {
	Mounts []MountDef `json:"mounts"`
}

func (p *PGMounts) Mounts(ctx context.Context, machine string) ([]MountDef, error) {
	var doc mountsDoc
	if _, err := p.get(ctx, p.DB, MountsKey(machine), false, &doc); err != nil {
		return nil, err
	}
	if doc.Mounts == nil {
		return []MountDef{}, nil
	}
	return doc.Mounts, nil
}

func (p *PGMounts) PutMount(ctx context.Context, machine string, d MountDef) ([]MountDef, error) {
	d, err := NormaliseMount(d)
	if err != nil {
		return nil, err
	}
	d.Origin = "admin"
	tx, err := p.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var doc mountsDoc
	if _, err := p.get(ctx, tx, MountsKey(machine), true, &doc); err != nil {
		return nil, err
	}
	doc.Mounts = withMount(doc.Mounts, d)
	if err := putSetting(ctx, tx, MountsKey(machine), doc); err != nil {
		return nil, err
	}
	return doc.Mounts, tx.Commit()
}

func (p *PGMounts) Remount(ctx context.Context, machine string) (*RemountRequest, error) {
	var r RemountRequest
	ok, err := p.get(ctx, p.DB, RemountKey(machine), false, &r)
	if err != nil || !ok {
		return nil, err
	}
	return &r, nil
}

func (p *PGMounts) RequestRemount(ctx context.Context, machine, local, by string, now time.Time) (*RemountRequest, error) {
	tx, err := p.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var doc mountsDoc
	if _, err := p.get(ctx, tx, MountsKey(machine), false, &doc); err != nil {
		return nil, err
	}
	if !findMount(doc.Mounts, local) {
		return nil, ErrNoMount
	}
	var prev RemountRequest
	had, err := p.get(ctx, tx, RemountKey(machine), true, &prev)
	if err != nil {
		return nil, err
	}
	if had && prev.Pending(now) {
		return &prev, ErrRemountPending
	}
	r := &RemountRequest{ID: newRequestID(), Local: mountDir(local), State: "requested", RequestedBy: by, RequestedAt: now.UTC()}
	if err := putSetting(ctx, tx, RemountKey(machine), r); err != nil {
		return nil, err
	}
	return r, tx.Commit()
}

// MemoryMounts is the in-memory MountStore (SQLite homes, tests).
type MemoryMounts struct {
	mu      sync.Mutex
	Defs    map[string][]MountDef
	Request map[string]*RemountRequest
}

var _ MountStore = (*MemoryMounts)(nil)

func (m *MemoryMounts) Mounts(_ context.Context, machine string) ([]MountDef, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]MountDef{}, m.Defs[machine]...), nil
}

func (m *MemoryMounts) PutMount(_ context.Context, machine string, d MountDef) ([]MountDef, error) {
	d, err := NormaliseMount(d)
	if err != nil {
		return nil, err
	}
	d.Origin = "admin"
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Defs == nil {
		m.Defs = map[string][]MountDef{}
	}
	m.Defs[machine] = withMount(m.Defs[machine], d)
	return append([]MountDef{}, m.Defs[machine]...), nil
}

func (m *MemoryMounts) Remount(_ context.Context, machine string) (*RemountRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r := m.Request[machine]; r != nil {
		c := *r
		return &c, nil
	}
	return nil, nil
}

func (m *MemoryMounts) RequestRemount(_ context.Context, machine, local, by string, now time.Time) (*RemountRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !findMount(m.Defs[machine], local) {
		return nil, ErrNoMount
	}
	if prev := m.Request[machine]; prev.Pending(now) {
		c := *prev
		return &c, ErrRemountPending
	}
	if m.Request == nil {
		m.Request = map[string]*RemountRequest{}
	}
	r := &RemountRequest{ID: newRequestID(), Local: mountDir(local), State: "requested", RequestedBy: by, RequestedAt: now.UTC()}
	m.Request[machine] = r
	c := *r
	return &c, nil
}
