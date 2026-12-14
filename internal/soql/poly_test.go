package soql

import (
	"strings"
	"testing"

	"salescompel/internal/policy"
)

func TestPolyJoinOneBranchPerReadableTarget(t *testing.T) {
	f := newBindFixture()
	b, err := f.bind("SELECT Who.Name, Who.Type FROM Task", f.admin)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Compile(b)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(p.Stmt.SQL, " UNION ALL ") != 1 || strings.Count(p.Stmt.SQL, " LEFT JOIN ") != 1 {
		t.Fatal(p.Stmt.SQL)
	}
	for _, name := range []string{"Contact", "Lead"} {
		o, err := f.snap.Object(name)
		if err != nil || strings.Count(p.Stmt.SQL, o.TableSQL()) != 1 {
			t.Fatal(name, p.Stmt.SQL)
		}
	}
	// Drop object read on Lead. Inspect the derived source alone since root
	// sharing can independently consult the same target tables.
	via := b.Columns[0].Path[0].Via
	for _, readContact := range []bool{true, false} {
		principal := *b.Access
		principal.Perms = policy.Union(policy.PermissionSet{Objects: map[string]policy.ObjectAccess{"Contact": {Read: readContact, ViewAll: readContact}}})
		c := compiler{access: &principal}
		sql := c.polySource(via, "r.tenant_id", "r.who_id")
		contact, _ := f.snap.Object("Contact")
		lead, _ := f.snap.Object("Lead")
		if strings.Contains(sql, lead.TableSQL()) || strings.Contains(sql, contact.TableSQL()) != readContact || strings.Contains(sql, "WHERE FALSE") == readContact {
			t.Fatal(sql)
		}
	}

}

func TestPolyUnknownFieldInvalid(t *testing.T) {
	f := newBindFixture()
	wantCode(t, mustBind(t, f, "SELECT What.StageName FROM Task", f.admin), "INVALID_FIELD")
}

func TestPolyTwoHopsInvalid(t *testing.T) {
	f := newBindFixture()
	wantCode(t, mustBind(t, f, "SELECT What.Owner.Name FROM Task", f.admin), "INVALID_FIELD")
}

func TestNonPolyLookupUnchanged(t *testing.T) {
	f := newBindFixture()
	b, err := f.bind("SELECT Owner.Name FROM Task", f.admin)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Compile(b)
	if err != nil {
		t.Fatal(err)
	}
	if p.Stmt.SQL != `SELECT p1."name",p1.id FROM "public"."tasks" r LEFT JOIN "sc_setup"."users" p1 ON p1.tenant_id = r.tenant_id AND p1.id = r."owner_id" WHERE r.tenant_id=$1 ORDER BY r.id LIMIT $2` {
		t.Fatal(p.Stmt.SQL)
	}
}
