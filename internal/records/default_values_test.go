package records

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"salescompel/internal/contract"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

// defaultValuesAs runs the defaultValues read as p in its own transaction.
func (b *binDB) defaultValuesAs(p Principal, object string, at time.Time) (map[string]any, error) {
	b.t.Helper()
	var out map[string]any
	err := b.attempt(func(db database) error {
		var e error
		out, e = defaultValues(WithRequestTime(b.ctx, at), db, p, object)
		return e
	})
	return out, err
}

// TestDefaultValuesRead: the defaultValues read gives each readable field's
// default in the shape a record read gives it, leaves out a field the
// caller can't read and one whose formula fails, and writes nothing.
func TestDefaultValuesRead(t *testing.T) {
	b := defaultFixture(t,
		textDefault("T__c", 20, `"x"&"y"`),
		textDefault("Hid__c", 20, `"h"`),
		withFormula(metadata.FieldInput{Name: "Third__c", Type: "Number", Precision: 18, Scale: 2}, "1/3"),
		withFormula(metadata.FieldInput{Name: "Bad__c", Type: "Number", Precision: 18, Scale: 2}, "1/0"),
		withFormula(metadata.FieldInput{Name: "At__c", Type: "DateTime"}, "NOW()"),
		withFormula(metadata.FieldInput{Name: "Day__c", Type: "Date"}, "DATE(2026,2,3)"))
	t0 := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	got, err := b.defaultValuesAs(b.p, dvObject, t0)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"T__c": "xy", "Hid__c": "h", "Third__c": json.Number("0.33"),
		"At__c": fieldtype.FormatDateTime(t0), "Day__c": "2026-02-03"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("administrator: %#v, want %#v", got, want)
	}
	limited := limitedPrincipal(b.p, map[string]policy.ObjectAccess{dvObject: {Read: true, Create: true}},
		map[string]policy.FieldAccess{dvObject + ".T__c": {Read: true}})
	got, err = b.defaultValuesAs(limited, dvObject, t0)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, map[string]any{"T__c": "xy"}) {
		t.Fatalf("limited: %#v", got)
	}
	if n := b.count("SELECT count(*) FROM " + b.object(dvObject).TableSQL() + " WHERE tenant_id=$1"); n != 0 {
		t.Fatalf("%d rows written", n)
	}
}

// TestDefaultValuesAccess: an object the caller can't read is unknown, one
// it can't create is refused, and an object without defaults gives none.
func TestDefaultValuesAccess(t *testing.T) {
	b := defaultFixture(t, textDefault("T__c", 20, `"x"`))
	t0 := time.Now()
	var api *contract.APIError
	for name, c := range map[string]struct {
		p      Principal
		object string
		status int
	}{
		"unknown":    {b.p, "Nope__c", 404},
		"unreadable": {limitedPrincipal(b.p, nil, nil), dvObject, 404},
		"read only":  {limitedPrincipal(b.p, map[string]policy.ObjectAccess{dvObject: {Read: true}}, nil), dvObject, 403},
	} {
		if _, err := b.defaultValuesAs(c.p, c.object, t0); !errors.As(err, &api) || api.Status != c.status {
			t.Errorf("%s: %v, want %d", name, err, c.status)
		}
	}
	got, err := b.defaultValuesAs(b.p, "Account", t0)
	if err != nil || len(got) != 0 {
		t.Fatalf("Account: %v %v", got, err)
	}
	// A setup object has no default, but needs the setup gate a create there
	// passes (D33-08).
	if got, err = b.defaultValuesAs(b.p, "User", t0); err != nil || len(got) != 0 {
		t.Fatalf("User as administrator: %v %v", got, err)
	}
	reader := limitedPrincipal(b.p, map[string]policy.ObjectAccess{"User": {Read: true, Create: true}}, nil)
	if _, err = b.defaultValuesAs(reader, "User", t0); !errors.As(err, &api) || api.Status != 403 {
		t.Fatalf("User without Manage Users: %v", err)
	}
}
