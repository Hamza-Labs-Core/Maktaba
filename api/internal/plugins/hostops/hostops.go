// Package hostops is the closed registry of host operations (Epic 62 story 62.02 §2): the
// Go work a first-party plugin's screen action (kind = "host") or, for the ops marked
// Runner, its runner (trusted/hostop, story 62.09) may ask the API to do.
//
// An op is Go code of this release, never the plugin's: the plugin names it and passes its
// input, which the op reads into its own typed struct. An op resolves the libraries it
// touches from ids on the server (Libraries), never from an argument it was given (except
// where it names a target library that it then checks), so the door can refuse a person
// who may not change one of them; an op with no Libraries is an admin's alone.
//
// The registry's names are exported to shared/plugins/hostops.json (api/cmd/hostops-export,
// checked by TestTheRepositorysHostOpsJSONIsCurrent), which the four manifest validators read: a
// manifest's [trusted] host_ops may list only ops this file names. The ops are the API's
// own packages', added when they load (Register, from an init of this release's code:
// api/internal/plugins/hostops/review has the review plugin's, story 62.08); the binaries
// that serve or export them import those packages.
package hostops

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"

	"github.com/google/uuid"
)

// Caller is who runs an op, and what the door gives it.
type Caller struct {
	UserID   string
	IsAdmin  bool
	PluginID string
	Action   string
	// Libraries are the libraries the person may change (nil for an admin: every one).
	Libraries []string
	// DB is the home's database; Tx is the transaction of an op that Writes, in which the
	// door writes its audit row once Run returns.
	DB *sql.DB
	Tx *sql.Tx
	// Upload reads an upload_id the person sent with this action (once: the upload goes).
	Upload func(id string) ([]byte, error)
	// Download registers a file this action made and answers its one-use URL.
	Download func(name, contentType string, body []byte) (string, error)
	// Job is the job a runner op is called for (trusted/hostop, story 62.09); nil for a
	// person's action. A runner op works only on rows of the job's subject.
	Job *Job

	record Record
}

// Job is the job of a runner's call: its id, stage and subject, from its plugin token.
type Job struct {
	ID          int64
	Stage       string
	SubjectKind string
	SubjectID   string
}

// Record is what an op's audit row says: ids and counts only, never text.
type Record struct {
	IDs    []string       `json:"ids,omitempty"`
	Counts map[string]int `json:"counts,omitempty"`
	UndoOf string         `json:"undo_of,omitempty"`
	RunID  string         `json:"run_id,omitempty"`
}

// Note adds ids and counts to the op's audit row.
func (c *Caller) Note(ids []string, counts map[string]int) {
	c.record.IDs = append(c.record.IDs, ids...)
	for k, n := range counts {
		if c.record.Counts == nil {
			c.record.Counts = map[string]int{}
		}
		c.record.Counts[k] += n
	}
}

// NoteRun names the run (a fix run, a deletion) the op started or undid.
func (c *Caller) NoteRun(runID, undoOf string) {
	c.record.RunID = runID
	c.record.UndoOf = undoOf
}

// Recorded is the audit record the op built.
func (c *Caller) Recorded() Record { return c.record }

// ErrUpload is an upload_id that is not the caller's, has expired or was used.
var ErrUpload = errors.New("hostops: no such upload for this person")

// Refusal is an op's own answer to a request it will not do: its status, code and detail
// reach the person as a problem. Any other error of Run is a 500.
type Refusal struct {
	Status int
	Code   string
	Detail string
}

func (r *Refusal) Error() string { return r.Code + ": " + r.Detail }

// Op is one host operation.
type Op struct {
	// Input is a new value of the op's typed input (a pointer to its struct): the door
	// reads the action's arguments into it, refusing a field it does not have.
	Input func() any
	// Writes: the op changes rows (it runs in a transaction, and is audited).
	Writes bool
	// Runner: a plugin's runner may call it through trusted/hostop (story 62.09).
	Runner bool
	// Postgres: it needs what only Postgres has (Find Similar's search, Fix everywhere,
	// README §8.5); trusted/hostop refuses it on a SQLite home (409
	// plugin_action_needs_postgres), as the door refuses an action marked db = "postgres".
	Postgres bool
	// Libraries resolves the libraries the op touches from ids on the server (nil: the op
	// is an admin's alone).
	Libraries func(ctx context.Context, db *sql.DB, in any) ([]uuid.UUID, error)
	// Run does the work: its result, the arguments of its undo action (nil: none).
	Run func(ctx context.Context, c *Caller, in any) (result any, undoArgs any, err error)
}

// Registry is a set of ops by name.
type Registry map[string]Op

// ops is the release's registry: closed, so a plugin can never add one.
var ops = Registry{}

// Default is the release's registry.
func Default() Registry { return ops }

// Register adds an op to the release's registry. Only this release's packages call it, from
// an init (so the registry is whole before the API serves); a name twice is a programming
// error.
func Register(name string, op Op) {
	if _, dup := ops[name]; dup {
		panic("hostops: " + name + " is registered twice")
	}
	ops[name] = op
}

// Names are the registry's op names, sorted.
func (r Registry) Names() []string {
	out := make([]string, 0, len(r))
	for n := range r {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// exported is one op as hostops.json lists it.
type exported struct {
	Name   string `json:"name"`
	Writes bool   `json:"writes"`
	Runner bool   `json:"runner"`
}

// JSON is shared/plugins/hostops.json for the registry: every op's name, whether it writes,
// and whether a runner may call it.
func (r Registry) JSON() []byte {
	doc := struct {
		Schema int        `json:"schema"`
		Ops    []exported `json:"ops"`
	}{Schema: 1, Ops: []exported{}}
	for _, n := range r.Names() {
		doc.Ops = append(doc.Ops, exported{Name: n, Writes: r[n].Writes, Runner: r[n].Runner})
	}
	b, _ := json.MarshalIndent(doc, "", "  ")
	return append(b, '\n')
}
