package statements

// The session and inventory scopes (Epic 62 story 62.02 §3).
//
// A plugin's screen runs its statements for a person, not for a job: the call's scope is
// a session scope, Invocation "session:<user id>", no subject and no library, and
// Libraries, the libraries that person may change (nil for an admin: every library). A
// statement a screen runs names the set in its header, "-- scope: libraries $n", and
// compares with "library_id = ANY($n)": the executor binds $n to the set itself, whatever
// the caller sent, so a screen never widens its own scope. A session call to a statement
// without that header is refused, and so is a session call to a statement checked by
// subject or library (a job's kinds: a session has neither). Any other check (a row kind:
// transcript $n, season $n, …) passes only for a row of one of the session's libraries.
//
// The inventory scope marks a plugin's delete statements (README §6). No call through the
// plugin API runs one, for any token or session: only the core stage plugin_data_delete
// does, from the release's bundle (story 62.05).

import (
	"context"
	"strings"

	"github.com/google/uuid"
)

// The scope kinds of story 62.02.
const (
	// ScopeLibraries is "-- scope: libraries $n": the session's libraries, bound by the host.
	ScopeLibraries = "libraries"
	// ScopeInventory is "-- scope: inventory": a data category's delete, never served.
	ScopeInventory = "inventory"
	// SessionPrefix starts a session scope's Invocation.
	SessionPrefix = "session:"
)

// SessionInvocation is the Invocation of a user's session scope.
func SessionInvocation(userID string) string { return SessionPrefix + userID }

// Session reports whether the scope is a person's session (a screen's action), not a job's
// token.
func (s Scope) Session() bool { return strings.HasPrefix(s.Invocation, SessionPrefix) }

// LibrariesArg is the argument the statement binds the session's libraries to (0: none).
func (s *Statement) LibrariesArg() int {
	for _, c := range s.Checks() {
		if c.Scope == ScopeLibraries {
			return c.Arg
		}
	}
	return 0
}

// sessionRules refuses what neither kind of call may run: an inventory statement through
// the plugin API at all, a session call to a statement without the libraries header or
// checked by a job's kinds, and a job's call to a session's statement.
func sessionRules(sc Scope, st *Statement) *Error {
	if st.Scope == ScopeInventory {
		return refuse(403, CodeScope, st.Name+": an inventory statement runs only in the core's data delete")
	}
	n := st.LibrariesArg()
	if !sc.Session() {
		if n > 0 {
			return refuse(403, CodeScope, st.Name+": a screen's statement (scope libraries) runs only for a session")
		}
		return nil
	}
	if n == 0 {
		return refuse(403, CodeScope, st.Name+": a session runs only statements with the header scope: libraries $n")
	}
	for _, c := range st.Checks() {
		if c.Scope == "subject" || c.Scope == "library" {
			return refuse(403, CodeScope, st.Name+": scope "+c.Scope+" is a job's; a session has no subject or library")
		}
	}
	return nil
}

// bindLibraries sets the statement's libraries argument to the session's set (every
// library for nil), as a uuid array's text ({a,b}, as decodeArg sends an array), whatever the caller sent in its place.
func (e *Executor) bindLibraries(ctx context.Context, sc Scope, st *Statement, args []any) ([]any, *Error) {
	n := st.LibrariesArg()
	for len(args) < n {
		args = append(args, nil)
	}
	set := sc.Libraries
	if set == nil {
		all, err := e.allLibraries(ctx)
		if err != nil {
			return nil, refuse(503, CodeDatabase, err.Error())
		}
		set = all
	}
	ids := make([]string, len(set))
	for i, l := range set {
		id, err := uuid.Parse(l)
		if err != nil {
			return nil, refuse(403, CodeScope, st.Name+": the session's library "+l+" is not an id")
		}
		ids[i] = id.String()
	}
	out := make([]any, len(args))
	copy(out, args)
	out[n-1] = "{" + strings.Join(ids, ",") + "}"
	return out, nil
}

// allLibraries is every library's id: an admin's session set.
func (e *Executor) allLibraries(ctx context.Context) ([]string, error) {
	rows, err := e.DB.QueryContext(ctx, `SELECT CAST(id AS text) FROM libraries ORDER BY 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// inLibraries reports whether lib is one of the session's libraries (nil: every one).
func inLibraries(lib string, set []string) bool {
	if set == nil {
		return true
	}
	for _, l := range set {
		if sameID(l, lib) {
			return true
		}
	}
	return false
}
