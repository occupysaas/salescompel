package uiapi

import (
	"maps"
	"slices"
	"testing"
	"time"

	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

var recordKeys = []string{"apiName", "childRelationships", "eTag", "fields", "id", "lastModifiedById",
	"lastModifiedDate", "recordTypeId", "recordTypeInfo", "systemModstamp", "weakEtag"}

// pickDescriber is the standard catalog with a picklist and a multi-select
// picklist on Contact whose labels differ from their values.
func pickDescriber() Describer {
	open := testDescriber(nil, nil)
	values := []metadata.PicklistValue{{Value: "A", Label: "Alpha", Active: true}, {Value: "B", Label: "Beta", Active: true}}
	level := metadata.Complete(metadata.Field{Name: "Level__c", Nillable: true, PicklistValues: values, Options: metadata.Options{Kind: fieldtype.Picklist}})
	tags := metadata.Complete(metadata.Field{Name: "Tags__c", Nillable: true, PicklistValues: values, Options: metadata.Options{Kind: fieldtype.MultiselectPicklist}})
	return func(object string) (records.Object, bool) {
		o, ok := open(object)
		if ok && o.Name == "Contact" {
			o.Fields = append(slices.Clone(o.Fields), level, tags)
		}
		return o, ok
	}
}

func contactPaths(hops ...[]string) []Path {
	out := make([]Path, 0, len(hops))
	for _, h := range hops {
		out = append(out, Path{Object: "Contact", Hops: h})
	}
	return out
}

// contactRow is a result row as the query engine shapes it, with a parent
// and a grandparent record.
func contactRow() map[string]any {
	owner := map[string]any{
		"attributes": map[string]any{"type": "User"},
		"Id":         "005000000000002AAA",
		"Email":      "owner@example.com",
	}
	account := map[string]any{
		"attributes": map[string]any{"type": "Account"},
		"Id":         "001000000000001AAA",
		"Name":       "Acme",
		"Owner":      owner,
	}
	return map[string]any{
		"attributes":       map[string]any{"type": "Contact"},
		"Id":               "003000000000001AAA",
		"Name":             "Ada Lovelace",
		"Title":            nil,
		"Level__c":         "B",
		"Tags__c":          "A;B;Z",
		"SystemModstamp":   time.Date(2026, 12, 1, 10, 0, 0, 123e6, time.UTC),
		"LastModifiedDate": "2026-12-01T10:00:00.123+0000",
		"LastModifiedById": "005000000000001AAA",
		"Account":          account,
	}
}

func wantKeys(t *testing.T, rec Record) {
	t.Helper()
	if got := slices.Sorted(maps.Keys(rec)); !slices.Equal(got, recordKeys) {
		t.Fatalf("keys %v, want %v", got, recordKeys)
	}
}

// field returns the {displayValue, value} entry of name in rec's fields.
func field(t *testing.T, rec Record, name string) map[string]any {
	t.Helper()
	fields, ok := rec["fields"].(map[string]any)
	if !ok {
		t.Fatalf("fields %#v", rec["fields"])
	}
	f, ok := fields[name].(map[string]any)
	if !ok {
		t.Fatalf("field %s: %#v", name, fields[name])
	}
	return f
}

// nested returns the Record under the relationship rel of rec.
func nested(t *testing.T, rec Record, rel string) Record {
	t.Helper()
	f := field(t, rec, rel)
	r, ok := f["value"].(Record)
	if !ok || f["displayValue"] != nil {
		t.Fatalf("%s: %#v", rel, f)
	}
	return r
}

func TestBuildRecord(t *testing.T) {
	t.Parallel()
	d := pickDescriber()
	paths := contactPaths([]string{"Name"}, []string{"Title"}, []string{"Level__c"}, []string{"Tags__c"},
		[]string{"Account", "Name"}, []string{"Account", "Owner", "Email"})

	t.Run("shape and values", func(t *testing.T) {
		t.Parallel()
		row := contactRow()
		rec := BuildRecord("contact", row, paths, d, nil)
		wantKeys(t, rec)
		if rec["apiName"] != "Contact" || rec["id"] != "003000000000001AAA" || rec["lastModifiedById"] != "005000000000001AAA" ||
			rec["lastModifiedDate"] != "2026-12-01T10:00:00.123+0000" || rec["systemModstamp"] != row["SystemModstamp"] {
			t.Fatalf("record %#v", rec)
		}
		if cr, ok := rec["childRelationships"].(map[string]any); !ok || cr == nil || len(cr) != 0 {
			t.Fatalf("childRelationships %#v", rec["childRelationships"])
		}
		if rec["recordTypeId"] != nil || rec["recordTypeInfo"] != nil {
			t.Fatalf("record type %#v %#v without record types", rec["recordTypeId"], rec["recordTypeInfo"])
		}
		if fields := rec["fields"].(map[string]any); len(fields) != 5 {
			t.Fatalf("fields %v, want Name, Title, Level__c, Tags__c and Account", slices.Sorted(maps.Keys(fields)))
		}
		for name, want := range map[string][2]any{
			"Name":     {nil, "Ada Lovelace"},
			"Title":    {nil, nil},
			"Level__c": {"Beta", "B"},
			"Tags__c":  {"Alpha;Beta;Z", "A;B;Z"},
		} {
			f := field(t, rec, name)
			if len(f) != 2 || f["displayValue"] != want[0] || f["value"] != want[1] {
				t.Errorf("%s = %#v, want displayValue %v, value %v", name, f, want[0], want[1])
			}
		}

		account := nested(t, rec, "Account")
		wantKeys(t, account)
		if account["apiName"] != "Account" || account["id"] != "001000000000001AAA" {
			t.Fatalf("account %#v", account)
		}
		for _, key := range []string{"lastModifiedById", "lastModifiedDate", "systemModstamp", "recordTypeId", "recordTypeInfo", "weakEtag"} {
			if account[key] != nil {
				t.Errorf("nested %s = %#v, want nil", key, account[key])
			}
		}
		if s, ok := account["eTag"].(string); !ok || len(s) != 64 {
			t.Errorf("nested eTag %#v", account["eTag"])
		}
		if f := field(t, account, "Name"); f["value"] != "Acme" || f["displayValue"] != nil {
			t.Errorf("Account.Name %#v", f)
		}
		owner := nested(t, account, "Owner")
		if owner["apiName"] != "User" || owner["id"] != "005000000000002AAA" || field(t, owner, "Email")["value"] != "owner@example.com" {
			t.Errorf("owner %#v", owner)
		}
		if fields := account["fields"].(map[string]any); len(fields) != 2 {
			t.Errorf("two paths through Account not merged: %v", slices.Sorted(maps.Keys(fields)))
		}
	})

	t.Run("null parent", func(t *testing.T) {
		t.Parallel()
		for _, parent := range []any{nil, "absent"} {
			row := contactRow()
			if parent == nil {
				row["Account"] = nil
			} else {
				delete(row, "Account")
			}
			f := field(t, BuildRecord("Contact", row, paths, d, nil), "Account")
			if len(f) != 2 || f["value"] != nil || f["displayValue"] != nil {
				t.Fatalf("%v parent: %#v", parent, f)
			}
		}
	})

	t.Run("name-traversable hop", func(t *testing.T) {
		t.Parallel()
		what := []Path{{Object: "Task", Hops: []string{"What", "Name"}}}
		for typ, want := range map[any]string{"Account": "Account", "": "Name", nil: "Name"} {
			parent := map[string]any{"Id": "001000000000001AAA", "Name": "Acme"}
			if typ != nil {
				parent["Type"] = typ
			}
			rec := BuildRecord("Task", map[string]any{"Id": "00T000000000001AAA", "What": parent}, what, d, nil)
			r := nested(t, rec, "What")
			if r["apiName"] != want || r["id"] != "001000000000001AAA" || field(t, r, "Name")["value"] != "Acme" {
				t.Errorf("Type %v: nested %#v, want apiName %s", typ, r, want)
			}
		}
	})

	t.Run("record type", func(t *testing.T) {
		t.Parallel()
		info := map[string]any{"name": "Master", "recordTypeId": "012000000000000AAA"}
		rec := BuildRecord("Contact", contactRow(), paths, d, &RecordTypeRef{ID: "012000000000000AAA", Info: info})
		wantKeys(t, rec)
		if rec["recordTypeId"] != "012000000000000AAA" {
			t.Fatalf("recordTypeId %#v", rec["recordTypeId"])
		}
		if got, ok := rec["recordTypeInfo"].(map[string]any); !ok || !maps.Equal(got, info) {
			t.Fatalf("recordTypeInfo %#v", rec["recordTypeInfo"])
		}
	})

	t.Run("weakEtag", func(t *testing.T) {
		t.Parallel()
		at := time.Date(2026, 12, 1, 10, 0, 0, 123e6, time.UTC)
		for _, c := range []struct {
			stamp any
			want  any
		}{
			{at, at.UnixMilli()},
			{"2026-12-01T10:00:00.123+0000", at.UnixMilli()},
			{"2026-12-01T10:00:00.123Z", at.UnixMilli()},
			{"yesterday", nil},
			{nil, nil},
		} {
			row := map[string]any{"Id": "003000000000001AAA", "SystemModstamp": c.stamp}
			if c.stamp == nil {
				delete(row, "SystemModstamp")
			}
			if got := BuildRecord("Contact", row, nil, d, nil)["weakEtag"]; got != c.want {
				t.Errorf("SystemModstamp %#v: weakEtag %#v (%T), want %#v", c.stamp, got, got, c.want)
			}
		}
	})

	t.Run("eTag", func(t *testing.T) {
		t.Parallel()
		first := BuildRecord("Contact", contactRow(), paths, d, nil)
		second := BuildRecord("Contact", contactRow(), paths, d, nil)
		tag, ok := first["eTag"].(string)
		if !ok || len(tag) != 64 || second["eTag"] != tag {
			t.Fatalf("eTags %#v and %#v, want one equal hex tag", first["eTag"], second["eTag"])
		}
		row := contactRow()
		row["Name"] = "Ada King"
		if BuildRecord("Contact", row, paths, d, nil)["eTag"] == tag {
			t.Fatal("eTag unchanged after a field changed")
		}
		row = contactRow()
		row["Account"].(map[string]any)["Owner"].(map[string]any)["Email"] = "other@example.com"
		if BuildRecord("Contact", row, paths, d, nil)["eTag"] == tag {
			t.Fatal("eTag unchanged after a nested field changed")
		}
	})

	t.Run("paths the walk refuses are left out", func(t *testing.T) {
		t.Parallel()
		hidden := testDescriber(nil, []string{"Contact.Title", "User.Email"})
		mixed := append(contactPaths([]string{"Name"}, []string{"Title"}, []string{"Nickname__c"}, []string{"Account", "Owner", "Email"}),
			Path{Object: "Account", Hops: []string{"Name"}},
			Path{Object: "Contact", Hops: []string{"Account", "Parent", "Parent", "Parent", "Parent", "Parent", "Name"}})
		rec := BuildRecord("Contact", contactRow(), mixed, hidden, nil)
		wantKeys(t, rec)
		if fields := rec["fields"].(map[string]any); len(fields) != 1 || fields["Name"] == nil {
			t.Fatalf("fields %v, want Name alone", slices.Sorted(maps.Keys(fields)))
		}
		if rec := BuildRecord("Contact", contactRow(), paths, testDescriber([]string{"Contact"}, nil), nil); rec != nil {
			t.Fatalf("record %#v for a hidden object", rec)
		}
	})
}
