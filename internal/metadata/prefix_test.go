package metadata_test

import (
	. "salescompel/internal/metadata"
	"testing"
)

func TestSeededPrefixesMatchSalesforce(t *testing.T) {
	all := [][]Object{StandardObjects(), SetupObjects(), CampaignObjects(), OpportunityObjects(), ProductObjects(), LeadObjects(), QuoteObjects(), FileObjects()}
	seen := map[string]bool{}
	for _, list := range all {
		for _, o := range list {
			want, ok := SalesforcePrefixes[o.Name]
			if !ok {
				t.Errorf("%s has no entry in SalesforcePrefixes", o.Name)
			} else if o.Prefix != want {
				t.Errorf("%s prefix %q, Salesforce %q", o.Name, o.Prefix, want)
			}
			seen[o.Name] = true
		}
	}
	for name := range SalesforcePrefixes {
		if !seen[name] {
			t.Errorf("SalesforcePrefixes[%s] has no seeded object", name)
		}
	}
}

func TestAdoptPrefix(t *testing.T) {
	p := catalogPool(t)
	ctx := t.Context()
	const tenant = "adopt"
	seed(t, p, tenant)
	mk := func(name string) Object {
		o, e := CreateObject(ctx, p, tenant, ObjectInput{Name: name, Label: name, PluralLabel: name + "s"})
		if e != nil {
			t.Fatal(e)
		}
		return o
	}
	a, _, c, d := mk("A__c"), mk("B__c"), mk("C__c"), mk("D__c")
	if a.Prefix != "a00" {
		t.Fatalf("first prefix %s", a.Prefix)
	}
	adopt := func(object, prefix string) (bool, string) {
		var ok bool
		var why string
		tx, e := p.Begin(ctx)
		if e != nil {
			t.Fatal(e)
		}
		defer tx.Rollback(ctx)
		if _, e = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(739102)"); e != nil {
			t.Fatal(e)
		}
		if ok, why, e = AdoptPrefix(ctx, tx, tenant, object, prefix); e != nil {
			t.Fatal(e)
		}
		if e = tx.Commit(ctx); e != nil {
			t.Fatal(e)
		}
		return ok, why
	}
	if ok, why := adopt("A__c", "a0X"); !ok || why != "" {
		t.Fatalf("adopt: %v %q", ok, why)
	}
	var snap Snapshot
	if e := func() error {
		tx, e := p.Begin(ctx)
		if e != nil {
			return e
		}
		defer tx.Rollback(ctx)
		snap, e = Load(ctx, tx, tenant)
		return e
	}(); e != nil {
		t.Fatal(e)
	}
	if o, ok := snap.ObjectByPrefix("a0X"); !ok || o.Name != "A__c" {
		t.Fatalf("ObjectByPrefix: %v %v", o.Name, ok)
	}
	if ok, why := adopt("B__c", "a0X"); ok || why != "prefix-taken" {
		t.Fatalf("taken: %v %q", ok, why)
	}
	// One live row, then one row in the recycle bin.
	if _, e := p.Exec(ctx, "INSERT INTO "+c.TableSQL()+"(tenant_id,id,name) VALUES($1,'a0Y000000000001AAA','x')", tenant); e != nil {
		t.Fatal(e)
	}
	if ok, why := adopt("C__c", "a0Z"); ok || why != "object-has-records" {
		t.Fatalf("live rows: %v %q", ok, why)
	}
	if _, e := p.Exec(ctx, "INSERT INTO "+BinTableSQL(d)+"(tenant_id,id,name,deleted_date,deleted_by_id,delete_root) VALUES($1,'a0Y000000000002AAA','x',now(),'005000000000001AAA','a0Y000000000002AAA')", tenant); e != nil {
		t.Fatal(e)
	}
	if ok, why := adopt("D__c", "a0Z"); ok || why != "object-has-records" {
		t.Fatalf("bin rows: %v %q", ok, why)
	}
	if ok, why := adopt("Account", "a0Z"); ok || why != "object-not-custom" {
		t.Fatalf("standard: %v %q", ok, why)
	}
	for _, bad := range []string{"a0", "a-1", "001", "a0XY"} {
		if ok, why := adopt("B__c", bad); ok || why != "prefix-invalid" {
			t.Fatalf("%q: %v %q", bad, ok, why)
		}
	}
}

func TestCreateObjectSkipsAdoptedPrefix(t *testing.T) {
	p := catalogPool(t)
	ctx := t.Context()
	const tenant = "skip"
	seed(t, p, tenant)
	a, e := CreateObject(ctx, p, tenant, ObjectInput{Name: "A__c", Label: "A", PluralLabel: "As"})
	if e != nil {
		t.Fatal(e)
	}
	b, e := CreateObject(ctx, p, tenant, ObjectInput{Name: "B__c", Label: "B", PluralLabel: "Bs"})
	if e != nil {
		t.Fatal(e)
	}
	if a.Prefix != "a00" || b.Prefix != "a01" {
		t.Fatalf("%s %s", a.Prefix, b.Prefix)
	}
	// Adopt the prefix the next allocation would have produced (a02), then
	// leave a gap by adopting a far prefix on A.
	tx, e := p.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	if ok, why, e := AdoptPrefix(ctx, tx, tenant, "B__c", "a02"); e != nil || !ok {
		t.Fatalf("%v %q %v", ok, why, e)
	}
	if ok, why, e := AdoptPrefix(ctx, tx, tenant, "A__c", "a0X"); e != nil || !ok {
		t.Fatalf("%v %q %v", ok, why, e)
	}
	if e = tx.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	seen := map[string]bool{"a02": true, "a0X": true}
	for _, n := range []string{"C__c", "D__c"} {
		o, e := CreateObject(ctx, p, tenant, ObjectInput{Name: n, Label: n, PluralLabel: n + "s"})
		if e != nil {
			t.Fatal(e)
		}
		if seen[o.Prefix] {
			t.Fatalf("%s reused %s", n, o.Prefix)
		}
		seen[o.Prefix] = true
	}
}
