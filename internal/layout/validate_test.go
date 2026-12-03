package layout_test

import (
	"errors"
	"salescompel/internal/contract"
	"salescompel/internal/layout"
	"salescompel/internal/metadata"
	"testing"
)

func TestValidate(t *testing.T) {
	s := metadata.Snapshot{Objects: metadata.StandardObjects()}
	for _, object := range []string{"Account", "Contact", "Opportunity", "Lead"} {
		if e := layout.Validate(s, object, layout.DefaultBody(object)); e != nil {
			t.Fatal(e)
		}
	}
	cases := []struct {
		name   string
		change func(*layout.Body)
	}{
		{"unknown field", func(b *layout.Body) { b.Detail[0].Rows[0][0] = "Missing" }},
		{"unknown relationship", func(b *layout.Body) { b.Related[0].Relationship = "Missing" }},
		{"zero columns", func(b *layout.Body) { b.Detail[0].Columns = 0 }},
		{"three columns", func(b *layout.Body) { b.Detail[0].Columns = 3 }},
		{"long row", func(b *layout.Body) { b.Detail[0].Rows[0] = []string{"Name", "Phone", "Website"} }},
		{"duplicate field", func(b *layout.Body) { b.Detail[1].Rows[0][0] = "Name" }},
		{"duplicate edit field", func(b *layout.Body) { b.Edit = []layout.Section{b.Detail[0], b.Detail[0]} }},
		{"zero limit", func(b *layout.Body) { b.Related[0].Limit = 0 }},
		{"large limit", func(b *layout.Body) { b.Related[0].Limit = 51 }},
		{"child column", func(b *layout.Body) { b.Related[0].Columns = []string{"Website"} }},
		{"child sort", func(b *layout.Body) { b.Related[0].Sort = "Website" }},
		{"version", func(b *layout.Body) { b.Version = 2 }},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			b := layout.DefaultBody("Account")
			tt.change(&b)
			e := layout.Validate(s, "Account", b)
			var ce *contract.APIError
			if !errors.As(e, &ce) || ce.Code != "INVALID_LAYOUT" {
				t.Fatalf("want INVALID_LAYOUT, got %v", e)
			}
		})
	}
	b := layout.DefaultBody("Account")
	b.Edit = b.Detail
	if e := layout.Validate(s, "Account", b); e != nil {
		t.Fatal("same field in detail and edit is valid:", e)
	}
	if e := layout.Validate(s, "Missing", b); e == nil {
		t.Fatal("unknown object accepted")
	}
}
