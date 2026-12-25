package uiapi

import (
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func TestParseRecordParams(t *testing.T) {
	t.Parallel()
	view := []string{"View"}
	full := []string{"Full"}
	name := []string{"Contact.Name"}
	cases := []struct {
		name    string
		q       url.Values
		want    RecordParams
		code    string // empty: success
		message string
	}{
		{name: "nothing selected", q: url.Values{}, code: codeInput, message: msgSelection},
		{name: "only formFactor", q: url.Values{"formFactor": {"Large"}}, code: codeInput, message: msgSelection},
		{name: "only empty fields", q: url.Values{"fields": {""}}, code: codeInput, message: msgSelection},
		{name: "compact refused", q: url.Values{"layoutTypes": {"Compact"}}, code: codeIllegal, message: msgIllegal},
		{name: "compact beside full refused", q: url.Values{"layoutTypes": {"Full,Compact"}}, code: codeIllegal, message: msgIllegal},
		{name: "full alone views", q: url.Values{"layoutTypes": {"full"}}, want: RecordParams{LayoutTypes: full, Modes: view}},
		{name: "full deduped", q: url.Values{"layoutTypes": {"Full,FULL", "full"}}, want: RecordParams{LayoutTypes: full, Modes: view}},
		{name: "empty modes view", q: url.Values{"layoutTypes": {"Full"}, "modes": {""}}, want: RecordParams{LayoutTypes: full, Modes: view}},
		{name: "modes in order", q: url.Values{"layoutTypes": {"Full"}, "modes": {"Edit,View"}}, want: RecordParams{LayoutTypes: full, Modes: []string{"Edit", "View"}}},
		{name: "modes canonical and deduped", q: url.Values{"layoutTypes": {"Full"}, "modes": {"edit,EDIT", "create"}}, want: RecordParams{LayoutTypes: full, Modes: []string{"Edit", "Create"}}},
		{name: "unknown mode refused", q: url.Values{"layoutTypes": {"Full"}, "modes": {"Bogus"}}, code: codeIllegal, message: msgIllegal},
		{name: "empty mode element refused", q: url.Values{"layoutTypes": {"Full"}, "modes": {"View,"}}, code: codeIllegal, message: msgIllegal},
		{name: "modes ignored without layoutTypes", q: url.Values{"fields": name, "modes": {"Edit"}}, want: RecordParams{Fields: name}},
		{name: "unknown mode ignored without layoutTypes", q: url.Values{"fields": name, "modes": {"Bogus"}}, want: RecordParams{Fields: name}},
		{name: "childRelationships refused", q: url.Values{"fields": name, "childRelationships": {"Contact.Cases"}}, code: codeIllegal, message: msgIllegal},
		{name: "empty childRelationships refused", q: url.Values{"fields": name, "childRelationships": {""}}, code: codeIllegal, message: msgIllegal},
		{name: "pageSize refused", q: url.Values{"fields": name, "pageSize": {"5"}}, code: codeIllegal, message: msgIllegal},
		{name: "empty pageSize refused", q: url.Values{"fields": name, "pageSize": {""}}, code: codeIllegal, message: msgIllegal},
		{name: "updateMru true", q: url.Values{"fields": name, "updateMru": {"true"}}, want: RecordParams{Fields: name, UpdateMRU: true}},
		{name: "updateMru TRUE", q: url.Values{"fields": name, "updateMru": {"TRUE"}}, want: RecordParams{Fields: name, UpdateMRU: true}},
		{name: "updateMru false", q: url.Values{"fields": name, "updateMru": {"false"}}, want: RecordParams{Fields: name}},
		{name: "updateMru absent", q: url.Values{"fields": name}, want: RecordParams{Fields: name}},
		{name: "updateMru yes refused", q: url.Values{"fields": name, "updateMru": {"yes"}}, code: codeIllegal, message: msgIllegal},
		{name: "updateMru empty refused", q: url.Values{"fields": name, "updateMru": {""}}, code: codeIllegal, message: msgIllegal},
		{
			name: "repeated fields combined",
			q:    url.Values{"fields": {"Contact.Name", "", "Contact.Email,Contact.Account.Name"}, "optionalFields": {"Contact.Phone"}},
			want: RecordParams{Fields: []string{"Contact.Name", "Contact.Email", "Contact.Account.Name"}, Optional: []string{"Contact.Phone"}},
		},
		{name: "duplicates kept", q: url.Values{"fields": {"Contact.Name,Contact.Name"}}, want: RecordParams{Fields: []string{"Contact.Name", "Contact.Name"}}},
		{name: "optional alone", q: url.Values{"fields": {""}, "optionalFields": name}, want: RecordParams{Optional: name}},
		{name: "formFactor ignored", q: url.Values{"fields": name, "formFactor": {"Large"}}, want: RecordParams{Fields: name}},
		{name: "empty field element refused", q: url.Values{"fields": {"Contact.Name,,Contact.Email"}}, code: codeIllegal, message: msgIllegal},
		{name: "trailing comma refused", q: url.Values{"fields": {"Contact.Name,"}}, code: codeIllegal, message: msgIllegal},
		{name: "bare field refused", q: url.Values{"fields": {"Name"}}, code: codeIllegal, message: msgIllegal},
		{name: "quote refused", q: url.Values{"optionalFields": {"Contact.Name'"}}, code: codeIllegal, message: msgIllegal},
		{name: "space refused", q: url.Values{"fields": {"Contact. Name"}}, code: codeIllegal, message: msgIllegal},
		{name: "six hops refused", q: url.Values{"fields": {"Contact.Account.Parent.Parent.Parent.Parent.Parent.Name"}}, code: codeIllegal, message: msgTooMany},
		{
			name: "entry limit split across lists",
			q:    url.Values{"fields": {strings.Join(repeated("Contact.Name", 600), ",")}, "optionalFields": {strings.Join(repeated("Contact.Email", MaxFieldEntries-600), ",")}},
			want: RecordParams{Fields: repeated("Contact.Name", 600), Optional: repeated("Contact.Email", MaxFieldEntries-600)},
		},
		{
			name:    "entry limit split across lists plus one",
			q:       url.Values{"fields": {strings.Join(repeated("Contact.Name", 600), ",")}, "optionalFields": {strings.Join(repeated("Contact.Email", MaxFieldEntries-599), ",")}},
			code:    codeIllegal,
			message: msgTooMany,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, err := ParseRecordParams(c.q)
			if c.code != "" {
				wantAPIError(t, err, http.StatusBadRequest, c.code, c.message)
				return
			}
			if err != nil {
				t.Fatalf("ParseRecordParams: %v", err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("ParseRecordParams = %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestParseFieldList(t *testing.T) {
	t.Parallel()
	if got, err := ParseFieldList(nil); got != nil || err != nil {
		t.Fatalf("ParseFieldList(nil) = %v, %v; want nil, nil", got, err)
	}
	if got, err := ParseFieldList([]string{"", ""}); got != nil || err != nil {
		t.Fatalf("ParseFieldList(empty values) = %v, %v; want nil, nil", got, err)
	}
	for _, bad := range []string{",", ".", "Contact.", ".Name", "Contact..Name", "1Contact.Name", "Contact._Name", "Contact.Na-me", "Contact.Namé"} {
		_, err := ParseFieldList([]string{bad})
		wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgIllegal)
	}
}

var identifierPath = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$`)

func FuzzParseFieldList(f *testing.F) {
	for _, seed := range [][2]string{
		{"Contact.Name", ""},
		{"a,,b", ""},
		{"Contact.Name'); DROP", "Contact.Id"},
		{"Contact.Account.Owner.Email,Contact.Id", ""},
		{"", "Contact.Name,Contact.Email"},
		{"Contact.Account.Parent.Parent.Parent.Parent.Parent.Name", ""},
		{"Contact.Name,", "x.y"},
	} {
		f.Add(seed[0], seed[1])
	}
	f.Fuzz(func(t *testing.T, a, b string) {
		values := []string{a, b}
		names, err := ParseFieldList(values)
		if err != nil {
			if names != nil {
				t.Fatalf("names %q returned with error %v", names, err)
			}
			return
		}
		if len(names) > MaxFieldEntries {
			t.Fatalf("%d names, more than %d", len(names), MaxFieldEntries)
		}
		for _, name := range names {
			if !identifierPath.MatchString(name) {
				t.Fatalf("name %q passed outside the identifier grammar", name)
			}
			if n := strings.Count(name, ".") + 1; n < 2 || n > MaxHops+2 {
				t.Fatalf("name %q has %d segments", name, n)
			}
		}
		var nonEmpty []string
		for _, v := range values {
			if v != "" {
				nonEmpty = append(nonEmpty, v)
			}
		}
		if got, want := strings.Join(names, ","), strings.Join(nonEmpty, ","); got != want {
			t.Fatalf("joined names %q, want %q", got, want)
		}
	})
}

func TestLimits(t *testing.T) {
	t.Parallel()
	base := "003000000000001"
	id := base + "AAA"
	ids, err := ParseIDs(strings.Join(repeated(base, MaxRecordIDs), ","), MaxRecordIDs)
	if err != nil || len(ids) != MaxRecordIDs || ids[0] != id || ids[MaxRecordIDs-1] != id {
		t.Fatalf("ParseIDs(%d ids) = %d ids, %v", MaxRecordIDs, len(ids), err)
	}
	_, err = ParseIDs(strings.Join(repeated(base, MaxRecordIDs+1), ","), MaxRecordIDs)
	wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgTooMany)

	names, err := ParseObjectNames(strings.Join(repeated("Account", MaxObjectNames), ","))
	if err != nil || len(names) != MaxObjectNames {
		t.Fatalf("ParseObjectNames(%d names) = %d names, %v", MaxObjectNames, len(names), err)
	}
	_, err = ParseObjectNames(strings.Join(repeated("Account", MaxObjectNames+1), ","))
	wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgTooMany)

	q := url.Values{"fields": {strings.Join(repeated("Contact.Name", MaxFieldEntries), ",")}}
	if p, err := ParseRecordParams(q); err != nil || len(p.Fields) != MaxFieldEntries {
		t.Fatalf("ParseRecordParams(%d entries) = %d fields, %v", MaxFieldEntries, len(p.Fields), err)
	}
	q = url.Values{"fields": {strings.Join(repeated("Contact.Name", MaxFieldEntries+1), ",")}}
	_, err = ParseRecordParams(q)
	wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgTooMany)
	q = url.Values{"fields": repeated("Contact.Name", MaxFieldEntries+1)}
	_, err = ParseRecordParams(q)
	wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgTooMany)
}

func TestParseObjectNames(t *testing.T) {
	t.Parallel()
	got, err := ParseObjectNames("Account,contact,Account,Nope__c")
	if err != nil || !reflect.DeepEqual(got, []string{"Account", "contact", "Account", "Nope__c"}) {
		t.Fatalf("ParseObjectNames = %q, %v", got, err)
	}
	for _, bad := range []string{"", ",", "Account,", ",Account", "Account,,Contact"} {
		_, err := ParseObjectNames(bad)
		wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgIllegal)
	}
}
