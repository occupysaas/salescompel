package soql

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

// A formula field that reads $User binds the running user of the query, and
// reads null for a principal without a user or of another tenant than the
// catalog's (Plan 64).
func TestFormulaFieldBindsRunningUser(t *testing.T) {
	f := newBindFixture()
	who := bField("Who__c", fieldtype.Text)
	who.Column, who.Calculated = "who__c", true
	who.Formula = &metadata.FormulaSpec{Source: `"by " & $User.Id & " in " & $Organization.Name`}
	for i := range f.snap.Objects {
		if f.snap.Objects[i].Name == "Item__c" {
			f.snap.Objects[i].Fields = append(f.snap.Objects[i].Fields, who)
		}
	}
	const user = "005000000000001AAA"
	compile := func(tenant, id string) Statement {
		t.Helper()
		p := f.admin
		p.Tenant, p.User = tenant, id
		// A literal in the same statement checks that the arguments still
		// line up when a formula's own arguments are dropped: one left
		// behind would have no placeholder.
		b, err := f.bind("SELECT Who__c FROM Item__c WHERE Txt__c = 'after'", p)
		if err != nil {
			t.Fatal(err)
		}
		plan, err := Compile(b)
		if err != nil {
			t.Fatal(err)
		}
		s := plan.Stmt
		highest := 0
		for _, m := range placeholder.FindAllStringSubmatch(s.SQL, -1) {
			n, _ := strconv.Atoi(m[1])
			highest = max(highest, n)
		}
		if highest != len(s.Args) || !slices.Contains(s.Args, any("after")) {
			t.Fatalf("%s/%s: placeholders up to $%d for %d arguments %v: %s", tenant, id, highest, len(s.Args), s.Args, s.SQL)
		}
		return s
	}
	s := compile("t1", user)
	if !slices.Contains(s.Args, any(user)) || !slices.Contains(s.Args, any("t1")) || !strings.Contains(s.SQL, `"sc_setup"."users" u WHERE u.tenant_id=`) {
		t.Fatalf("same tenant: %s %v", s.SQL, s.Args)
	}
	// A principal of another tenant, of no tenant, or with no user: the
	// formula reads null and reads no user row.
	for _, tc := range [][2]string{{"t2", user}, {"", user}, {"t1", ""}} {
		s := compile(tc[0], tc[1])
		if slices.Contains(s.Args, any(user)) || strings.Contains(s.SQL, `"sc_setup"."users"`) {
			t.Fatalf("%v: %s %v", tc, s.SQL, s.Args)
		}
	}
}

var placeholder = regexp.MustCompile(`\$([0-9]+)`)
