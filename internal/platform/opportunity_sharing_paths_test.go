package platform

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	soqlpkg "salescompel/internal/soql"
)

func TestOpportunitySharingHTTPPaths(t *testing.T) {
	f := newWriteFixture(t)
	peer := f.newUser("opp-http-peer", "Standard User")
	setOWD(t, f, "Opportunity", "None")
	hidden := sharedOpportunity(t, f, f.user, "")
	unknown := "006000000000000AAA"
	same := func(what string, call func(string) (int, any)) {
		t.Helper()
		c1, b1 := call(hidden)
		c2, b2 := call(unknown)
		j1, _ := json.Marshal(b1)
		j2, _ := json.Marshal(b2)
		if c1 != c2 || strings.ReplaceAll(string(j1), hidden, "ID") != strings.ReplaceAll(string(j2), unknown, "ID") {
			t.Fatalf("%s differs: %d %s vs %d %s", what, c1, j1, c2, j2)
		}
	}
	for _, method := range []string{"GET", "PATCH", "DELETE"} {
		same(method, func(id string) (int, any) {
			return peer.do(method, "sobjects/Opportunity/"+id, `{"StageName":"Closed Won"}`, false)
		})
	}
	same("Composite read", func(id string) (int, any) {
		return peer.do("POST", "composite", `{"allOrNone":false,"compositeRequest":[{"method":"GET","url":"/services/data/v65.0/sobjects/Opportunity/`+id+`","referenceId":"r"}]}`, false)
	})
	same("Collections retrieve", func(id string) (int, any) {
		return peer.do("GET", "composite/sobjects/Opportunity?ids="+id+"&fields=Name", "", false)
	})
	same("Collections update", func(id string) (int, any) {
		return peer.do("PATCH", "composite/sobjects", `{"allOrNone":false,"records":[{"attributes":{"type":"Opportunity"},"Id":"`+id+`","StageName":"Closed Won"}]}`, false)
	})
	same("Collections delete", func(id string) (int, any) { return peer.do("DELETE", "composite/sobjects?ids="+id, "", false) })
	// Read grants must still refuse mutations, including contact-role writes.
	contact := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "C"})
	manualShare(t, f, "Contact", contact, peer.user, "Read")
	manualShare(t, f, "Opportunity", hidden, peer.user, "Read")
	for _, all := range []string{"false", "true"} {
		code, out := peer.do("PATCH", "composite/sobjects", `{"allOrNone":`+all+`,"records":[{"attributes":{"type":"Opportunity"},"Id":"`+hidden+`","StageName":"Closed Won"}]}`, false)
		if code != 200 || !strings.Contains(opportunityJSON(t, out), "INSUFFICIENT_ACCESS_OR_READONLY") {
			t.Fatal(code, out)
		}
		code, out = peer.do("POST", "composite/sobjects", `{"allOrNone":`+all+`,"records":[{"attributes":{"type":"OpportunityContactRole"},"OpportunityId":"`+hidden+`","ContactId":"`+contact+`"}]}`, false)
		if code != 200 || !strings.Contains(opportunityJSON(t, out), "INSUFFICIENT_ACCESS_OR_READONLY") {
			t.Fatal(code, out)
		}
		code, out = peer.do("POST", "composite", `{"allOrNone":`+all+`,"compositeRequest":[{"method":"POST","url":"/services/data/v65.0/sobjects/OpportunityContactRole","referenceId":"r","body":{"OpportunityId":"`+hidden+`","ContactId":"`+contact+`"}}]}`, false)
		if code != 200 || !strings.Contains(opportunityJSON(t, out), "INSUFFICIENT_ACCESS_OR_READONLY") {
			t.Fatal(code, out)
		}
	}
	if historyCount(f) != 1 {
		t.Fatal("denied mutations wrote history")
	}
}

func TestOpportunitySharingLocatorRefilter(t *testing.T) {
	f := newWriteFixture(t)
	a := sharingUser(t, f, "opp-loc-owner", "Standard User")
	b := sharingUser(t, f, "opp-loc-reader", "Standard User")
	setOWD(t, f, "Opportunity", "None")
	ctx := context.Background()
	if _, e := f.s.pool.Exec(ctx, `INSERT INTO opportunities(tenant_id,id,name,owner_id,stage_name,close_date)
 SELECT $1,'006'||lpad(to_hex(g),12,'0')||'AAA','Loc '||lpad(g::text,4,'0'),$2,'Prospecting','2030-12-31' FROM generate_series(1,250) g`, f.tenant, b); e != nil {
		t.Fatal(e)
	}
	var first, next soqlpkg.Result
	if e := as(t, f, b, func(s *Store, p Principal) error {
		var e error
		first, e = s.recordTx(p).Query(ctx, "SELECT Name FROM Opportunity ORDER BY Name", soqlpkg.Options{BatchSize: 200})
		return e
	}); e != nil {
		t.Fatal(e)
	}
	if first.TotalSize != 250 || len(first.Records) != 200 || first.NextLocator == "" {
		t.Fatal(first)
	}
	if _, e := f.s.pool.Exec(ctx, "UPDATE opportunities SET owner_id=$2 WHERE tenant_id=$1 AND name>'Loc 0240'", f.tenant, a); e != nil {
		t.Fatal(e)
	}
	if e := as(t, f, b, func(s *Store, p Principal) error {
		var e error
		next, e = s.recordTx(p).QueryMore(ctx, first.NextLocator, 200)
		return e
	}); e != nil {
		t.Fatal(e)
	}
	if len(next.Records) != 40 {
		t.Fatalf("kept %d records", len(next.Records))
	}
}

func TestOpportunityViewAllDoesNotImplyAccountRead(t *testing.T) {
	f := newWriteFixture(t)
	viewer := sharingUser(t, f, "opp-viewall", "Standard User")
	setOWD(t, f, "Account", "None")
	setOWD(t, f, "Opportunity", "None")
	set := f.created("PermissionSet", `{"Name":"ViewOpp","Label":"View Opp"}`)
	f.created("ObjectPermissions", `{"ParentId":"`+set+`","SobjectType":"Opportunity","PermissionsRead":true,"PermissionsViewAllRecords":true}`)
	f.created("PermissionSetAssignment", `{"AssigneeId":"`+viewer+`","PermissionSetId":"`+set+`"}`)
	id := sharedOpportunity(t, f, f.user, f.account)
	opportunityVisible(t, f, viewer, id, true)
	r := queryAs(t, f, viewer, "SELECT Id,Account.Name FROM Opportunity WHERE Id = '"+id+"'")
	if r.Records[0]["Account"] != nil {
		t.Fatal("View All implied parent read", r)
	}
	if r = queryAs(t, f, viewer, "SELECT Id FROM Account"); r.TotalSize != 0 {
		t.Fatal(r)
	}
}

// A denied contact-role operation must not even try to lock the parent.
func TestOpportunityContactRoleDenialBeforeParentLock(t *testing.T) {
	f := newWriteFixture(t)
	peer := sharingUser(t, f, "opp-lock-peer", "Standard User")
	setOWD(t, f, "Opportunity", "None")
	setOWD(t, f, "Contact", "None")
	id := sharedOpportunity(t, f, f.user, "")
	c := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "C"})
	cr := mustCreate(t, f, f.user, "OpportunityContactRole", map[string]any{"OpportunityId": id, "ContactId": c})
	share := mustCreate(t, f, f.user, "OpportunityShare", map[string]any{"OpportunityId": id, "UserOrGroupId": peer, "OpportunityAccessLevel": "Read"})
	ctx := context.Background()
	lock, e := f.s.pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer lock.Rollback(ctx)
	if _, e = lock.Exec(ctx, "SELECT id FROM opportunities WHERE tenant_id=$1 AND id=$2 FOR UPDATE", f.tenant, id); e != nil {
		t.Fatal(e)
	}
	for _, contactHidden := range []bool{false, true} {
		if contactHidden {
			if e = updateAs(t, f, f.user, "OpportunityShare", share, map[string]any{"OpportunityAccessLevel": "Edit"}); e != nil {
				t.Fatal(e)
			}
		}
		for _, op := range []string{"create", "update", "delete"} {
			e = tryAs(t, f, peer, func(s *Store, p Principal) error {
				if _, e := s.tx.Exec(ctx, "SET LOCAL lock_timeout='100ms'"); e != nil {
					return e
				}
				r := s.recordTx(p)
				switch op {
				case "create":
					_, e := r.Create(ctx, "OpportunityContactRole", map[string]any{"OpportunityId": id, "ContactId": c})
					return e
				case "update":
					return r.Update(ctx, "OpportunityContactRole", cr, map[string]any{"IsPrimary": true})
				default:
					return r.Delete(ctx, "OpportunityContactRole", cr)
				}
			})
			code := "INSUFFICIENT_ACCESS_OR_READONLY"
			if contactHidden {
				code = "INVALID_CROSS_REFERENCE_KEY"
			}
			wantCode(t, op+" must fail without waiting for parent lock", e, code)
		}
	}
}

func TestOpportunityRuntimeSharingView(t *testing.T) {
	f := newWriteFixture(t)
	setOWD(t, f, "Opportunity", "None")
	id := sharedOpportunity(t, f, f.user, "")
	urls := limitedURLs(t)
	runtime, e := OpenRuntime(context.Background(), StoreConfig{RecordsURL: urls[0], IdentityURL: urls[1]})
	if e != nil {
		t.Fatal(e)
	}
	defer runtime.Close()
	f.h = NewHandler(runtime, "")
	code, out := f.query("SELECT Id,OpportunityAccessLevel FROM OpportunityShare WHERE OpportunityId = '" + id + "'")
	if code != 200 || out.(map[string]any)["totalSize"] != float64(1) {
		t.Fatal(code, out)
	}
	row := out.(map[string]any)["records"].([]any)[0].(map[string]any)
	if row["OpportunityAccessLevel"] != "All" || !strings.HasPrefix(row["Id"].(string), "00t") {
		t.Fatal(row)
	}
	code, out = f.do("DELETE", "sobjects/OpportunityShare/"+row["Id"].(string), "", false)
	wantFailure(t, "owner share is immutable", code, out, 403, "INSUFFICIENT_ACCESS_OR_READONLY")
}
