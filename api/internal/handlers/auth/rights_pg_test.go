package auth

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// Story 62.03 end to end on Postgres: an admin grants and revokes a user's review right, each
// change writes one audit_log row and sends user.rights; the user's session answer carries
// the right while it holds; a cloud sign-in of the same user carries none; an admin holds
// every right with no row; a viewer may not touch the routes.
func TestRightsRoutesAndSessionOnPostgres(t *testing.T) {
	c := newCloudHome(t)
	sent := 0
	c.h.RightsChanged = func(context.Context) { sent++ }
	admin := c.user("ada", true)
	rev := c.user("rana", false)
	adminTok := "Bearer " + c.localSignIn("ada")
	revTok := "Bearer " + c.localSignIn("rana")
	rights := func(a answer) string {
		t.Helper()
		l, ok := a.body["rights"].([]any)
		if !ok {
			t.Fatalf("no rights in %d %v", a.code, a.body)
		}
		var s []string
		for _, r := range l {
			s = append(s, r.(string))
		}
		return strings.Join(s, ",")
	}
	path := "/api/users/" + rev.ID + "/rights"

	if a := c.do("GET", path, adminTok, nil); a.code != 200 || rights(a) != "" {
		t.Fatalf("before: %d %v", a.code, a.body)
	}
	if a := c.do("GET", "/api/auth/me", revTok, nil); rights(a) != "" || a.body["user"].(map[string]any)["rights"] != nil {
		t.Fatalf("me before: %v", a.body)
	}
	if a := c.do("PUT", path+"/review", revTok, nil); a.code != 403 {
		t.Fatalf("a viewer grants: %d", a.code)
	}
	if a := c.do("PUT", path+"/review", adminTok, nil); a.code != 200 || rights(a) != "review" {
		t.Fatalf("grant: %d %v", a.code, a.body)
	}
	if a := c.do("PUT", path+"/review", adminTok, nil); a.code != 200 || rights(a) != "review" {
		t.Fatalf("grant again: %d %v", a.code, a.body)
	}
	me := c.do("GET", "/api/auth/me", revTok, nil)
	if rights(me) != "review" || fmt.Sprint(me.body["user"].(map[string]any)["rights"]) != "[review]" {
		t.Fatalf("me after the grant: %v", me.body)
	}
	if a := c.do("DELETE", path+"/review", adminTok, nil); a.code != 200 || rights(a) != "" {
		t.Fatalf("revoke: %d %v", a.code, a.body)
	}
	if a := c.do("GET", "/api/auth/me", revTok, nil); rights(a) != "" {
		t.Fatalf("me after the revoke: %v", a.body)
	}
	if sent != 2 {
		t.Fatalf("%d user.rights events, want 2 (one per change)", sent)
	}
	rows, err := c.db.Query(`SELECT action, CAST(actor_user_id AS text), target_id, target_kind, payload->>'right'
		FROM audit_log WHERE category = 'admin' AND action LIKE 'user.right.%' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var action, actor, target, kind, right string
		if err := rows.Scan(&action, &actor, &target, &kind, &right); err != nil {
			t.Fatal(err)
		}
		got = append(got, strings.Join([]string{action, actor, target, kind, right}, " "))
	}
	_ = rows.Close()
	want := "user.right.grant " + admin.ID + " " + rev.ID + " user review|user.right.revoke " + admin.ID + " " + rev.ID + " user review"
	if strings.Join(got, "|") != want {
		t.Fatalf("audit rows %v, want %s", got, want)
	}

	// an admin: every right, no row
	if a := c.do("GET", "/api/users/"+admin.ID+"/rights", adminTok, nil); rights(a) != "review" {
		t.Fatalf("an admin's rights: %v", a.body)
	}
	if a := c.do("PUT", "/api/users/"+admin.ID+"/rights/review", adminTok, nil); a.code != 200 {
		t.Fatalf("grant to an admin: %d", a.code)
	}
	var n int
	if err := c.db.QueryRow(`SELECT count(*) FROM user_rights WHERE user_id = $1`, admin.ID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("an admin's rows: %d %v", n, err)
	}
	if a := c.do("GET", "/api/auth/me", adminTok, nil); rights(a) != "review" {
		t.Fatalf("an admin's session: %v", a.body)
	}

	// no such user
	if a := c.do("GET", "/api/users/00000000-0000-4000-8000-0000000000ff/rights", adminTok, nil); a.code != 404 {
		t.Fatalf("no such user: %d", a.code)
	}
	if a := c.do("PUT", "/api/users/not-an-id/rights/review", adminTok, nil); a.code != 404 {
		t.Fatalf("not an id: %d", a.code)
	}

	// a cloud sign-in of a user holding the right carries none
	if a := c.do("PUT", path+"/review", adminTok, nil); a.code != 200 {
		t.Fatal(a.code)
	}
	c.link(rev.ID, "cloud-rana", "manage")
	cloudTok, _, sa := c.signIn("cloud-rana")
	if cloudTok == "" {
		t.Fatalf("cloud sign-in: %d %v", sa.code, sa.body)
	}
	if a := c.do("GET", "/api/auth/me", "Bearer "+cloudTok, nil); rights(a) != "" {
		t.Fatalf("a cloud session's rights: %v", a.body)
	}
}
