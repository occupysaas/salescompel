package uiapi

import (
	"net/url"
	"reflect"
	"slices"
	"testing"
)

func TestParseRecordUIParams(t *testing.T) {
	t.Parallel()
	full, view := []string{"Full"}, []string{"View"}
	cases := []struct {
		name    string
		q       url.Values
		want    RecordParams
		code    string // empty: success
		message string
	}{
		{name: "defaults", q: url.Values{}, want: RecordParams{LayoutTypes: full, Modes: view}},
		{name: "empty values default", q: url.Values{"layoutTypes": {""}, "modes": {""}}, want: RecordParams{LayoutTypes: full, Modes: view}},
		{name: "fields ignored", q: url.Values{"fields": {"Account.Name"}}, want: RecordParams{LayoutTypes: full, Modes: view}},
		{name: "malformed fields ignored", q: url.Values{"fields": {"Account.Name'"}}, want: RecordParams{LayoutTypes: full, Modes: view}},
		{name: "optionalFields", q: url.Values{"optionalFields": {"Account.Name,Contact.Email"}}, want: RecordParams{Optional: []string{"Account.Name", "Contact.Email"}, LayoutTypes: full, Modes: view}},
		{name: "modes in order", q: url.Values{"modes": {"edit,Create,EDIT"}}, want: RecordParams{LayoutTypes: full, Modes: []string{"Edit", "Create"}}},
		{name: "full any case", q: url.Values{"layoutTypes": {"FULL"}}, want: RecordParams{LayoutTypes: full, Modes: view}},
		{name: "formFactor Large", q: url.Values{"formFactor": {"large"}}, want: RecordParams{LayoutTypes: full, Modes: view}},
		{name: "updateMru", q: url.Values{"updateMru": {"false", "TRUE"}}, want: RecordParams{LayoutTypes: full, Modes: view, UpdateMRU: true}},
		{name: "compact refused", q: url.Values{"layoutTypes": {"Full,Compact"}}, code: codeIllegal, message: msgIllegal},
		{name: "unknown mode refused", q: url.Values{"modes": {"Clone"}}, code: codeIllegal, message: msgIllegal},
		{name: "formFactor Small refused", q: url.Values{"formFactor": {"Small"}}, code: codeIllegal, message: msgIllegal},
		{name: "formFactor empty refused", q: url.Values{"formFactor": {""}}, code: codeIllegal, message: msgIllegal},
		{name: "formFactor twice refused", q: url.Values{"formFactor": {"Large", "Large"}}, code: codeIllegal, message: msgIllegal},
		{name: "childRelationships refused", q: url.Values{"childRelationships": {"Account.Contacts"}}, code: codeIllegal, message: msgIllegal},
		{name: "pageSize refused", q: url.Values{"pageSize": {"5"}}, code: codeIllegal, message: msgIllegal},
		{name: "updateMru yes refused", q: url.Values{"updateMru": {"yes"}}, code: codeIllegal, message: msgIllegal},
		{name: "bad optional name refused", q: url.Values{"optionalFields": {"Name"}}, code: codeIllegal, message: msgIllegal},
		{name: "optional limit", q: url.Values{"optionalFields": repeated("Account.Name", MaxFieldEntries)}, want: RecordParams{Optional: repeated("Account.Name", MaxFieldEntries), LayoutTypes: full, Modes: view}},
		{name: "optional limit plus one", q: url.Values{"optionalFields": repeated("Account.Name", MaxFieldEntries+1)}, code: codeIllegal, message: msgTooMany},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, err := ParseRecordUIParams(c.q)
			if c.code != "" {
				wantAPIError(t, err, 400, c.code, c.message)
				return
			}
			if err != nil || !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v, %v; want %+v", got, err, c.want)
			}
		})
	}
}

func TestLookupTargets(t *testing.T) {
	t.Parallel()
	contactOf := func(d Describer) []string {
		o, ok := d("Contact")
		if !ok {
			t.Fatal("no Contact")
		}
		return LookupTargets(o, d)
	}
	all := contactOf(testDescriber(nil, nil))
	if !slices.Contains(all, "Account") || !slices.Contains(all, "User") || slices.Contains(all, "Contact") {
		t.Fatal("targets", all)
	}
	for i, name := range all {
		if slices.Index(all, name) != i {
			t.Fatal("repeated", name, all)
		}
	}
	if got := contactOf(testDescriber([]string{"Account"}, nil)); slices.Contains(got, "Account") || !slices.Contains(got, "User") {
		t.Fatal("hidden target", got)
	}
	if got := contactOf(testDescriber(nil, []string{"Contact.AccountId"})); slices.Contains(got, "Account") {
		t.Fatal("hidden lookup field", got)
	}
}

func TestRecordUIBody(t *testing.T) {
	t.Parallel()
	recs := map[string]Record{"001000000000001AAA": {"apiName": "Account"}}
	infos := map[string]any{"Account": map[string]any{"apiName": "Account"}}
	layouts := map[string]any{"Account": map[string]any{}}
	a, b := RecordUI(recs, infos, layouts), RecordUI(recs, infos, layouts)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("equal input, different body")
	}
	tag, _ := a["eTag"].(string)
	if len(tag) != 64 || len(a) != 5 || !reflect.DeepEqual(a["layoutUserStates"], map[string]any{}) {
		t.Fatal(a)
	}
	other := RecordUI(map[string]Record{"001000000000001AAA": {"apiName": "Contact"}}, infos, layouts)
	if other["eTag"] == tag {
		t.Fatal("different input, same eTag")
	}
}
