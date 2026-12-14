package demand

import (
	"slices"
	"strings"
	"testing"

	"salescompel/internal/dryrun"
)

// Every dry-run reason code must be mapped, shown or ignored, so a new code
// cannot silently drop out of the tally.
func TestMapCoversEveryCode(t *testing.T) {
	m, err := LoadMap()
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, it := range m.Items {
		ids[it.ID] = true
		if it.Plans != nil && (len(it.Plans) != 2 || it.Plans[0] > it.Plans[1] || it.Plans[0] <= 0) {
			t.Errorf("item %s plans %v", it.ID, it.Plans)
		}
	}
	for code := range dryrun.Codes {
		n := 0
		if _, ok := m.Codes[code]; ok {
			n++
		}
		if slices.Contains(m.Shown, code) {
			n++
		}
		if slices.Contains(m.Ignored, code) {
			n++
		}
		if n != 1 {
			t.Errorf("code %q is classified %d times, want exactly once", code, n)
		}
	}
	for code, id := range m.Codes {
		if _, ok := dryrun.Codes[code]; !ok || !ids[id] {
			t.Errorf("codes[%q] = %q: unknown code or item", code, id)
		}
	}
	for _, list := range [][]string{m.Shown, m.Ignored} {
		for _, code := range list {
			if _, ok := dryrun.Codes[code]; !ok {
				t.Errorf("unknown code %q", code)
			}
		}
	}
	for key, id := range m.Names {
		if !ids[id] {
			t.Errorf("names[%q] = %q: unknown item", key, id)
		}
	}
}

func TestParseSummary(t *testing.T) {
	body := "### Summary\n\n```json\n{\n  \"verdict\": \"blocked\",\n  \"counts\": {\"blocker\": 3},\n" +
		"  \"shareable\": {\"apex-not-run\": 3, \"object-absent\": 2},\n" +
		"  \"shareableNames\": {\"object-absent\": {\"Case\": 1, \"Asset\": 1}}\n}\n```\n\n### Edition\n\nEnterprise"
	s, ok := ParseSummary(body)
	if !ok || s.Verdict != "blocked" || s.Shareable["apex-not-run"] != 3 || s.ShareableNames["object-absent"]["Case"] != 1 {
		t.Fatalf("parse: %v %+v", ok, s)
	}
	if _, ok := ParseSummary("no block here\n```json\n{\"other\": 1}\n```"); ok {
		t.Fatal("parsed a block without shareable")
	}
	m, _ := LoadMap()
	items, unmapped := m.Needs(s)
	if !slices.Equal(items, []string{"14", "6"}) || !slices.Equal(unmapped, []string{"object-absent:Asset"}) {
		t.Fatalf("needs = %v, %v", items, unmapped)
	}
	// Ignored codes are not needs; shown codes without names are.
	items, unmapped = m.Needs(Summary{Shareable: map[string]int{"field-absent": 4, "security-not-enforced": 1}})
	if len(items) != 0 || !slices.Equal(unmapped, []string{"security-not-enforced"}) {
		t.Fatalf("needs = %v, %v", items, unmapped)
	}
}

func TestRankGreedyUnblocks(t *testing.T) {
	m := Map{Items: []Item{
		{ID: "cheap", Plans: []int{2, 2}},
		{ID: "pair", Plans: []int{4, 4}},
		{ID: "big", Plans: []int{10, 10}},
		{ID: "none", Plans: nil},
	}}
	orgs := [][]string{{"big"}, {"big"}, {"big"}, {"cheap"}, {"cheap", "pair"}, {"pair"}, {"none"}}
	rows := m.Rank(orgs, map[string]int{"none": 50})
	var order []string
	for _, r := range rows {
		order = append(order, r.Item.ID)
	}
	// cheap unblocks 1 org per 2 plans (0.5); pair then unblocks 2 per 4
	// (0.5, ahead of big's 0.3); big 3 per 10; the unestimated item is last
	// despite its votes.
	if !slices.Equal(order, []string{"cheap", "pair", "big", "none"}) {
		t.Fatalf("order = %v", order)
	}
	if rows[1].Unblocked != 2 || rows[1].Orgs != 2 || rows[2].Unblocked != 3 || rows[3].Votes != 50 {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestMarkdown(t *testing.T) {
	m, _ := LoadMap()
	reports := []Issue{
		{Number: 1, Body: "```json\n{\"verdict\":\"blocked\",\"shareable\":{\"formula-not-live\":7}}\n```"},
		{Number: 2, Body: "```json\n{\"verdict\":\"blocked\",\"shareable\":{\"object-absent\":1},\"shareableNames\":{\"object-absent\":{\"Contract\":1}}}\n```"},
		{Number: 3, Body: "I could not run it"},
	}
	roadmap := []Issue{{Number: 9, Body: "Vote here\n<!-- roadmap-item: 6 -->"}}
	roadmap[0].ReactionGroups = append(roadmap[0].ReactionGroups, struct {
		Content string `json:"content"`
		Users   struct {
			TotalCount int `json:"totalCount"`
		} `json:"users"`
	}{Content: "THUMBS_UP"})
	roadmap[0].ReactionGroups[0].Users.TotalCount = 4
	out := m.Markdown(reports, roadmap)
	for _, want := range []string{
		"2 dry-run reports (1 issues without a summary block skipped)",
		"| 1 | 1. Formulas, validation rules, rollups | 1 | 1 | 0 | 6–10 | 0.12 |",
		"| 4 | 25–48 |",
		"| `object-absent:Contract` | 1 |",
		"| 14. M10 tracks: Service Cloud and others | 0 | 0 | 0 | not estimated | — |",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

// Report bodies are public input: a name in one must not add Markdown, a table
// row or terminal codes to the output.
func TestMarkdownKeepsHostileNamesPlain(t *testing.T) {
	m, _ := LoadMap()
	name := "X` | 9 |\\n\\n[open](https://example.invalid) \\u001b[2J"
	long := strings.Repeat("a", 5000)
	out := m.Markdown([]Issue{{Number: 1, Body: "```json\n{\"shareable\":{\"object-absent\":2},\"shareableNames\":{\"object-absent\":{\"" +
		name + "\":1,\"" + long + "\":1,\"My_Obj__c\":1}}}\n```"}}, nil)
	_, needs, found := strings.Cut(out, "## Needs with no roadmap item")
	if !found {
		t.Fatalf("no needs in:\n%s", out)
	}
	for _, want := range []string{"| `object-absent:X????9?????open??https:??example.invalid????2J` | 1 |\n", "| `object-absent:My_Obj__c` | 1 |\n"} {
		if !strings.Contains(needs, want) {
			t.Errorf("missing %q in:\n%s", want, needs)
		}
	}
	if strings.ContainsAny(needs, "[]()\x1b") || strings.Contains(needs, strings.Repeat("a", 101)) {
		t.Errorf("unescaped name in:\n%s", needs)
	}
}
