package dryrun

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

var headlines = map[string]string{
	"ready":             "Ready: nothing blocks the import.",
	"readyWithWarnings": "Ready with warnings: the import can run, but some things will not behave as in Salesforce.",
	"blocked":           "Blocked: fix the blockers before importing.",
	"invalid":           "Invalid input: part of the input could not be read.",
}

func codeLink(commit, code string) string {
	if commit == "" {
		commit = "main"
	}
	return fmt.Sprintf("https://github.com/occupysaas/salescompel/blob/%s/docs/migration/dry-run-codes.md#%s", commit, code)
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func describe(it Item, commit string) string {
	var b strings.Builder
	b.WriteString("- ")
	if it.Code != "" {
		fmt.Fprintf(&b, "[%s](%s) ", it.Code, codeLink(commit, it.Code))
	}
	label := strings.TrimSpace(it.Type + " " + it.Name)
	if label != "" {
		fmt.Fprintf(&b, "`%s` ", oneLine(label))
	}
	b.WriteString(oneLine(it.Message))
	if it.Rows != nil {
		fmt.Fprintf(&b, " Rows: %d.", *it.Rows)
	}
	if it.NotEvaluated > 0 {
		fmt.Fprintf(&b, " Not evaluated: %d.", it.NotEvaluated)
	}
	if len(it.ExampleIDs) > 0 {
		fmt.Fprintf(&b, " Example IDs: %s.", strings.Join(it.ExampleIDs, ", "))
	}
	if len(it.Lines) > 0 {
		parts := make([]string, len(it.Lines))
		for i, n := range it.Lines {
			parts[i] = fmt.Sprint(n)
		}
		fmt.Fprintf(&b, " First lines: %s.", strings.Join(parts, ", "))
	}
	if it.Line != nil {
		fmt.Fprintf(&b, " Line %d.", *it.Line)
	}
	b.WriteString("\n")
	return b.String()
}

// collapse writes one line per area and type with item and row counts.
func collapse(w io.Writer, items []Item) {
	type group struct{ area, typ string }
	var order []group
	n, rows := map[group]int{}, map[group]int{}
	for _, it := range items {
		g := group{it.Area, it.Type}
		if n[g] == 0 {
			order = append(order, g)
		}
		n[g]++
		if it.Rows != nil {
			rows[g] += *it.Rows
		}
	}
	for _, g := range order {
		fmt.Fprintf(w, "- %s: %d %s", g.area, n[g], g.typ)
		if rows[g] > 0 {
			fmt.Fprintf(w, ", %d rows", rows[g])
		}
		fmt.Fprintln(w)
	}
}

// WriteMarkdown writes the report for people. commit selects the docs
// version the code links point to; empty means main.
func (r Report) WriteMarkdown(w io.Writer, commit string) error {
	var b strings.Builder
	fmt.Fprintf(&b, "# Import dry run\n\n%s\n\n| Count | Value |\n| --- | ---: |\n", headlines[r.Verdict])
	for _, k := range []string{"supported", "storedNotEnforced", "absent", "inaccessible", "unsupported", "invalid", "blocker", "warning", "info"} {
		fmt.Fprintf(&b, "| %s | %d |\n", k, r.Counts[k])
	}
	var blockers, invalid, warnings, supported, notes []Item
	for _, it := range r.Items {
		switch {
		case it.Classification == Invalid:
			invalid = append(invalid, it)
		case it.Severity == Blocker:
			blockers = append(blockers, it)
		case it.Severity == Warning:
			warnings = append(warnings, it)
		case it.Classification == Supported:
			supported = append(supported, it)
		default:
			notes = append(notes, it)
		}
	}
	list := func(heading string, items []Item) {
		fmt.Fprintf(&b, "\n## %s\n\n", heading)
		if len(items) == 0 {
			b.WriteString("None.\n")
		}
		for _, it := range items {
			b.WriteString(describe(it, commit))
		}
	}
	list("Blockers", blockers)
	if len(invalid) > 0 {
		list("Invalid input", invalid)
	}
	list("Warnings", warnings)
	b.WriteString("\n## Supported\n\n")
	if len(supported) == 0 {
		b.WriteString("None.\n")
	}
	var plain []Item
	for _, it := range supported {
		if it.Type == "ValidationRule" {
			b.WriteString(describe(it, commit))
		} else {
			plain = append(plain, it)
		}
	}
	collapse(&b, plain)
	if len(notes) > 0 {
		b.WriteString("\n## Notes\n\n")
		collapse(&b, notes)
	}
	summary, err := json.MarshalIndent(struct {
		Verdict        string                    `json:"verdict"`
		Counts         map[string]int            `json:"counts"`
		Shareable      map[string]int            `json:"shareable"`
		ShareableNames map[string]map[string]int `json:"shareableNames"`
	}{r.Verdict, r.Counts, r.Shareable, r.ShareableNames}, "", "  ")
	if err != nil {
		return err
	}
	fmt.Fprintf(&b, "\n## Share this summary\n\nThis holds counts and standard Salesforce object and metadata type names only: no custom names, paths or values. Paste it into a [dry-run blockers issue](https://github.com/occupysaas/salescompel/issues/new?template=dry-run-blockers.yml) to tell the project what to build next.\n\n```json\n%s\n```\n", summary)
	_, err = io.WriteString(w, b.String())
	return err
}
