package platform

import (
	"fmt"
	"net/url"
	"testing"
)

const accountCycle = "An account can't be its own parent or the child of an account below it in the hierarchy"

func ruleAccount(t *testing.T, f writeFixture, name, parent string) string {
	t.Helper()
	d := map[string]any{"Name": name}
	if parent != "" {
		d["ParentId"] = parent
	}
	return mustCreate(t, f, f.user, "Account", d)
}

// An account can't be its own parent or sit under one of its descendants
// (D57-03); the hierarchy has no depth limit (D57-02).
func TestAccountHierarchyRules(t *testing.T) {
	f := newWriteFixture(t)
	root := ruleAccount(t, f, "Root", "")
	child := ruleAccount(t, f, "Child", root)
	grandchild := ruleAccount(t, f, "Grandchild", child)
	for _, p := range []string{root, child, grandchild} {
		err := updateAs(t, f, f.user, "Account", root, map[string]any{"ParentId": p})
		wantProblem(t, "cycle "+p, err, "CIRCULAR_DEPENDENCY", accountCycle, "ParentId")
	}
	tail := grandchild
	for i := range 6 {
		tail = ruleAccount(t, f, fmt.Sprintf("Level %d", i+4), tail)
	}
	if got := storedText(t, f, `WITH RECURSIVE up(id,depth) AS (SELECT $2::varchar,1 UNION ALL SELECT a.parent_id,u.depth+1 FROM up u JOIN accounts a ON a.tenant_id=$1 AND a.id=u.id WHERE a.parent_id IS NOT NULL)
 SELECT max(depth)::text FROM up`, tail); got != "9" {
		t.Fatalf("depth %s", got)
	}
	// A reparent that keeps the tree acyclic is accepted, and so is clearing.
	other := ruleAccount(t, f, "Other", "")
	mustChange(t, f, "Account", child, map[string]any{"ParentId": other})
	mustChange(t, f, "Account", child, map[string]any{"ParentId": nil})
	_, err := createAs(t, f, f.user, "Account", map[string]any{"Name": "Orphan", "ParentId": "001000000000000AAA"})
	if !isAPICode(err, "INVALID_CROSS_REFERENCE_KEY") && !isAPICode(err, "INSUFFICIENT_ACCESS_ON_CROSS_REFERENCE_ENTITY") {
		t.Fatalf("missing parent: %v", err)
	}
}

// Deleting a parent clears its children's ParentId; undelete sets it back
// unless that would now close a cycle.
func TestAccountHierarchyDeleteAndUndelete(t *testing.T) {
	f := newWriteFixture(t)
	parent := ruleAccount(t, f, "Parent", "")
	child := ruleAccount(t, f, "Child", parent)
	parentOf := func(id string) string {
		return storedText(t, f, "SELECT coalesce(parent_id,'') FROM accounts WHERE tenant_id=$1 AND id=$2", id)
	}
	undelete := func(id string) {
		t.Helper()
		code, body := f.do("POST", "candidate/recyclebin/undelete", fmt.Sprintf(`{"ids":["%s"]}`, id), false)
		res, _ := body.(map[string]any)["results"].([]any)
		if code != 200 || len(res) != 1 || res[0].(map[string]any)["success"] != true {
			t.Fatal(code, body)
		}
	}
	if err := deleteAs(t, f, f.user, "Account", parent); err != nil {
		t.Fatal(err)
	}
	if got := parentOf(child); got != "" {
		t.Fatalf("child kept parent %s", got)
	}
	undelete(parent)
	if got := parentOf(child); got != parent {
		t.Fatalf("restored parent %q, want %s", got, parent)
	}
	// While the parent is in the bin it becomes its child's child: the
	// restore must not close the cycle.
	if err := deleteAs(t, f, f.user, "Account", child); err != nil {
		t.Fatal(err)
	}
	mustChange(t, f, "Account", parent, map[string]any{"ParentId": nil})
	undelete(child)
	if got := parentOf(child); got != parent {
		t.Fatalf("child restored under %q", got)
	}
	if err := deleteAs(t, f, f.user, "Account", parent); err != nil {
		t.Fatal(err)
	}
	holder := ruleAccount(t, f, "Holder", child)
	undelete(parent)
	if got := parentOf(child); got != parent {
		t.Fatalf("link not restored: %q", got)
	}
	if err := deleteAs(t, f, f.user, "Account", parent); err != nil {
		t.Fatal(err)
	}
	// parent is binned with child's link saved; move parent's old place so
	// that restoring the link would loop: child -> parent -> holder -> child.
	if _, err := f.s.pool.Exec(t.Context(), "UPDATE sc_bin.accounts SET parent_id=$3 WHERE tenant_id=$1 AND id=$2", f.tenant, parent, holder); err != nil {
		t.Fatal(err)
	}
	undelete(parent)
	var cyclic bool
	if err := f.s.pool.QueryRow(t.Context(), `WITH RECURSIVE up(id,depth) AS (SELECT $2::varchar,1 UNION ALL SELECT a.parent_id,u.depth+1 FROM up u JOIN accounts a ON a.tenant_id=$1 AND a.id=u.id WHERE a.parent_id IS NOT NULL AND u.depth<10)
 SELECT max(depth)>=10 FROM up`, f.tenant, child).Scan(&cyclic); err != nil || cyclic {
		t.Fatalf("restore closed a cycle: %v %v", cyclic, err)
	}
}

// Parent paths, ParentId filters and the ChildAccounts subquery (S57-03).
func TestAccountHierarchyQueries(t *testing.T) {
	f := newWriteFixture(t)
	parent := ruleAccount(t, f, "Hierarchy Parent", "")
	top := ruleAccount(t, f, "Hierarchy Top", "")
	mustChange(t, f, "Account", parent, map[string]any{"ParentId": top})
	for _, name := range []string{"Hierarchy B", "Hierarchy A"} {
		ruleAccount(t, f, name, parent)
	}
	query := func(soql string) []any {
		t.Helper()
		code, body := f.do("GET", "query?q="+url.QueryEscape(soql), "", false)
		if code != 200 {
			t.Fatal(code, body)
		}
		return body.(map[string]any)["records"].([]any)
	}
	rows := query("SELECT Name, Parent.Name, Parent.Parent.Name FROM Account WHERE ParentId = '" + parent + "' ORDER BY Name")
	if len(rows) != 2 {
		t.Fatal(rows)
	}
	first := rows[0].(map[string]any)
	up := first["Parent"].(map[string]any)
	if first["Name"] != "Hierarchy A" || up["Name"] != "Hierarchy Parent" || up["Parent"].(map[string]any)["Name"] != "Hierarchy Top" {
		t.Fatal(first)
	}
	rows = query("SELECT Name FROM Account WHERE Parent.Name = 'Hierarchy Top'")
	if len(rows) != 1 || rows[0].(map[string]any)["Name"] != "Hierarchy Parent" {
		t.Fatal(rows)
	}
	rows = query("SELECT Name, (SELECT Name FROM ChildAccounts ORDER BY Name) FROM Account WHERE Id = '" + parent + "'")
	children := rows[0].(map[string]any)["ChildAccounts"].(map[string]any)["records"].([]any)
	if len(children) != 2 || children[0].(map[string]any)["Name"] != "Hierarchy A" || children[1].(map[string]any)["Name"] != "Hierarchy B" {
		t.Fatal(children)
	}
	rows = query("SELECT Name FROM Account WHERE ParentId = null AND Name LIKE 'Hierarchy%'")
	if len(rows) != 1 || rows[0].(map[string]any)["Name"] != "Hierarchy Top" {
		t.Fatal(rows)
	}
	code, body := f.do("GET", "sobjects/Account/describe", "", false)
	if code != 200 {
		t.Fatal(code, body)
	}
	d := body.(map[string]any)
	var field, child bool
	for _, x := range d["fields"].([]any) {
		m := x.(map[string]any)
		if m["name"] == "ParentId" {
			field = m["type"] == "reference" && m["relationshipName"] == "Parent" && m["label"] == "Parent Account ID" && m["nillable"] == true && fmt.Sprint(m["referenceTo"]) == "[Account]"
		}
	}
	for _, x := range d["childRelationships"].([]any) {
		m := x.(map[string]any)
		child = child || m["relationshipName"] == "ChildAccounts" && m["childSObject"] == "Account" && m["field"] == "ParentId" && m["cascadeDelete"] == false
	}
	if !field || !child {
		t.Fatalf("describe field %v child relationship %v", field, child)
	}
}
