package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testCopyLock = "    IF to_regclass('public.cluster_nodes') IS NOT NULL THEN\n" +
	"        LOCK TABLE cluster_nodes IN EXCLUSIVE MODE;\n    END IF;\n"

func doBlock(body string) string {
	return "-- +goose StatementBegin\nDO $$\nBEGIN\n" + body + "END;\n$$;\n-- +goose StatementEnd\n"
}

func TestACLLockAsksTheLockBeforeATablesGrant(t *testing.T) {
	cases := []struct {
		name, file, body string
		want             int
	}{
		{"a role block with the lock first", "0248_a.sql",
			"-- +goose NO TRANSACTION\n-- +goose Up\n" + doBlock(testCopyLock+
				"    EXECUTE 'REVOKE ALL ON ALL TABLES IN SCHEMA public FROM r';\n"+
				"    EXECUTE format('GRANT SELECT ON %I TO r', t);\n") +
				"-- +goose Down\n" + doBlock(testCopyLock+"    EXECUTE format('REVOKE ALL ON %I FROM r', t);\n"), 0},
		{"a role block without it", "0248_a.sql",
			"-- +goose NO TRANSACTION\n-- +goose Up\n" + doBlock(
				"    EXECUTE 'REVOKE ALL ON ALL TABLES IN SCHEMA public FROM r';\n") + "-- +goose Down\nSELECT 1;\n", 1},
		{"the lock after the grant", "0248_a.sql",
			"-- +goose Up\n" + doBlock("    GRANT SELECT ON t TO r;\n"+testCopyLock) + "-- +goose Down\nSELECT 1;\n", 1},
		{"a plain grant, in the Down", "0249_a.sql",
			"-- +goose Up\nSELECT 1;\n-- +goose Down\nREVOKE ALL ON audit_log FROM maktaba_worker;\n", 1},
		{"a transaction's earlier lock statement", "0249_a.sql",
			"-- +goose Up\nLOCK TABLE cluster_nodes IN EXCLUSIVE MODE;\nGRANT SELECT ON t TO r;\n-- +goose Down\nSELECT 1;\n", 0},
		{"no transaction: an earlier statement's lock is gone", "0249_a.sql",
			"-- +goose NO TRANSACTION\n-- +goose Up\n" + doBlock(testCopyLock) +
				"-- +goose StatementBegin\nGRANT SELECT ON t TO r;\n-- +goose StatementEnd\n-- +goose Down\nSELECT 1;\n", 1},
		{"not tables: functions, sequences, schemas, memberships", "0249_a.sql",
			"-- +goose Up\nREVOKE EXECUTE ON FUNCTION f(uuid) FROM PUBLIC;\nGRANT USAGE ON SCHEMA public TO r;\n" +
				"GRANT USAGE, SELECT ON SEQUENCE s TO r;\nREVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM r;\n" +
				"GRANT r TO maktaba_worker;\nGRANT ALTER SYSTEM ON PARAMETER max_slot_wal_keep_size TO r;\n" +
				doBlock("    RAISE NOTICE 'r: not ours to revoke';\n") + "-- +goose Down\nSELECT 1;\n", 0},
		{"a function's body runs when called", "0249_a.sql",
			"-- +goose Up\n-- +goose StatementBegin\nCREATE OR REPLACE FUNCTION f() RETURNS void\n" +
				"LANGUAGE plpgsql AS $f$\nBEGIN\n    EXECUTE format('GRANT SELECT ON %s TO maktaba_replicas', 't');\nEND\n$f$;\n" +
				"REVOKE EXECUTE ON FUNCTION f() FROM PUBLIC;\n-- +goose StatementEnd\n-- +goose Down\nSELECT 1;\n", 0},
		{"a released slot runs as it shipped", "0244_a.sql",
			"-- +goose Up\nGRANT SELECT ON t TO r;\n-- +goose Down\nSELECT 1;\n", 0},
		{"SQLite has no grants", "0249_a.sqlite.sql", "-- +goose Up\nGRANT SELECT ON t TO r;\n", 0},
	}
	for _, c := range cases {
		vs := aclLockCheck(c.file, []byte(c.body))
		if len(vs) != c.want {
			t.Errorf("%s: %d violation(s), want %d: %v", c.name, len(vs), c.want, vs)
		}
		for _, v := range vs {
			if v.Rule != "acl-lock" || !strings.Contains(v.Message, "cluster_nodes IN EXCLUSIVE MODE") {
				t.Errorf("%s: %+v", c.name, v)
			}
		}
	}
}

// The repository's migrations from slot aclLockFrom on hold the rule.
func TestACLLockHoldsForTheRepository(t *testing.T) {
	files, err := listMigrations(filepath.Join("..", "..", "shared", "db", "migrations"))
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, f := range files {
		if strings.HasSuffix(f, ".sqlite.sql") || slotOf(f) < aclLockFrom {
			continue
		}
		body, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		seen++
		for _, v := range aclLockCheck(f, body) {
			t.Errorf("%s: %s", filepath.Base(v.File), v.Message)
		}
	}
	if seen == 0 {
		t.Fatal("no migration from slot aclLockFrom read")
	}
}

func TestTheAppendOnlyRuleLetsAnEditAddTheCopyLockAlone(t *testing.T) {
	base := normalizeForComparison([]byte("-- +goose Up\nDO $$\nBEGIN\n    REVOKE ALL ON t FROM r;\nEND;\n$$;\n"))
	locked := normalizeForComparison([]byte("-- +goose Up\nDO $$\nBEGIN\n    -- the lock\n" + testCopyLock +
		"    REVOKE ALL ON t FROM r;\nEND;\n$$;\n"))
	if !sameButTheCopyLock(base, locked) {
		t.Fatal("the lock alone added: refused")
	}
	more := normalizeForComparison([]byte("-- +goose Up\nDO $$\nBEGIN\n" + testCopyLock +
		"    REVOKE ALL ON t FROM r;\n    GRANT SELECT ON t TO r;\nEND;\n$$;\n"))
	if sameButTheCopyLock(base, more) {
		t.Fatal("the lock and a grant added: allowed")
	}
	if sameButTheCopyLock(base, base) {
		t.Fatal("no change counted as the lock added")
	}
	if sameButTheCopyLock(locked, base) {
		t.Fatal("the lock removed: allowed")
	}
}
