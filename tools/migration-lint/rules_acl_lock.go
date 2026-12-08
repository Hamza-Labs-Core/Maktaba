package main

// A table's GRANT or REVOKE first holds off machines' copy grants (rule acl-lock).
//
// A machine logging in to the home runs cluster_node_replica_grant, which takes a share
// lock on cluster_nodes and then, in cluster_copy_publication, grants its copy every table
// it lacks: during an update, every table the update made. Postgres takes no lock for a
// GRANT or REVOKE, so a migration's GRANT or REVOKE on a table the login grants on at the
// same moment fails with "tuple concurrently updated", and the update rolls back. A
// Postgres migration from slot aclLockFrom on therefore takes cluster_nodes in EXCLUSIVE
// mode before any GRANT or REVOKE on a table, in the same statement (a DO block, as
// tools/plugins/roles.py writes), or in an earlier statement of a section that runs in one
// transaction:
//
//	IF to_regclass('public.cluster_nodes') IS NOT NULL THEN
//	    LOCK TABLE cluster_nodes IN EXCLUSIVE MODE;
//	END IF;
//
// Grants on functions, sequences, schemas and the like, a role's membership and the body
// of a function the migration defines (it runs when called, not now) are not checked.

import (
	"fmt"
	"regexp"
	"strings"
)

// aclLockFrom is the first slot the rule holds: the first one no release had when the rule
// came (v0.3.181 is schema 244). A released migration runs as it shipped.
const aclLockFrom = 245

var (
	reACLKeyword   = regexp.MustCompile(`(?i)\b(GRANT|REVOKE)\b`)
	reACLOn        = regexp.MustCompile(`(?i)\bON\s+([A-Za-z_%][A-Za-z0-9_.%"]*)(?:\s+([A-Za-z_]+))?`)
	reACLTarget    = regexp.MustCompile(`(?i)\b(TO|FROM)\b`)
	reCopyLock     = regexp.MustCompile(`(?i)\bLOCK\s+TABLE\s+(?:ONLY\s+)?(?:public\.)?cluster_nodes\s+IN\s+EXCLUSIVE\s+MODE\b`)
	reFunctionHead = regexp.MustCompile(`(?is)\bCREATE\s+(?:OR\s+REPLACE\s+)?(?:FUNCTION|PROCEDURE)\b.*?\bAS\s+(\$[A-Za-z0-9_]*\$)`)
	reGooseBlock   = regexp.MustCompile(`(?s)--\s*\+goose\s+StatementBegin\s*\n(.*?)--\s*\+goose\s+StatementEnd`)
)

// notTables are the objects a GRANT or REVOKE ... ON <kind> names that are not tables.
var notTables = map[string]bool{
	"FUNCTION": true, "FUNCTIONS": true, "PROCEDURE": true, "ROUTINE": true, "SEQUENCE": true,
	"SCHEMA": true, "DATABASE": true, "LANGUAGE": true, "TYPE": true, "DOMAIN": true,
	"FOREIGN": true, "LARGE": true, "TABLESPACE": true, "PARAMETER": true,
}

// withoutFunctionBodies blanks the dollar-quoted body of each function or procedure a
// statement defines.
func withoutFunctionBodies(s string) string {
	for {
		loc := reFunctionHead.FindStringSubmatchIndex(s)
		if loc == nil {
			return s
		}
		tag := s[loc[2]:loc[3]]
		end := strings.Index(s[loc[3]:], tag)
		if end < 0 {
			return s[:loc[0]]
		}
		s = s[:loc[0]] + " " + s[loc[3]+end+len(tag):]
	}
}

// firstTableACL answers where a statement first grants or revokes on a table, or -1.
func firstTableACL(stmt string) int {
	for _, m := range reACLKeyword.FindAllStringIndex(stmt, -1) {
		rest := stmt[m[1]:]
		if i := strings.IndexAny(rest, ";'"); i >= 0 {
			rest = rest[:i]
		}
		if t := reACLTarget.FindStringIndex(rest); t != nil {
			rest = rest[:t[0]]
		}
		on := reACLOn.FindStringSubmatch(rest)
		if on == nil {
			continue // a role's membership
		}
		kind := strings.ToUpper(on[1])
		if kind == "ALL" {
			if strings.EqualFold(on[2], "TABLES") {
				return m[0]
			}
			continue
		}
		if notTables[kind] {
			continue
		}
		return m[0]
	}
	return -1
}

// sectionStatements splits a section into what goose runs as one statement each.
func sectionStatements(section string) []string {
	var out []string
	last := 0
	for _, loc := range reGooseBlock.FindAllStringSubmatchIndex(section, -1) {
		out = append(out, splitStatements(stripComments([]byte(section[last:loc[0]])))...)
		out = append(out, string(stripComments([]byte(section[loc[2]:loc[3]]))))
		last = loc[1]
	}
	out = append(out, splitStatements(stripComments([]byte(section[last:])))...)
	return out
}

// aclLockCheck is the rule over one Postgres migration.
func aclLockCheck(file string, body []byte) []violation {
	if strings.HasSuffix(file, ".sqlite.sql") || slotOf(file) < aclLockFrom {
		return nil
	}
	text := string(body)
	inTx := !reNoTx.Match(body)
	sections := map[string]string{"Up": text, "Down": ""}
	if loc := reGooseDown.FindStringIndex(text); loc != nil {
		sections["Up"], sections["Down"] = text[:loc[0]], text[loc[1]:]
	}
	var out []violation
	for _, name := range []string{"Up", "Down"} {
		locked := false
		for i, st := range sectionStatements(sections[name]) {
			st = withoutFunctionBodies(st)
			acl := firstTableACL(st)
			lock := reCopyLock.FindStringIndex(st)
			heldBefore := locked && inTx
			lockedFirst := lock != nil && lock[0] < acl
			if acl >= 0 && !heldBefore && !lockedFirst {
				out = append(out, violation{
					File: file,
					Rule: "acl-lock",
					Message: fmt.Sprintf("%s statement %d: %q grants or revokes on a table without first taking "+
						"cluster_nodes IN EXCLUSIVE MODE: a machine logging in grants its copy the same tables, "+
						"and the two at once fail (\"tuple concurrently updated\")",
						name, i+1, oneLine(st[acl:], 80)),
				})
			}
			if lock != nil {
				locked = true
			}
		}
	}
	return out
}

// copyLockSQL is the lock statement the append-only rule lets a later edit add to an
// existing migration: it changes no schema, only what a login's grant waits for.
const copyLockSQL = "IF to_regclass('public.cluster_nodes') IS NOT NULL THEN " +
	"LOCK TABLE cluster_nodes IN EXCLUSIVE MODE; END IF;"

// sameButTheCopyLock says the two normalized bodies differ only by the copy lock.
func sameButTheCopyLock(base, current string) bool {
	without := func(s string) string {
		return strings.Join(strings.Fields(strings.ReplaceAll(s, copyLockSQL, " ")), " ")
	}
	return without(base) == without(current) &&
		strings.Count(current, copyLockSQL) > strings.Count(base, copyLockSQL)
}
