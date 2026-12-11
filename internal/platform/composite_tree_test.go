package platform

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"salescompel/internal/policy"
)

func treeAccount(ref string, children ...treeChild) treeNode {
	return treeNode{Type: "Account", RefID: ref, Fields: map[string]any{"Name": "Tree account"}, Children: children}
}

func treeContact(ref string) treeNode {
	return treeNode{Type: "Contact", RefID: ref, Fields: map[string]any{"LastName": "Tree contact"}}
}

func treeChildren(rel string, nodes ...treeNode) treeChild {
	return treeChild{Relationship: rel, Nodes: nodes}
}

func runTreeTest(t *testing.T, s *Store, p Principal, status int, nodes ...treeNode) []treeResult {
	t.Helper()
	out, code, err := s.CompositeTree(context.Background(), p, "Account", nodes, "v65.0")
	if err != nil || code != status || out.HasErrors != (status == 400) {
		t.Fatalf("status %d, response %+v, error %v", code, out, err)
	}
	return out.Results
}

func TestTreeNestedCreates(t *testing.T) {
	s := testStore(t)
	p, _ := principals(t, s)
	opp := treeNode{Type: "Opportunity", RefID: "o1", Fields: map[string]any{"Name": "Tree opp", "StageName": "Prospecting", "CloseDate": "2027-01-01"}}
	rows := runTreeTest(t, s, p, 201, treeAccount("a1", treeChildren("Contacts", treeContact("c1"))), treeAccount("a2", treeChildren("Contacts", treeContact("c2")), treeChildren("Opportunities", opp)))
	ids := []string{"a1", "a2", "c1", "c2", "o1"}
	if len(rows) != len(ids) {
		t.Fatal(rows)
	}
	for i, r := range rows {
		if r.ReferenceID != ids[i] || r.ID == "" || len(r.Errors) != 0 {
			t.Fatal(r)
		}
	}
	for i, c := range []struct {
		object string
		parent int
	}{{"Contact", 0}, {"Contact", 1}, {"Opportunity", 1}} {
		row, err := s.Read(context.Background(), p, c.object, rows[i+2].ID)
		if err != nil || row["AccountId"] != rows[c.parent].ID {
			t.Fatal(row, err)
		}
	}
}

func treeAssertFailure(t *testing.T, rows []treeResult, ref, code string, fields ...string) {
	t.Helper()
	if len(rows) != 1 || rows[0].ReferenceID != ref || rows[0].ID != "" || len(rows[0].Errors) != 1 {
		t.Fatal(rows)
	}
	e := rows[0].Errors[0]
	if e.StatusCode != code || e.Message == "" || e.Fields == nil || !slices.Equal(e.Fields, fields) {
		t.Fatal(e)
	}
}

func treeAssertRollback(t *testing.T, s *Store, p Principal) {
	t.Helper()
	if countNamed(t, s, p, "Tree account") != 0 || soqlQuery(t, s, p, "SELECT COUNT() FROM Contact WHERE LastName = 'Tree contact'").TotalSize != 0 {
		t.Fatal("tree rows survived rollback")
	}
}

func TestTreeFailureWritesNothing(t *testing.T) {
	s := testStore(t)
	p, _ := principals(t, s)
	bad := treeContact("c3")
	delete(bad.Fields, "LastName")
	rows := runTreeTest(t, s, p, 400, treeAccount("a1", treeChildren("Contacts", treeContact("c1"))), treeAccount("a2", treeChildren("Contacts", treeContact("c2"))), treeAccount("a3", treeChildren("Contacts", bad)))
	treeAssertFailure(t, rows, "c3", "REQUIRED_FIELD_MISSING", "LastName")
	treeAssertRollback(t, s, p)
}

func TestTreeLiteralValues(t *testing.T) {
	s := testStore(t)
	p, _ := principals(t, s)
	a := treeAccount("a1")
	a.Fields["Description"] = "@{a1.id}"
	r := runTreeTest(t, s, p, 201, a)
	row, err := s.Read(context.Background(), p, "Account", r[0].ID)
	if err != nil || row["Description"] != "@{a1.id}" {
		t.Fatal(row, err)
	}
}

func TestTreeLinkWins(t *testing.T) {
	s := testStore(t)
	p, _ := principals(t, s)
	c := treeContact("c1")
	other, err := s.Create(context.Background(), p, "Account", map[string]any{"Name": "Other"})
	if err != nil {
		t.Fatal(err)
	}
	c.Fields["AccountId"] = other
	r := runTreeTest(t, s, p, 201, treeAccount("a1", treeChildren("Contacts", c)))
	row, err := s.Read(context.Background(), p, "Contact", r[1].ID)
	if err != nil || row["AccountId"] != r[0].ID {
		t.Fatal(row, err)
	}
}

func treeChildAccess(t *testing.T, create bool, code string, fields ...string) {
	t.Helper()
	s := testStore(t)
	admin, _ := principals(t, s)
	p := admin
	p.Location = time.UTC
	p.Perms = policy.Union(policy.PermissionSet{
		System:  policy.SystemPerms{APIEnabled: true},
		Objects: map[string]policy.ObjectAccess{"Account": {Read: true, Create: true}, "Contact": {Read: true, Create: create}},
		Fields: map[string]policy.FieldAccess{
			"Account.Name":      {Read: true, Edit: true},
			"Contact.LastName":  {Read: true, Edit: true},
			"Contact.AccountId": {Read: true},
		},
	})
	rows := runTreeTest(t, s, p, 400, treeAccount("a1", treeChildren("Contacts", treeContact("c1"))))
	treeAssertFailure(t, rows, "c1", code, fields...)
	treeAssertRollback(t, s, admin)
}

func TestTreeChildFieldAccess(t *testing.T) {
	treeChildAccess(t, true, "INVALID_FIELD_FOR_INSERT_UPDATE", "AccountId")
}

func TestTreeChildObjectAccess(t *testing.T) {
	treeChildAccess(t, false, "INSUFFICIENT_ACCESS_OR_READONLY")
}

func TestTree200Records(t *testing.T) {
	s := testStore(t)
	p, _ := principals(t, s)
	var roots []treeNode
	for i := range 200 {
		roots = append(roots, treeAccount(fmt.Sprintf("a%d", i)))
	}
	if r := runTreeTest(t, s, p, 201, roots...); len(r) != 200 || countNamed(t, s, p, "Tree account") != 200 {
		t.Fatal(len(r))
	}
}

func TestTreeCountsOnce(t *testing.T) {
	f := newReadFixture(t)
	usage := func() int64 {
		var n int64
		f.sqlScan(&n, "SELECT coalesce(sum(requests),0) FROM sc_setup.api_usage WHERE tenant_id=$1", f.tenant)
		return n
	}
	before := usage()
	code, body := f.do("POST", "composite/tree/Account", `{"records":[{"attributes":{"type":"Account","referenceId":"a1"},"Name":"A"},{"attributes":{"type":"Account","referenceId":"a2"},"Name":"B"}]}`, false)
	if after := usage(); code != 201 || after-before != 1 {
		t.Fatalf("status %d, usage delta %d, body %v", code, after-before, body)
	}
}
