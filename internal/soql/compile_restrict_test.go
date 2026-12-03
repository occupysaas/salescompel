package soql

import (
	"reflect"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
	"strings"
	"testing"
)

func TestCompileRestrictIDs(t *testing.T) {
	o := cObj("Account", "001", cField("Id", fieldtype.Id))
	for _, ids := range [][]string{nil, {}, {"001secret"}} {
		b := &Bound{Object: o, Columns: []BoundColumn{{Key: "Id", Field: o.Fields[0]}}, RestrictIDs: ids}
		p, e := Compile(b)
		if e != nil {
			t.Fatal(e)
		}
		if strings.Contains(p.Stmt.SQL, "id = ANY(") != (ids != nil) {
			t.Fatal(p.Stmt.SQL)
		}
		if ids != nil {
			found := false
			for _, arg := range p.Stmt.Args {
				found = found || reflect.DeepEqual(arg, ids)
			}
			if !found {
				t.Fatal(p.Stmt.Args)
			}
		}
	}
}

func TestCompileRestrictIDsSubqueries(t *testing.T) {
	id := cField("Id", fieldtype.Id)
	parent := cObj("Account", "001", id)
	ref := cField("AccountId", fieldtype.Lookup)
	childObj := cObj("Contact", "003", id, ref)
	child := &Bound{Object: childObj, Columns: []BoundColumn{{Key: "Id", Field: id}}}
	root := &Bound{Object: parent, Columns: []BoundColumn{{Key: "Id", Field: id}}, RestrictIDs: []string{"001secret"},
		Where:    &BoundIn{Left: BoundValue{Field: id}, Semi: &Bound{Object: childObj, Columns: []BoundColumn{{Key: "AccountId", Field: ref}}}},
		Children: []BoundChild{{Key: "Contacts", Relationship: metadata.ChildRelationship{Field: "AccountId"}, Query: child}}}
	plan, e := Compile(root)
	if e != nil {
		t.Fatal(e)
	}
	if strings.Count(plan.Stmt.SQL, "id = ANY(") != 1 || !strings.Contains(plan.Stmt.SQL, "r.id = ANY(") {
		t.Fatal(plan.Stmt.SQL)
	}
	subStart := strings.Index(plan.Stmt.SQL, " IN (SELECT ")
	if subStart < 0 {
		t.Fatal(plan.Stmt.SQL)
	}
	subEnd := strings.Index(plan.Stmt.SQL[subStart:], ")") + subStart
	if strings.Contains(plan.Stmt.SQL[subStart:subEnd], "id = ANY(") {
		t.Fatal(plan.Stmt.SQL)
	}
	cp, e := CompileChild(root.Children[0], []string{"001parent"})
	if e != nil {
		t.Fatal(e)
	}
	if strings.Contains(cp.SQL, "r.id = ANY(") {
		t.Fatal(cp.SQL)
	}
	for _, arg := range cp.Args {
		if reflect.DeepEqual(arg, root.RestrictIDs) {
			t.Fatal("root restriction leaked to child", cp.Args)
		}
	}
}
