package validation

import (
	"strings"
	"testing"

	"salescompel/internal/formula"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

// Rules run only for a principal of their catalog's tenant; otherwise a
// global, VLOOKUP or CURRENCYRATE could read rows that are not its own.
// A rule that reads none of them is refused as well.
func TestEnforceTenantMismatch(t *testing.T) {
	tx, s := ruleDB(t)
	for _, o := range metadata.StandardObjects() {
		if o.Name == "User" {
			s.Objects = append(s.Objects, o)
		}
	}
	role := func(name string) {
		t.Helper()
		if _, err := tx.Exec(t.Context(), "SET LOCAL ROLE "+name); err != nil {
			t.Fatal(err)
		}
	}
	rows := []formula.WriteRow{{IsNew: true, New: map[string]any{}}}
	check := func(label string) {
		t.Helper()
		// Rules run as the records role, which may use the formula types.
		role("salescompel_records")
		p := policy.Principal{Tenant: s.Tenant, User: "005000000000001AAA", Catalog: s}
		failures, err := Enforce(t.Context(), tx, p, "Account", rows)
		if err != nil || len(failures) != 1 || failures[0] != nil {
			t.Fatal(label, failures, err)
		}
		for _, tenant := range []string{s.Tenant + "-other", ""} {
			p.Tenant = tenant
			if _, err := Enforce(t.Context(), tx, p, "Account", rows); err == nil || !strings.Contains(err.Error(), "differs from its catalog's") {
				t.Fatalf("%s, tenant %q: %v", label, tenant, err)
			}
		}
		role("salescompel_owner")
	}
	r := sample()
	r.Name, r.Formula = "Plain", `Name = "never"`
	saveRule(t, tx, s, r)
	check("a rule without globals")
	r.Name, r.Formula = "Global", `$User.Id = "never"`
	saveRule(t, tx, s, r)
	check("with a $User rule")
}
