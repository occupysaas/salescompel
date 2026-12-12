// Package demand ranks roadmap items by what people's dry-run reports say
// they need, so the order after the first release follows real orgs.
//
// Each shared dry-run summary is one org. An org needs a roadmap item when
// one of its reason codes (or standard object names) maps to that item. The
// ranking is greedy: at each step it picks the item that fully unblocks the
// most orgs per plan of estimated cost, given the items already picked.
package demand

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
)

//go:embed map.json
var mapJSON []byte

// Item is one roadmap §5 item with its estimated cost in plans.
type Item struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Plans []int  `json:"plans"` // [low, high]; nil when not estimated
}

// Map says which roadmap item each reason code or "code:Name" belongs to.
type Map struct {
	Items   []Item            `json:"items"`
	Codes   map[string]string `json:"codes"`
	Names   map[string]string `json:"names"`
	Shown   []string          `json:"shown"`   // reported as unmapped needs
	Ignored []string          `json:"ignored"` // not a missing feature
}

// LoadMap returns the embedded mapping.
func LoadMap() (Map, error) {
	var m Map
	if err := json.Unmarshal(mapJSON, &m); err != nil {
		return Map{}, err
	}
	return m, nil
}

// Summary is the "Share this summary" block of a dry-run report.
type Summary struct {
	Verdict        string                    `json:"verdict"`
	Shareable      map[string]int            `json:"shareable"`
	ShareableNames map[string]map[string]int `json:"shareableNames"`
}

var fenced = regexp.MustCompile("(?s)```(?:json)?\\s*(\\{.*?\\})\\s*```")

// ParseSummary finds the first fenced JSON block holding a shareable map.
func ParseSummary(body string) (Summary, bool) {
	for _, m := range fenced.FindAllStringSubmatch(body, -1) {
		var s Summary
		if json.Unmarshal([]byte(m[1]), &s) == nil && s.Shareable != nil {
			return s, true
		}
	}
	return Summary{}, false
}

// Needs returns the roadmap items an org needs and the unmapped needs
// ("code" or "code:Name") it reports, both sorted.
func (m Map) Needs(s Summary) (items, unmapped []string) {
	seenItem, seenOther := map[string]bool{}, map[string]bool{}
	for code, n := range s.Shareable {
		if n <= 0 {
			continue
		}
		if id, ok := m.Codes[code]; ok {
			seenItem[id] = true
			continue
		}
		names := s.ShareableNames[code]
		matched := false
		for name, k := range names {
			if k <= 0 {
				continue
			}
			if id, ok := m.Names[code+":"+name]; ok {
				seenItem[id] = true
			} else {
				seenOther[code+":"+name] = true
			}
			matched = true
		}
		if !matched && slices.Contains(m.Shown, code) {
			seenOther[code] = true
		}
	}
	for id := range seenItem {
		items = append(items, id)
	}
	for k := range seenOther {
		unmapped = append(unmapped, k)
	}
	sort.Strings(items)
	sort.Strings(unmapped)
	return items, unmapped
}

// Row is one ranked roadmap item.
type Row struct {
	Item      Item
	Orgs      int     // orgs that need it
	Unblocked int     // orgs fully unblocked when built in this order
	Votes     int     // 👍 on the item's roadmap issue
	Ratio     float64 // Unblocked per plan (midpoint); 0 when not estimated
}

// Rank orders the items. orgs holds each org's needed item ids; votes is
// keyed by item id. Items with no estimate go last, by orgs then votes.
func (m Map) Rank(orgs [][]string, votes map[string]int) []Row {
	need := map[string]int{}
	for _, o := range orgs {
		for _, id := range o {
			need[id]++
		}
	}
	done := map[string]bool{}
	covered := func(o []string) bool {
		for _, id := range o {
			if !done[id] {
				return false
			}
		}
		return true
	}
	var out []Row
	left := append([]Item(nil), m.Items...)
	for len(left) > 0 {
		best, bestRow := -1, Row{}
		for i, it := range left {
			r := Row{Item: it, Orgs: need[it.ID], Votes: votes[it.ID]}
			done[it.ID] = true
			for _, o := range orgs {
				if covered(o) {
					r.Unblocked++
				}
			}
			delete(done, it.ID)
			for _, o := range orgs {
				if covered(o) {
					r.Unblocked--
				}
			}
			if len(it.Plans) == 2 {
				r.Ratio = float64(r.Unblocked) / (float64(it.Plans[0]+it.Plans[1]) / 2)
			}
			if best < 0 || better(r, bestRow) {
				best, bestRow = i, r
			}
		}
		out = append(out, bestRow)
		done[bestRow.Item.ID] = true
		left = append(left[:best], left[best+1:]...)
	}
	return out
}

// better compares estimated items by unblock ratio, then demand per plan,
// then votes per plan; unestimated items always sort after estimated ones.
func better(a, b Row) bool {
	ea, eb := len(a.Item.Plans) == 2, len(b.Item.Plans) == 2
	if ea != eb {
		return ea
	}
	if a.Ratio != b.Ratio {
		return a.Ratio > b.Ratio
	}
	cost := func(r Row) float64 {
		if len(r.Item.Plans) != 2 {
			return 1
		}
		return float64(r.Item.Plans[0]+r.Item.Plans[1]) / 2
	}
	if x, y := float64(a.Orgs)/cost(a), float64(b.Orgs)/cost(b); x != y {
		return x > y
	}
	return float64(a.Votes)/cost(a) > float64(b.Votes)/cost(b)
}

// PlansText formats an item's plan range.
func (i Item) PlansText() string {
	if len(i.Plans) != 2 {
		return "not estimated"
	}
	return fmt.Sprintf("%d–%d", i.Plans[0], i.Plans[1])
}
