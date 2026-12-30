package listviews

import (
	"fmt"
	"strings"
	"testing"

	"salescompel/internal/soql"
)

// recentIDs are n Opportunity ids of the stored 18-character form.
func recentIDs(n int) []string {
	ids := make([]string, n)
	for i := range ids {
		ids[i] = fmt.Sprintf("006%012dAAA", i+1)
	}
	return ids
}

func recentView(ids []string) View {
	v := validView()
	v.Builtin, v.RecentIDs = "Recent", ids
	return v
}

// parsedTemplate parses the query Compile writes for RecentTemplate of v.
func parsedTemplate(t *testing.T, v View) *soql.Query {
	t.Helper()
	text, e := Compile(filterObject(), RecentTemplate(v), "005000000000001AAA", nil)
	if e != nil {
		t.Fatal(e)
	}
	q, e := soql.Parse(text)
	if e != nil {
		t.Fatal(e)
	}
	return q
}

func TestRecentTemplateKeepsTheNewestID(t *testing.T) {
	t.Parallel()
	ids := recentIDs(3)
	if got := RecentTemplate(recentView(ids)).RecentIDs; len(got) != 1 || got[0] != ids[0] {
		t.Fatal(got)
	}
	one := recentView(ids[:1])
	if got := RecentTemplate(one).RecentIDs; len(got) != 1 {
		t.Fatal(got)
	}
	other := validView()
	other.RecentIDs = ids
	if got := RecentTemplate(other).RecentIDs; len(got) != 3 {
		t.Fatal("a view other than Recent changed", got)
	}
}

func TestExpandRecentPutsEveryIDInTheTree(t *testing.T) {
	t.Parallel()
	// 200 ids, the Recent list's cap, take more than SOQL's 4,000 characters
	// of WHERE clause as text.
	ids := recentIDs(200)
	full, e := Compile(filterObject(), recentView(ids), "005000000000001AAA", nil)
	if e != nil {
		t.Fatal(e)
	}
	if _, e := soql.Parse(full); e != nil {
		t.Fatal(e)
	}
	at := strings.Index(full, " WHERE ")
	if at < 0 || len(full)-at <= 4000 {
		t.Fatalf("the WHERE text of 200 ids is not over 4,000 characters: %q", full)
	}
	q := parsedTemplate(t, recentView(ids))
	if e := ExpandRecent(q, ids); e != nil {
		t.Fatal(e)
	}
	in, ok := q.Where.(*soql.In)
	if !ok || len(in.Values) != 200 {
		t.Fatalf("%#v", q.Where)
	}
	for i, l := range in.Values {
		if l.Kind != soql.LitString || l.Text != ids[i] || l.Pattern != ids[i] {
			t.Fatalf("value %d: %#v", i, l)
		}
	}
}

func TestExpandRecentBesideOtherConditions(t *testing.T) {
	t.Parallel()
	ids := recentIDs(2)
	v := recentView(ids)
	v.FilterScope = "Mine"
	v.Filters = []Filter{{"Name", "equals", ids[0]}}
	q := parsedTemplate(t, v)
	if e := ExpandRecent(q, ids); e != nil {
		t.Fatal(e)
	}
	and, ok := q.Where.(*soql.And)
	if !ok {
		t.Fatalf("%#v", q.Where)
	}
	lists := 0
	for _, item := range and.Items {
		if in, ok := item.(*soql.In); ok {
			lists++
			if len(in.Values) != 2 {
				t.Fatalf("%#v", in)
			}
		}
	}
	if lists != 1 {
		t.Fatal(lists)
	}
}

func TestExpandRecentFailsClosed(t *testing.T) {
	t.Parallel()
	ids := recentIDs(3)
	for name, tc := range map[string]struct {
		q   func(t *testing.T) *soql.Query
		ids []string
	}{
		"no query":    {func(*testing.T) *soql.Query { return nil }, ids},
		"no ids":      {func(t *testing.T) *soql.Query { return parsedTemplate(t, recentView(ids)) }, nil},
		"quote in id": {func(t *testing.T) *soql.Query { return parsedTemplate(t, recentView(ids)) }, append(ids[:1:1], "006000000000002'A)")},
		"short id":    {func(t *testing.T) *soql.Query { return parsedTemplate(t, recentView(ids)) }, append(ids[:1:1], "006")},
		"other first": {func(t *testing.T) *soql.Query { return parsedTemplate(t, recentView(ids)) }, ids[1:]},
		"not recent":  {func(t *testing.T) *soql.Query { return parsedTemplate(t, validView()) }, ids},
		"full list":   {func(t *testing.T) *soql.Query { q, _ := soql.Parse(mustCompile(t, recentView(ids))); return q }, ids},
		"two lists": {func(t *testing.T) *soql.Query {
			return mustParse(t, "SELECT Id FROM Opportunity WHERE Id IN ('"+ids[0]+"') AND Id IN ('"+ids[0]+"')")
		}, ids},
		"negated list": {func(t *testing.T) *soql.Query {
			return mustParse(t, "SELECT Id FROM Opportunity WHERE Id NOT IN ('"+ids[0]+"')")
		}, ids},
		"under an OR": {func(t *testing.T) *soql.Query {
			return mustParse(t, "SELECT Id FROM Opportunity WHERE Id IN ('"+ids[0]+"') OR Name = 'x'")
		}, ids},
	} {
		t.Run(name, func(t *testing.T) {
			if e := ExpandRecent(tc.q(t), tc.ids); e == nil {
				t.Fatal("expanded")
			}
		})
	}
}

func mustCompile(t *testing.T, v View) string {
	t.Helper()
	text, e := Compile(filterObject(), v, "005000000000001AAA", nil)
	if e != nil {
		t.Fatal(e)
	}
	return text
}

func mustParse(t *testing.T, text string) *soql.Query {
	t.Helper()
	q, e := soql.Parse(text)
	if e != nil {
		t.Fatal(e)
	}
	return q
}
