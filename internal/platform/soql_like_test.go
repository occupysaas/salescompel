package platform

import (
	"context"
	"strings"
	"testing"
)

// TestLikeBackslashEscapes distinguishes a literal backslash before a wildcard
// (`\\%`) from an escaped literal wildcard (`\%`). spec: soql-03
func TestLikeBackslashEscapes(t *testing.T) {
	f := newTypedFixture(t)
	s, p := f.s, f.p
	ctx := context.Background()
	for _, txt := range []string{"a%", `a\zz`, `a\%x`} {
		if _, err := s.Create(ctx, p, "Item__c", map[string]any{"Txt__c": txt}); err != nil {
			t.Fatal(err)
		}
	}

	// 'a\%' is an escaped literal percent: only "a%" matches.
	res := soqlQuery(t, s, p, `SELECT Id FROM Item__c WHERE Txt__c LIKE 'a\%'`)
	if res.TotalSize != 1 {
		t.Fatalf("LIKE escaped percent = %d, want 1", res.TotalSize)
	}

	// 'a\\%' is a literal backslash followed by the wildcard: both rows that
	// start with "a\" match, and "a%" does not.
	res = soqlQuery(t, s, p, `SELECT Id FROM Item__c WHERE Txt__c LIKE 'a\\%'`)
	if res.TotalSize != 2 {
		t.Fatalf("LIKE literal backslash + wildcard = %d, want 2", res.TotalSize)
	}
}

// TestNonLikeBackslashIsLiteral checks that wildcard escapes are interpreted
// only by LIKE: equality keeps the literal backslash and percent from the
// source text. spec: soql-03
func TestNonLikeBackslashIsLiteral(t *testing.T) {
	f := newTypedFixture(t)
	s, p := f.s, f.p
	ctx := context.Background()
	for _, txt := range []string{`a\%x`, "a%x"} {
		if _, err := s.Create(ctx, p, "Item__c", map[string]any{"Txt__c": txt}); err != nil {
			t.Fatal(err)
		}
	}
	res := soqlQuery(t, s, p, `SELECT Txt__c FROM Item__c WHERE Txt__c = 'a\%x'`)
	if res.TotalSize != 1 || res.Records[0]["Txt__c"] != `a\%x` {
		t.Fatalf("equality with literal backslash = %#v, want exactly a\\%%x", res.Records)
	}
}

// TestOrderByTextMatchesReference pins text ORDER BY to the order the
// reference org returned on 2026-12-12 (#64): ASCII case ignored, other
// characters by code point, whatever the database collation. Values whose
// relative order the org left arbitrary (exact case duplicates) and the "_"
// prefix (gap) are left out.
func TestOrderByTextMatchesReference(t *testing.T) {
	f := newTypedFixture(t)
	ctx := context.Background()
	want := []string{"-dash", "10 Items", "9 Items", "a b", "acao", "ação", "banana", "eclair",
		"emile", "Ender", "omega", "Oz", "ss", "sz", "Zebra", "Zz", "Æther", "Émile", "Ölberg", "ß",
		"éclair", "Ωmega", "日本"}
	for i := len(want) - 1; i >= 0; i-- {
		if _, err := f.s.Create(ctx, f.p, "Item__c", map[string]any{"Txt__c": want[i]}); err != nil {
			t.Fatal(err)
		}
	}
	res := soqlQuery(t, f.s, f.p, `SELECT Txt__c FROM Item__c ORDER BY Txt__c`)
	var got []string
	for _, r := range res.Records {
		got = append(got, r["Txt__c"].(string))
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("order:\n got %q\nwant %q", got, want)
	}
}
