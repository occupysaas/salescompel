package records

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/contract"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

// Default-value formulas on create (Plan 64, Task 7), on a custom object
// without hooks so every create takes the plain path (prepareRecord).
const dvObject = "Dv__c"

// defaultFixture is a committed tenant with Dv__c and fields on it.
func defaultFixture(t *testing.T, fields ...metadata.FieldInput) *binDB {
	t.Helper()
	b := ruleFixture(t)
	for i := range fields {
		fields[i].Object = dvObject
		fields[i].Label = strings.TrimSuffix(fields[i].Name, "__c")
	}
	b.customObjects([]string{dvObject}, fields)
	return b
}

func withFormula(in metadata.FieldInput, source string) metadata.FieldInput {
	in.DefaultFormula = &source
	return in
}

func textDefault(name string, length int, source string) metadata.FieldInput {
	return withFormula(metadata.FieldInput{Name: name, Type: "Text", Length: length}, source)
}

// createIn creates one record as p under ctx, in its own transaction.
func (b *binDB) createIn(ctx context.Context, p Principal, object string, data map[string]any) string {
	b.t.Helper()
	var id string
	if err := b.attempt(func(db database) error {
		var e error
		id, e = create(ctx, db, p, object, data)
		return e
	}); err != nil {
		b.t.Fatal(object, err)
	}
	return id
}

// stored reads one field of a row as text through the owner pool; "<null>"
// stands for null.
func (b *binDB) stored(object, field, id string) string {
	b.t.Helper()
	f, err := b.p.Catalog.Field(object, field)
	if err != nil {
		b.t.Fatal(field, err)
	}
	return b.text("SELECT coalesce("+pgx.Identifier{f.Column}.Sanitize()+"::text,'<null>') FROM "+b.object(object).TableSQL()+" WHERE tenant_id=$1 AND id=$2", id)
}

func TestDefaultOnlyWhenOmitted(t *testing.T) {
	b := defaultFixture(t, textDefault("T__c", 20, `"x"&"y"`))
	if got := b.stored(dvObject, "T__c", b.create(dvObject, map[string]any{"Name": "omitted"})); got != "xy" {
		t.Fatalf("omitted: %s, want xy", got)
	}
	sentNull := b.create(dvObject, map[string]any{"Name": "null", "T__c": nil})
	if got := b.stored(dvObject, "T__c", sentNull); got != "<null>" {
		t.Fatalf("sent null: %s", got)
	}
	// A key in another case names the field as well.
	if got := b.stored(dvObject, "T__c", b.create(dvObject, map[string]any{"Name": "sent", "t__C": "sent"})); got != "sent" {
		t.Fatalf("sent: %s", got)
	}
	b.update(dvObject, sentNull, map[string]any{"Name": "changed"})
	if got := b.stored(dvObject, "T__c", sentNull); got != "<null>" {
		t.Fatalf("update applied a default: %s", got)
	}
}

func TestDefaultPicklistFallback(t *testing.T) {
	pick := func(name, source string, listDefault bool) metadata.FieldInput {
		in := metadata.FieldInput{Name: name, Type: "Picklist", Values: []metadata.PicklistValue{
			{Value: "A", Label: "A", Active: true}, {Value: "B", Label: "B", Active: true}, {Value: "C", Label: "C"}}}
		if listDefault {
			a := "A"
			in.Default = &a
		}
		return withFormula(in, source)
	}
	b := defaultFixture(t, pick("Db__c", `"B"`, true), pick("Dc__c", `"C"`, true), pick("Dz__c", `"Z"`, true),
		pick("Nb__c", `"B"`, false), pick("Nc__c", `"C"`, false), pick("Nz__c", `"Z"`, false))
	id := b.create(dvObject, map[string]any{"Name": "pick"})
	for field, want := range map[string]string{"Db__c": "B", "Dc__c": "A", "Dz__c": "A", "Nb__c": "B", "Nc__c": "<null>", "Nz__c": "<null>"} {
		if got := b.stored(dvObject, field, id); got != want {
			t.Errorf("%s: %s, want %s", field, got, want)
		}
	}
}

func TestDefaultBlankOnBadResult(t *testing.T) {
	b := defaultFixture(t,
		withFormula(metadata.FieldInput{Name: "Div__c", Type: "Number", Precision: 18, Scale: 2}, "1/0"),
		textDefault("Short__c", 5, `"abcdefgh"`),
		withFormula(metadata.FieldInput{Name: "Mail__c", Type: "Email"}, `"not an email"`),
		// Longer than a URL field holds (255): coerce refuses it.
		withFormula(metadata.FieldInput{Name: "Link__c", Type: "Url"}, `"`+strings.Repeat("a", 300)+`"`))
	id := b.create(dvObject, map[string]any{"Name": "bad"})
	for _, field := range []string{"Div__c", "Short__c", "Mail__c", "Link__c"} {
		if got := b.stored(dvObject, field, id); got != "<null>" {
			t.Errorf("%s: %s, want blank", field, got)
		}
	}
}

func TestDefaultNumberScale(t *testing.T) {
	b := defaultFixture(t,
		withFormula(metadata.FieldInput{Name: "Third__c", Type: "Number", Precision: 18, Scale: 2}, "1/3"),
		withFormula(metadata.FieldInput{Name: "Half__c", Type: "Number", Precision: 18, Scale: 2}, "0-0.125"),
		withFormula(metadata.FieldInput{Name: "Pct__c", Type: "Percent", Precision: 5, Scale: 2}, "12.5"))
	id := b.create(dvObject, map[string]any{"Name": "scale"})
	for field, want := range map[string]string{"Third__c": "0.33", "Half__c": "-0.13", "Pct__c": "12.50"} {
		if got := b.stored(dvObject, field, id); got != want {
			t.Errorf("%s: %s, want %s", field, got, want)
		}
	}
}

func TestDefaultUserEmail(t *testing.T) {
	b := defaultFixture(t, textDefault("Who__c", 80, "$User.Email"))
	if got, want := b.stored(dvObject, "Who__c", b.create(dvObject, map[string]any{"Name": "user"})), b.p.Tenant+"@example.invalid"; got != want {
		t.Fatalf("%s, want %s", got, want)
	}
}

func TestDefaultTodayInUserZone(t *testing.T) {
	b := defaultFixture(t, withFormula(metadata.FieldInput{Name: "Day__c", Type: "Date"}, "TODAY()"))
	zone, err := time.LoadLocation("Pacific/Kiritimati")
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithRequestTime(b.ctx, time.Date(2026, 1, 1, 11, 0, 0, 0, time.UTC))
	p := b.p
	p.Location = zone // UTC+14: 01:00 on the 2nd
	if got := b.stored(dvObject, "Day__c", b.createIn(ctx, p, dvObject, map[string]any{"Name": "east"})); got != "2026-01-02" {
		t.Fatalf("in the user's zone: %s", got)
	}
	p.Location = nil // UTC
	if got := b.stored(dvObject, "Day__c", b.createIn(ctx, p, dvObject, map[string]any{"Name": "utc"})); got != "2026-01-01" {
		t.Fatalf("without a zone: %s", got)
	}
}

func TestDefaultOneNowPerRequest(t *testing.T) {
	b := defaultFixture(t, withFormula(metadata.FieldInput{Name: "At__c", Type: "DateTime"}, "NOW()"))
	t0 := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	ctx := WithRequestTime(b.ctx, t0)
	f, err := b.p.Catalog.Field(dvObject, "At__c")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"first", "second"} {
		id := b.createIn(ctx, b.p, dvObject, map[string]any{"Name": name})
		got := b.count("SELECT extract(epoch FROM "+pgx.Identifier{f.Column}.Sanitize()+")::bigint FROM "+b.object(dvObject).TableSQL()+" WHERE tenant_id=$1 AND id=$2", id)
		if int64(got) != t0.Unix() {
			t.Fatalf("%s: %d, want %d", name, got, t0.Unix())
		}
	}
}

// TestDefaultCompileOncePerRequest: the creates of one request share each
// object's compiled defaults; outside a request each create compiles.
func TestDefaultCompileOncePerRequest(t *testing.T) {
	b := defaultFixture(t, textDefault("T__c", 20, `"x"`))
	o := b.object(dvObject)
	ctx := WithRequestTime(b.ctx, time.Now())
	first, again := compiledDefaults(ctx, b.p, o), compiledDefaults(ctx, b.p, o)
	if len(first) != 1 || len(again) != 1 || first[0].check != again[0].check {
		t.Fatalf("request memo: %v %v", first, again)
	}
	other := b.p
	snap := *b.p.Catalog
	other.Catalog = &snap
	if c := compiledDefaults(ctx, other, o); len(c) != 1 || c[0].check == first[0].check {
		t.Fatal("another snapshot used the memo")
	}
	plain, plainAgain := compiledDefaults(b.ctx, b.p, o), compiledDefaults(b.ctx, b.p, o)
	if len(plain) != 1 || len(plainAgain) != 1 || plain[0].check == plainAgain[0].check {
		t.Fatal("compiled once outside a request")
	}
}

func TestDefaultHiddenField(t *testing.T) {
	b := defaultFixture(t, textDefault("Hid__c", 20, `"d"`), textDefault("Ro__c", 20, `"d"`))
	limited := limitedPrincipal(b.p, map[string]policy.ObjectAccess{dvObject: {Read: true, Create: true, Edit: true}},
		map[string]policy.FieldAccess{dvObject + ".Ro__c": {Read: true}})
	hid, _ := b.p.Catalog.Field(dvObject, "Hid__c")
	ro, _ := b.p.Catalog.Field(dvObject, "Ro__c")
	if policy.Allowed(limited, dvObject, hid) || !policy.Allowed(limited, dvObject, ro) || limited.Perms.FieldEdit(dvObject, ro) {
		t.Fatal("the principal's field access is not as the test needs")
	}
	id := b.mustCreateAs(limited, dvObject, map[string]any{"Name": "hidden"})
	if id == "" {
		t.Fatal("no id")
	}
	for _, field := range []string{"Hid__c", "Ro__c"} {
		if got := b.stored(dvObject, field, id); got != "d" {
			t.Errorf("%s: %s, want d", field, got)
		}
	}
	// A field the caller sends is still checked against the caller's access.
	_, err := b.createAs(limited, dvObject, map[string]any{"Name": "sent", "Ro__c": "sent"})
	var api *contract.APIError
	if !errors.As(err, &api) || api.Code != "INVALID_FIELD_FOR_INSERT_UPDATE" {
		t.Fatalf("sent read-only field: %v", err)
	}
}

func TestDefaultNotInLoadSetupOrSystem(t *testing.T) {
	b := defaultFixture(t, textDefault("T__c", 20, `"x"`))
	if got := b.stored(dvObject, "T__c", b.create(dvObject, map[string]any{"Name": "plain"})); got != "x" {
		t.Fatalf("plain create: %s", got)
	}
	if got := b.stored(dvObject, "T__c", b.mustCreateAs(b.loader(), dvObject, map[string]any{"Name": "load"})); got != "<null>" {
		t.Fatalf("data load: %s", got)
	}
	var id string
	b.do(func(db database) {
		var err error
		data := map[string]any{"Name": "system", "OwnerId": b.p.User}
		if id, err = insertRecord(context.WithValue(b.ctx, systemWriteKey{}, true), db, b.p, maskSystemInsert, dvObject, data, "", nil); err != nil {
			t.Fatal(err)
		}
	})
	if got := b.stored(dvObject, "T__c", id); got != "<null>" {
		t.Fatalf("system write: %s", got)
	}
	// No setup object can carry a default formula, so the guard is shown on
	// a copy of Group with one on a text field.
	o := b.object("Group")
	o.Fields = slices.Clone(o.Fields)
	i := slices.IndexFunc(o.Fields, func(f Field) bool { return f.Kind() == fieldtype.Text && f.Createable })
	if i < 0 {
		t.Fatal("Group has no createable text field")
	}
	source := `"x"`
	o.Fields[i].DefaultValueFormula, o.Fields[i].DefaultReason = &source, ""
	b.do(func(db database) {
		data := map[string]any{}
		if err := formulaDefaults(b.ctx, db, b.p, o, data); err != nil || len(data) != 0 {
			t.Fatalf("setup object: %v %v", err, data)
		}
	})
}

// Account has write hooks, so its create runs prepareHook, which applies the
// value-list defaults and Validate before prepareRecord: the default formulas
// must be applied there first, or a picklist's value-list default wins.
func TestDefaultOnHookedObject(t *testing.T) {
	b := ruleFixture(t)
	a := "A"
	pick := withFormula(metadata.FieldInput{Object: "Account", Name: "Hp__c", Label: "Hp", Type: "Picklist", Default: &a,
		Values: []metadata.PicklistValue{{Value: "A", Label: "A", Active: true}, {Value: "B", Label: "B", Active: true}}}, `"B"`)
	text := textDefault("Ht__c", 20, `"x"&"y"`)
	text.Object, text.Label = "Account", "Ht"
	b.customObjects(nil, []metadata.FieldInput{pick, text})
	id := b.create("Account", map[string]any{"Name": "hooked"})
	if got := b.stored("Account", "Hp__c", id); got != "B" {
		t.Errorf("picklist: %s, want B", got)
	}
	if got := b.stored("Account", "Ht__c", id); got != "xy" {
		t.Errorf("text: %s, want xy", got)
	}
}

// Documented: "Lead conversion does not execute default values". The
// Contact a conversion creates keeps the field blank; a plain create fills it.
func TestDefaultNotInLeadConversion(t *testing.T) {
	b := ruleFixture(t)
	src := textDefault("Src__c", 20, `"Web"`)
	src.Object, src.Label = "Contact", "Src"
	b.customObjects(nil, []metadata.FieldInput{src})
	if got := b.stored("Contact", "Src__c", b.create("Contact", map[string]any{"LastName": "Plain"})); got != "Web" {
		t.Fatalf("plain create: %s", got)
	}
	lead := b.create("Lead", map[string]any{"Company": "Convert", "LastName": "Test"})
	sys := b.p.Perms.System()
	sys.ConvertLeads = true
	b.p.Perms = policy.Union(policy.PermissionSet{System: sys})
	var result ConvertResult
	if e := b.binTx(b.p, func(tx *Tx) error {
		tx.execution = policy.ExecutionContext{Principal: b.p, APIVersion: "65.0", SharingMode: "tenant", PrivilegeMode: "user"}
		var e error
		result, e = tx.ConvertLead(b.ctx, ConvertRequest{LeadID: lead, ConvertedStatus: "Qualified", DoNotCreateOpportunity: true})
		return e
	}); e != nil {
		t.Fatal(e)
	}
	if got := b.stored("Contact", "Src__c", result.ContactID); got != "<null>" {
		t.Fatalf("converted contact: %s", got)
	}
}

// evalAllCountingDB counts the formula batches (EvalAll's query ends in
// ORDER BY ord) a create runs.
type evalAllCountingDB struct {
	database
	batches int
}

func (d *evalAllCountingDB) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if strings.HasSuffix(sql, " ORDER BY ord") {
		d.batches++
	}
	return d.database.Query(ctx, sql, args...)
}

// On a hooked object a default on a field the caller can't read is stored
// through the hook's extra columns, and the defaults are evaluated once:
// prepareRecord does not evaluate the moved field again (createDefaults).
func TestDefaultHiddenOnHookedObject(t *testing.T) {
	b := ruleFixture(t)
	hid := textDefault("Hh__c", 20, `"d"`)
	hid.Object, hid.Label = "Account", "Hh"
	b.customObjects(nil, []metadata.FieldInput{hid})
	limited := limitedPrincipal(b.p, map[string]policy.ObjectAccess{"Account": {Read: true, Create: true, Edit: true}}, nil)
	var id string
	if err := b.attempt(func(db database) error {
		counted := &evalAllCountingDB{database: db}
		var e error
		if id, e = create(b.ctx, counted, limited, "Account", map[string]any{"Name": "hidden"}); e == nil && counted.batches != 1 {
			t.Errorf("%d formula batches, want 1", counted.batches)
		}
		return e
	}); err != nil {
		t.Fatal(err)
	}
	if got := b.stored("Account", "Hh__c", id); got != "d" {
		t.Fatalf("hidden default: %s", got)
	}
}

// A before-save slot that sets a value makes the save prepare the record
// again (slotChanged): the default formulas are still evaluated once, the
// slot's value is kept over the field's default, and a default on a field the
// caller can't read is still stored.
func TestDefaultOnceAfterSlotSet(t *testing.T) {
	b := defaultFixture(t, textDefault("Hid__c", 20, `"d"`), textDefault("Sl__c", 20, `"f"`))
	t.Cleanup(resetSlotsForTest)
	RegisterSlot(StageBeforeSaveFlows, dvObject, func(_ context.Context, _ *Automation, row SlotRow) error {
		if got := row.New("Sl__c"); got != "f" {
			t.Errorf("slot sees Sl__c %v, want f", got)
		}
		return row.Set("Sl__c", "slot")
	})
	limited := limitedPrincipal(b.p, map[string]policy.ObjectAccess{dvObject: {Read: true, Create: true, Edit: true}},
		map[string]policy.FieldAccess{dvObject + ".Sl__c": {Read: true, Edit: true}})
	var id string
	if err := b.attempt(func(db database) error {
		counted := &evalAllCountingDB{database: db}
		var e error
		if id, e = create(b.ctx, counted, limited, dvObject, map[string]any{"Name": "slot"}); e == nil && counted.batches != 1 {
			t.Errorf("%d formula batches, want 1", counted.batches)
		}
		return e
	}); err != nil {
		t.Fatal(err)
	}
	for field, want := range map[string]string{"Hid__c": "d", "Sl__c": "slot"} {
		if got := b.stored(dvObject, field, id); got != want {
			t.Errorf("%s: %s, want %s", field, got, want)
		}
	}
}
