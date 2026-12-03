package platform

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"salescompel/internal/records"
)

// tokenFor logs user name in and returns a fixture acting with their token.
func tokenFor(t *testing.T, f writeFixture, name string) (string, readFixture) {
	t.Helper()
	ctx := context.Background()
	id := sharingUser(t, f, name, "Standard User")
	u, e := f.s.VerifyLogin(ctx, name+"."+f.tenant+"@example.com", "long-password", f.now)
	if e != nil {
		t.Fatal(e)
	}
	v, e := f.s.IssueTokens(ctx, TokenGrant{ClientID: f.app, User: u, Scope: "api"}, f.now, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	r := f.readFixture
	r.token = v.Access
	return id, r
}

func groupNames(t *testing.T, f writeFixture, role string) []string {
	t.Helper()
	rows, e := f.s.pool.Query(context.Background(), "SELECT name FROM sc_setup.groups WHERE tenant_id=$1 AND related_id=$2", f.tenant, role)
	if e != nil {
		t.Fatal(e)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		rows.Scan(&n)
		out = append(out, n)
	}
	return out
}

// A role's system groups take its name cut to 40 characters (not bytes),
// follow a rename, and memberships naming them go when the role does.
func TestRoleGroupsFollowTheRole(t *testing.T) {
	f := newWriteFixture(t)
	long := strings.Repeat("é", 45)
	role := f.created("UserRole", `{"Name":"`+long+`","DeveloperName":"Accented"}`)
	for _, n := range groupNames(t, f, role) {
		if n != strings.Repeat("é", 40) {
			t.Fatalf("group name %q", n)
		}
	}
	if code, body := f.do("PATCH", "sobjects/UserRole/"+role, `{"Name":"Renamed"}`, false); code != 204 {
		t.Fatal(code, body)
	}
	if got := strings.Join(groupNames(t, f, role), ","); got != "Renamed,Renamed,Renamed" {
		t.Fatalf("after rename: %s", got)
	}
	team := f.created("Group", `{"Name":"Team","DeveloperName":"Team"}`)
	var roleGroup string
	f.s.pool.QueryRow(context.Background(), "SELECT id FROM sc_setup.groups WHERE tenant_id=$1 AND related_id=$2 AND type='Role'", f.tenant, role).Scan(&roleGroup)
	f.created("GroupMember", `{"GroupId":"`+team+`","UserOrGroupId":"`+roleGroup+`"}`)
	if code, body := f.do("DELETE", "sobjects/UserRole/"+role, "", false); code != 204 {
		t.Fatal(code, body)
	}
	var left int
	f.s.pool.QueryRow(context.Background(), "SELECT count(*) FROM sc_setup.group_members WHERE tenant_id=$1 AND user_or_group_id=$2", f.tenant, roleGroup).Scan(&left)
	if left != 0 {
		t.Fatalf("%d memberships name the deleted role's group", left)
	}
}

// D34-01/D34-03: a computed Owner share ID of a hidden record is unknown;
// of a readable one it is refused. Shares to inactive users are refused.
func TestOwnerShareRowsAndInactiveGrantees(t *testing.T) {
	f := newWriteFixture(t)
	_, owner := tokenFor(t, f, "osr-owner")
	_, peer := tokenFor(t, f, "osr-peer")
	setOWD(t, f, "Account", "None")
	code, body := owner.do("POST", "sobjects/Account", `{"Name":"Hidden"}`, false)
	if code != 201 {
		t.Fatal(code, body)
	}
	acct := body.(map[string]any)["id"].(string)
	var share string
	if e := f.s.pool.QueryRow(context.Background(), "SELECT id FROM sc_setup.account_shares WHERE tenant_id=$1 AND account_id=$2 AND row_cause='Owner'", f.tenant, acct).Scan(&share); e != nil {
		t.Fatal(e)
	}
	for _, method := range []string{"PATCH", "DELETE"} {
		if code, _ := peer.do(method, "sobjects/AccountShare/"+share, `{"AccountAccessLevel":"Edit"}`, false); code != 404 {
			t.Errorf("%s of a hidden record's Owner share: %d, want 404", method, code)
		}
		if code, _ := owner.do(method, "sobjects/AccountShare/"+share, `{"AccountAccessLevel":"Edit"}`, false); code != 403 {
			t.Errorf("%s of a readable record's Owner share: %d, want 403", method, code)
		}
	}
	gone := sharingUser(t, f, "osr-gone", "Standard User")
	if code, body := f.do("PATCH", "sobjects/User/"+gone, `{"IsActive":false}`, false); code != 204 {
		t.Fatal(code, body)
	}
	code, body = owner.do("POST", "sobjects/AccountShare", `{"AccountId":"`+acct+`","UserOrGroupId":"`+gone+`","AccountAccessLevel":"Read","OpportunityAccessLevel":"None"}`, false)
	if code != 400 || !strings.Contains(fmt.Sprint(body), "INACTIVE_OWNER_OR_USER") {
		t.Fatalf("share to an inactive user: %d %v", code, body)
	}
}

// A user created while another transaction is rebuilding the same tenant's
// closure waits for it instead of failing on duplicate closure rows.
func TestRebuildSharingSerializes(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	tx, e := f.s.pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", f.tenant)
	if e = records.RebuildSharing(ctx, tx, f.tenant); e != nil {
		t.Fatal(e)
	}
	done := make(chan error, 1)
	go func() {
		_, e := f.s.CreateUserWithProfile(ctx, f.tenant, "race."+f.tenant+"@example.com", "long-password", "Standard User")
		done <- e
	}()
	select {
	case e := <-done:
		t.Fatalf("user creation didn't wait for the open rebuild: %v", e)
	case <-time.After(300 * time.Millisecond):
	}
	if e = tx.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	if e = <-done; e != nil {
		t.Fatalf("user creation after the rebuild: %v", e)
	}
}
