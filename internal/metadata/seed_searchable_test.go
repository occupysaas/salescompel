package metadata_test

import (
	"context"
	"os"
	. "salescompel/internal/metadata"
	"testing"
)

func TestSearchableFlag(t *testing.T) {
	for _, o := range StandardObjects() {
		want := o.Name == "Account" || o.Name == "Contact" || o.Name == "Opportunity" || o.Name == "Lead" || o.Name == "Product2" || o.Name == "Pricebook2" || o.Name == "Campaign" || o.Name == "Quote" || o.Name == "Task" || o.Name == "Event" || o.Name == "Note"
		if o.Searchable != want {
			t.Errorf("seed %s searchable=%v, want %v", o.Name, o.Searchable, want)
		}
	}
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	ctx := context.Background()
	p := catalogPool(t)
	if _, e := p.Exec(ctx, "INSERT INTO tenants VALUES('searchable')"); e != nil {
		t.Fatal(e)
	}
	tx, e := p.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	if _, e = SeedTenant(ctx, tx, "searchable"); e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	o, e := CreateObject(ctx, p, "searchable", ObjectInput{Name: "Searchable__c", Label: "Searchable", PluralLabel: "Searchables"})
	if e != nil {
		t.Fatal(e)
	}
	if !o.Searchable {
		t.Error("created custom object is not searchable")
	}
	tx, e = p.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	s, e := Load(ctx, tx, "searchable")
	if e != nil {
		t.Fatal(e)
	}
	for _, o := range s.Objects {
		want := !o.Standard || o.Name == "Account" || o.Name == "Contact" || o.Name == "Opportunity" || o.Name == "Lead" || o.Name == "Product2" || o.Name == "Pricebook2" || o.Name == "Campaign" || o.Name == "Quote" || o.Name == "Task" || o.Name == "Event" || o.Name == "Note"
		if o.Searchable != want {
			t.Errorf("loaded %s searchable=%v, want %v", o.Name, o.Searchable, want)
		}
	}
}
