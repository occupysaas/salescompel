package search

import (
	"reflect"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
	"strings"
	"testing"
)

func TestDocument(t *testing.T) {
	for _, tc := range []struct {
		class FieldClass
		value string
		words []string
	}{
		{ClassEmail, "Jane.Roe@Acme.io", []string{"jane.roe@acme.io", "jane.roe", "acme.io", "jane", "roe", "acme", "io"}},
		{ClassEmail, "zeph.probe@example.com", []string{"zeph.probe@example.com", "zeph.probe", "example.com", "zeph", "probe", "example", "com"}},
		{ClassPhone, "(415) 555-0199", []string{"(415)", "555-0199", "4155550199", "415", "555", "0199", "5550199"}},
		{ClassPhone, "(555) 123-4567", []string{"(555)", "123-4567", "5551234567", "555", "123", "4567", "1234567"}},
		{ClassOther, "Mixed Words", []string{"mixed", "words"}},
	} {
		got := strings.Fields(Document(tc.class, tc.value))
		for _, word := range tc.words {
			found := false
			for _, v := range got {
				found = found || v == word
			}
			if !found {
				t.Errorf("Document(%q,%q)=%v missing %q", tc.class, tc.value, got, word)
			}
		}
	}
	if got := Document(ClassPhone, ""); got != "" {
		t.Fatal(got)
	}
}

func TestClassify(t *testing.T) {
	for _, name := range []string{"Name", "FirstName", "LastName"} {
		o := metadata.Object{Name: "Contact"}
		f := metadata.Field{Name: name, Type: "string", NameField: name == "Name"}
		if c, ok := Classify(o, f); !ok || c != ClassName {
			t.Fatal(name, c, ok)
		}
	}
	for _, tc := range []struct {
		kind  fieldtype.Kind
		class FieldClass
		ok    bool
	}{
		{fieldtype.Text, ClassOther, true}, {fieldtype.TextArea, ClassOther, true}, {fieldtype.Email, ClassEmail, true}, {fieldtype.Phone, ClassPhone, true}, {fieldtype.Url, ClassOther, true},
		{fieldtype.Currency, "", false}, {fieldtype.Date, "", false}, {fieldtype.Formula, "", false}, {fieldtype.LongTextArea, "", false}, {fieldtype.RichTextArea, "", false}, {fieldtype.Picklist, "", false}, {fieldtype.EncryptedText, "", false},
	} {
		f := metadata.Complete(metadata.Field{Options: metadata.Options{Kind: tc.kind}})
		c, ok := Classify(metadata.Object{Name: "Account"}, f)
		if !reflect.DeepEqual([]any{c, ok}, []any{tc.class, tc.ok}) {
			t.Errorf("%s: %q,%v", tc.kind, c, ok)
		}
	}
}
