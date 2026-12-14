package dryrun

import (
	"cmp"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"time"

	"salescompel/internal/bundle"
)

// Report is the dry-run result written as report.json.
type Report struct {
	Format             string              `json:"format"`
	Version            int                 `json:"version"`
	GeneratedAt        string              `json:"generatedAt"`
	SalesCompelVersion string              `json:"salescompelVersion"`
	Tenant             string              `json:"tenant"`
	Inputs             []bundle.SourceInfo `json:"inputs"`
	Verdict            string              `json:"verdict"`
	Counts             map[string]int      `json:"counts"`
	Items              []Item              `json:"items"`
	Shareable          map[string]int      `json:"shareable"`
	// ShareableNames counts, per reason code, the standard Salesforce object
	// or metadata type names behind it. Custom names (anything with an
	// underscore) never appear, so the block stays safe to post.
	ShareableNames map[string]map[string]int `json:"shareableNames"`
}

// Meta is what Build records besides the items.
type Meta struct {
	Now                     time.Time
	Version, Commit, Tenant string
	Inputs                  []bundle.SourceInfo
	MetadataGiven           bool
}

var classes = []Class{Supported, StoredNotEnforced, Absent, Inaccessible, Unsupported, Invalid}

// ProblemItems turns the bundle's problems into items. All are invalid
// blockers except folder-unknown, an unsupported warning.
func ProblemItems(ps []bundle.Problem) []Item {
	items := make([]Item, 0, len(ps))
	for _, p := range ps {
		it := Item{Area: "bundle", Path: p.Path, Classification: Invalid, Severity: Blocker, Code: p.Code, Message: p.Message, Lines: p.Rows}
		if strings.HasSuffix(strings.ToLower(p.Path), ".csv") {
			it.Area = "data"
		}
		if p.Code == "folder-unknown" {
			it.Classification, it.Severity = Unsupported, Warning
		}
		items = append(items, it)
	}
	return items
}

func severityRank(it Item) int {
	switch {
	case it.Classification == Invalid:
		return 0
	case it.Severity == Blocker:
		return 1
	case it.Severity == Warning:
		return 2
	}
	return 3
}

func areaRank(a string) int {
	if i := slices.Index([]string{"bundle", "metadata", "data", "file"}, a); i >= 0 {
		return i
	}
	return 4
}

func intOr(p *int) int {
	if p == nil {
		return -1
	}
	return *p
}

func compareItems(a, b Item) int {
	return cmp.Or(
		cmp.Compare(severityRank(a), severityRank(b)),
		cmp.Compare(areaRank(a.Area), areaRank(b.Area)),
		cmp.Compare(a.Type, b.Type), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Code, b.Code),
		cmp.Compare(a.Path, b.Path), cmp.Compare(a.Message, b.Message),
		cmp.Compare(intOr(a.Rows), intOr(b.Rows)), cmp.Compare(intOr(a.Line), intOr(b.Line)),
		cmp.Compare(intOr(a.Column), intOr(b.Column)), slices.Compare(a.Lines, b.Lines),
	)
}

// Build sorts the items, counts them and decides the verdict.
func Build(items []Item, meta Meta) Report {
	all := slices.Clone(items)
	if !meta.MetadataGiven {
		all = append(all, Item{Area: "metadata", Classification: Absent, Severity: Warning, Code: "metadata-missing", Message: Codes["metadata-missing"]})
	}
	slices.SortStableFunc(all, compareItems)
	if all == nil {
		all = []Item{}
	}
	r := Report{Format: "salescompel-dry-run-report", Version: 1, GeneratedAt: meta.Now.UTC().Format(time.RFC3339),
		SalesCompelVersion: meta.Version, Tenant: meta.Tenant, Inputs: meta.Inputs, Items: all,
		Counts: map[string]int{"blocker": 0, "warning": 0, "info": 0}, Shareable: map[string]int{}, ShareableNames: map[string]map[string]int{}}
	if r.Inputs == nil {
		r.Inputs = []bundle.SourceInfo{}
	}
	for _, c := range classes {
		r.Counts[string(c)] = 0
	}
	r.Verdict = "ready"
	for _, it := range all {
		r.Counts[string(it.Classification)]++
		r.Counts[string(it.Severity)]++
		if it.Severity == Blocker || it.Severity == Warning {
			r.Shareable[it.Code]++
			r.addShareableName(it)
		}
		switch {
		case it.Classification == Invalid:
			r.Verdict = "invalid"
		case it.Severity == Blocker && r.Verdict != "invalid":
			r.Verdict = "blocked"
		case it.Severity == Warning && r.Verdict == "ready":
			r.Verdict = "readyWithWarnings"
		}
	}
	return r
}

// WriteJSON writes the report as indented JSON.
func (r Report) WriteJSON(w io.Writer) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}

// ExitCode is 0 when ready, 2 when blocked and 3 when the input is invalid.
func (r Report) ExitCode() int {
	switch r.Verdict {
	case "invalid":
		return 3
	case "blocked":
		return 2
	}
	return 0
}

// namedCodes are the reason codes whose standard name tells the project which
// feature is missing; the value picks the item's field that holds the name.
var namedCodes = map[string]func(Item) string{
	"object-absent":     func(it Item) string { return it.Name },
	"type-not-reviewed": func(it Item) string { return it.Type },
}

// standardName accepts Salesforce-defined names only: letters and digits,
// no underscore, so custom objects, namespaces and fields are never shared.
func standardName(s string) bool {
	if s == "" || len(s) > 80 || !(s[0] >= 'A' && s[0] <= 'Z' || s[0] >= 'a' && s[0] <= 'z') {
		return false
	}
	for _, c := range s {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

func (r *Report) addShareableName(it Item) {
	pick, ok := namedCodes[it.Code]
	if !ok {
		return
	}
	name := pick(it)
	if !standardName(name) {
		return
	}
	if r.ShareableNames[it.Code] == nil {
		r.ShareableNames[it.Code] = map[string]int{}
	}
	r.ShareableNames[it.Code][name]++
}
