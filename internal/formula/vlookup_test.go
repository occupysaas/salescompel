package formula

import (
	"strings"
	"testing"

	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

const zipCity = "$ObjectType.Zip__c.Fields.City__c"
const zipName = "$ObjectType.Zip__c.Fields.Name"

// vlookupSnapshot adds two custom lookup objects to the probe snapshot.
func vlookupSnapshot() *metadata.Snapshot {
	s := probeSnapshot()
	field := func(name string, k fieldtype.Kind) metadata.Field {
		return metadata.Field{Name: name, Column: strings.ToLower(name), Options: metadata.Options{Kind: k}}
	}
	name := field("Name", fieldtype.Text)
	name.NameField = true
	roll := field("Roll__c", fieldtype.Currency)
	roll.Options.Summary = &metadata.Summary{}
	calc := field("Calc__c", fieldtype.Text)
	calc.Formula = &metadata.FormulaSpec{Source: "'x'"}
	pct := field("Pct__c", fieldtype.Percent)
	zip := metadata.Object{Name: "Zip__c", Schema: "sc_data", Table: "zip", Fields: []metadata.Field{
		name, field("City__c", fieldtype.Text), field("Pop__c", fieldtype.Number), field("Cur__c", fieldtype.Currency),
		field("Pick__c", fieldtype.Picklist), field("Long__c", fieldtype.LongTextArea), field("Seen__c", fieldtype.DateTime), roll, calc, pct,
		field("Id", fieldtype.Id),
	}}
	other := metadata.Object{Name: "Other__c", Schema: "sc_data", Table: "other", Fields: []metadata.Field{name, field("City__c", fieldtype.Text)}}
	s.Objects = append(s.Objects, zip, other)
	for i := range s.Objects {
		if s.Objects[i].Name == "Account" {
			s.Objects[i].Standard = true
			for j := range s.Objects[i].Fields {
				if s.Objects[i].Fields[j].Name == "Name" {
					s.Objects[i].Fields[j].NameField = true
				}
			}
		}
	}
	return s
}

func vlookupOf(ret, value string) string {
	return "VLOOKUP(" + ret + ", " + zipName + ", " + value + ")"
}

func TestVlookupCheck(t *testing.T) {
	s := vlookupSnapshot()
	for _, tc := range []struct {
		src string
		typ Type
	}{
		{vlookupOf(zipCity, "Text__c"), TText}, {vlookupOf("$ObjectType.Zip__c.Fields.Pop__c", "'94105'"), TNumber},
		{vlookupOf("$ObjectType.Zip__c.Fields.Roll__c", "Text__c"), TNumber}, {vlookupOf("$ObjectType.Zip__c.Fields.Pct__c", "Text__c"), TNumber},
		{vlookupOf("$ObjectType.Zip__c.Fields.Seen__c", "Text__c"), TDateTime}, {vlookupOf("$ObjectType.Zip__c.Fields.Name", "NULL"), TText},
		{"vlookup($objecttype.zip__c.fields.city__c, $OBJECTTYPE . Zip__c . FIELDS . name, Text__c & 'x')", TText},
	} {
		c, p := Compile(s, "Probe__c", tc.src, Options{Type: TAny, Context: ContextValidation})
		if len(p) > 0 || c.Type != tc.typ || !c.ReadsUser || len(c.Lookups) != 2 || c.Lookups[0].Object != "Zip__c" || c.Lookups[1].Field.Name != "Name" {
			t.Fatalf("%s: %+v %v", tc.src, c, p)
		}
		// The lookup object's fields are not read from the row.
		for _, read := range c.Reads {
			if read.Field.Name != "Text__c" {
				t.Fatalf("%s reads %s", tc.src, read.Field.Name)
			}
		}
	}
}

func TestVlookupRefusals(t *testing.T) {
	s := vlookupSnapshot()
	v := ContextValidation
	checkRefused(t, s, []refusal{
		{vlookupOf(zipCity, "Text__c"), ContextField, CodeUnsupportedFunction, "VLOOKUP is not available in formula fields"},
		{vlookupOf(zipCity, "'x'"), ContextDefault, CodeUnsupportedFunction, "VLOOKUP is not available in default values"},
		{"VLOOKUP(" + zipCity + ", " + zipName + ")", v, CodeWrongArgCount, "Expected 3, received 2"},
		{"VLOOKUP($ObjectType.Account.Fields.Name, $ObjectType.Account.Fields.Name, 'x')", v, CodeWrongArgType, "only look up a custom object, not Account"},
		{"VLOOKUP(" + zipCity + ", " + zipCity + ", 'x')", v, CodeWrongArgType, "must be the Name field of Zip__c, not City__c"},
		{"VLOOKUP(" + zipCity + ", $ObjectType.Other__c.Fields.Name, 'x')", v, CodeWrongArgType, "same object, not Zip__c and Other__c"},
		{vlookupOf(zipCity, "Num__c"), v, CodeWrongArgType, "Expected Text, received Number"},
		{vlookupOf(zipCity, "Check__c"), v, CodeWrongArgType, "Expected Text, received Boolean"},
		{vlookupOf("$ObjectType.Zip__c.Fields.Cur__c", "'x'"), v, CodeUnsupportedFieldType, "can't return a field of type Currency"},
		{vlookupOf("$ObjectType.Zip__c.Fields.Pick__c", "'x'"), v, CodeUnsupportedFieldType, "can't return a field of type Picklist"},
		{vlookupOf("$ObjectType.Zip__c.Fields.Long__c", "'x'"), v, CodeUnsupportedFieldType, "can't return a field of type LongTextArea"},
		{vlookupOf("$ObjectType.Zip__c.Fields.Id", "'x'"), v, CodeUnsupportedFieldType, "can't return a field of type Id"},
		{vlookupOf("$ObjectType.Zip__c.Fields.Calc__c", "'x'"), v, CodeUnsupportedFieldType, "Field Calc__c has no stored value"},
		{vlookupOf("Text__c", "'x'"), v, CodeWrongArgType, "Expected a field written as $ObjectType.Object.Fields.Field"},
		{vlookupOf("$ObjectType.Zip__c.City__c", "'x'"), v, CodeWrongArgType, "Expected a field written as $ObjectType.Object.Fields.Field"},
		{vlookupOf("$ObjectType.Zip__c.Values.City__c", "'x'"), v, CodeWrongArgType, "Expected a field written as $ObjectType.Object.Fields.Field"},
		{vlookupOf("$User.Alias", "'x'"), v, CodeWrongArgType, "Expected a field written as $ObjectType.Object.Fields.Field"},
		{vlookupOf("$ObjectType.Nope__c.Fields.City__c", "'x'"), v, CodeUnknownField, "Object Nope__c does not exist"},
		{vlookupOf("$ObjectType.Zip__c.Fields.Nope__c", "'x'"), v, CodeUnknownField, "Field Nope__c does not exist"},
		{vlookupOf(zipCity, "Nope__c"), v, CodeUnknownField, "Field Nope__c does not exist"},
		// $ObjectType outside VLOOKUP stays out of scope (G64-17).
		{zipCity + " = 'x'", v, CodeUnsupportedFunction, "Global $ObjectType is not supported yet"},
		{"VLOOKUP(" + zipCity + ", " + zipName + ", " + zipCity + ")", v, CodeUnsupportedFunction, "Global $ObjectType is not supported yet"},
	})
	// A multi-currency tenant refuses a currency roll-up, as a parent's
	// currency field: it is in the looked-up record's currency.
	s.MultiCurrency = true
	checkRefused(t, s, []refusal{
		{vlookupOf("$ObjectType.Zip__c.Fields.Roll__c", "'x'"), v, CodeCurrencyCrossObject, "Cross-object currency fields"},
	})
	// The refusal of a field names its argument's position.
	if p := Check(s, "Probe__c", "1 = VLOOKUP("+zipCity+", "+zipCity+", 'x')", Options{Type: TAny, Context: v}); len(p) != 1 || p[0].Pos != (Pos{1, 13 + len(zipCity) + 2}) {
		t.Fatal(p)
	}
}

func TestVlookupSQL(t *testing.T) {
	s := vlookupSnapshot()
	sql, args := sqlIn(t, s, "Probe__c", vlookupOf("$ObjectType.Zip__c.Fields.Pct__c", "Text__c"), ContextValidation, TAny)
	want := `(SELECT sc_vl."pct__c" FROM "sc_data"."zip" sc_vl WHERE sc_vl.tenant_id=$1::text AND sc_vl."name"=(a0).v ORDER BY sc_vl.id LIMIT 1) * 0.01::numeric`
	if !strings.Contains(sql, want) || len(args) != 1 || args[0] != nil {
		t.Fatalf("%s\n%v", sql, args)
	}
}

// zipTenant adds a Zip__c lookup object with rows to a probe tenant.
func zipTenant(t *testing.T) (*metadata.Snapshot, func(src string, row map[string]any) Result) {
	t.Helper()
	tx, tenant, _ := newProbeTenant(t)
	ctx := t.Context()
	zip, err := metadata.CreateObjectTx(ctx, tx, tenant, metadata.ObjectInput{Name: "Zip__c", Label: "Zip", PluralLabel: "Zips"})
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []metadata.FieldInput{
		{Name: "City__c", Type: "Text", Length: 80}, {Name: "Pop__c", Type: "Number", Precision: 18}, {Name: "Rate__c", Type: "Percent", Precision: 5, Scale: 2},
	} {
		in.Object, in.Label = "Zip__c", in.Name
		if _, err = metadata.CreateFieldTx(ctx, tx, tenant, in); err != nil {
			t.Fatal(err)
		}
	}
	other := tenant + "-other"
	if _, err = tx.Exec(ctx, "INSERT INTO tenants(id) VALUES($1)", other); err != nil {
		t.Fatal(err)
	}
	s, err := metadata.Load(ctx, tx, tenant)
	if err != nil {
		t.Fatal(err)
	}
	cols := []string{}
	for _, name := range []string{"City__c", "Pop__c", "Rate__c"} {
		f, _ := s.Field("Zip__c", name)
		cols = append(cols, f.Column)
	}
	insert := "INSERT INTO " + zip.TableSQL() + "(tenant_id,id,name," + strings.Join(cols, ",") + ") VALUES($1,$2,$3,$4,$5,$6)"
	for _, row := range [][]any{
		// Two records match 94105: the first by Id is returned (G64-05).
		{tenant, zip.Prefix + "000000000002AAA", "94105", "Later", 2, 50},
		{tenant, zip.Prefix + "000000000001AAA", "94105", "San Francisco", 870000, 7.25},
		{tenant, zip.Prefix + "000000000003AAA", "10001", "New York", nil, nil},
		// Another tenant's record is never read.
		{other, zip.Prefix + "000000000004AAA", "99999", "Elsewhere", 1, 1},
	} {
		if _, err = tx.Exec(ctx, insert, row...); err != nil {
			t.Fatal(err)
		}
	}
	return &s, func(src string, row map[string]any) Result {
		t.Helper()
		c, p := Compile(&s, probeObject, src, Options{Type: TAny, Blanks: BlankAsBlank, Context: ContextValidation})
		if len(p) > 0 {
			t.Fatal(src, p)
		}
		got, err := Eval(ctx, tx, &s, c, probeObject, Env{}, []map[string]any{row})
		if err != nil || len(got) != 1 {
			t.Fatal(src, got, err)
		}
		return got[0]
	}
}

func TestVlookupEval(t *testing.T) {
	_, eval := zipTenant(t)
	pop := "$ObjectType.Zip__c.Fields.Pop__c"
	for _, tc := range []struct {
		src  string
		row  map[string]any
		want any
	}{
		{vlookupOf(zipCity, "'94105'"), nil, "San Francisco"},
		{vlookupOf(zipCity, "Text__c"), map[string]any{"Text__c": "10001"}, "New York"},
		{vlookupOf(zipCity, "Text__c"), map[string]any{"Text__c": "00000"}, nil},
		{vlookupOf(zipCity, "Text__c"), map[string]any{}, nil},
		{vlookupOf(zipCity, "''"), nil, nil},
		{vlookupOf(zipCity, "'99999'"), nil, nil},
		{"ISBLANK(" + vlookupOf(zipCity, "'99999'") + ")", nil, true},
		{vlookupOf(pop, "'10001'"), nil, nil},
		{vlookupOf(pop, "'94105'") + " > 800000", nil, true},
		{"LEFT(Text__c, 3) = '941' && " + vlookupOf(zipCity, "Text__c") + " <> 'San Francisco'", map[string]any{"Text__c": "94105"}, false},
	} {
		if tc.row == nil {
			tc.row = map[string]any{}
		}
		if got := eval(tc.src, tc.row); got != (Result{Value: tc.want}) {
			t.Errorf("%s on %v: %+v, want %v", tc.src, tc.row, got, tc.want)
		}
	}
	// A percent reads as a fraction, as a field reference does.
	got := eval(vlookupOf("$ObjectType.Zip__c.Fields.Rate__c", "'94105'")+" = 0.0725", map[string]any{})
	if got != (Result{Value: true}) {
		t.Fatal(got)
	}
}
