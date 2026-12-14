package demand

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Issue is the subset of `gh issue list --json number,body,reactionGroups`
// the tally reads.
type Issue struct {
	Number         int    `json:"number"`
	Body           string `json:"body"`
	ReactionGroups []struct {
		Content string `json:"content"`
		Users   struct {
			TotalCount int `json:"totalCount"`
		} `json:"users"`
	} `json:"reactionGroups"`
}

var itemMarker = regexp.MustCompile(`<!--\s*roadmap-item:\s*([0-9a-z]+)\s*-->`)

// Votes counts 👍 per roadmap item from issues carrying a roadmap-item marker.
func Votes(issues []Issue) map[string]int {
	out := map[string]int{}
	for _, is := range issues {
		m := itemMarker.FindStringSubmatch(is.Body)
		if m == nil {
			continue
		}
		for _, g := range is.ReactionGroups {
			if g.Content == "THUMBS_UP" {
				out[m[1]] += g.Users.TotalCount
			}
		}
	}
	return out
}

// Markdown renders the ranking from dry-run report issues and roadmap issues.
func (m Map) Markdown(reports, roadmap []Issue) string {
	var orgs [][]string
	other := map[string]int{}
	skipped := 0
	for _, is := range reports {
		s, ok := ParseSummary(is.Body)
		if !ok {
			skipped++
			continue
		}
		items, unmapped := m.Needs(s)
		orgs = append(orgs, items)
		for _, k := range unmapped {
			other[k]++
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Roadmap demand\n\n%d dry-run reports", len(orgs))
	if skipped > 0 {
		fmt.Fprintf(&b, " (%d issues without a summary block skipped)", skipped)
	}
	b.WriteString(". Ranked by orgs fully unblocked per plan, building in this order.\n\n")
	b.WriteString("| Rank | Item | Orgs needing it | Unblocked in order | 👍 | Plans | Unblocked per plan |\n")
	b.WriteString("| ---: | --- | ---: | ---: | ---: | --- | ---: |\n")
	for i, r := range m.Rank(orgs, Votes(roadmap)) {
		ratio := "—"
		if len(r.Item.Plans) == 2 {
			ratio = fmt.Sprintf("%.2f", r.Ratio)
		}
		fmt.Fprintf(&b, "| %d | %s. %s | %d | %d | %d | %s | %s |\n",
			i+1, r.Item.ID, r.Item.Title, r.Orgs, r.Unblocked, r.Votes, r.Item.PlansText(), ratio)
	}
	if len(other) > 0 {
		b.WriteString("\n## Needs with no roadmap item\n\nThese may need a new item or a line in `internal/demand/map.json`.\n\n| Need | Orgs |\n| --- | ---: |\n")
		keys := make([]string, 0, len(other))
		for k := range other {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			if other[keys[i]] != other[keys[j]] {
				return other[keys[i]] > other[keys[j]]
			}
			return keys[i] < keys[j]
		})
		for _, k := range keys {
			fmt.Fprintf(&b, "| `%s` | %d |\n", plainKey(k), other[k])
		}
	}
	return b.String()
}

const maxKeyLength = 100

// plainKey makes a need from a public issue body safe to print in a Markdown
// code span and a terminal. Codes and API names hold only these characters, so
// a real need is unchanged.
func plainKey(k string) string {
	if len(k) > maxKeyLength {
		k = k[:maxKeyLength]
	}
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', strings.ContainsRune("_-:.", r):
			return r
		}
		return '?'
	}, k)
}
