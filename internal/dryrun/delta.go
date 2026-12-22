package dryrun

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"salescompel/internal/bundle"
)

// gapNotReplicateable is the extractor's reason for an object whose
// deletions the source never lists.
const gapNotReplicateable = "not-replicateable"

// maxNamed is the most object or field names one delta message lists.
const maxNamed = 20

func named(names []string) string {
	if len(names) > maxNamed {
		return strings.Join(names[:maxNamed], ", ") + fmt.Sprintf(" and %d more", len(names)-maxNamed)
	}
	return strings.Join(names, ", ")
}

// ClassifyDelta reports what a delta bundle holds: its window, the objects
// it changes and the deletions it lists or may miss. With base, the bundle
// given as --base, it also checks that base is the bundle the delta
// continues and counts the changes against it. It returns nothing for a
// bundle that is not a delta.
func ClassifyDelta(in, base *bundle.Input) []Item {
	if in.Manifest == nil || in.Manifest.Delta == nil {
		return nil
	}
	d := in.Manifest.Delta
	bundleItem := func(code string, sev Severity, class Class, detail string) Item {
		msg := Codes[code]
		if detail != "" {
			msg += " " + detail
		}
		return Item{Area: "bundle", Path: "manifest.json", Classification: class, Severity: sev, Code: code, Message: msg}
	}
	objectItem := func(object, code string, sev Severity, class Class, detail string) Item {
		it := bundleItem(code, sev, class, detail)
		it.Area, it.Type, it.Name, it.Path = "data", "Object", object, ""
		return it
	}
	window := "It covers " + d.Since + " to " + in.Manifest.Until() + "."
	if d.Base != nil {
		window += " It continues the bundle created " + d.Base.CreatedAt + "."
	}
	if len(d.ObjectSince) > 0 {
		var parts []string
		for _, name := range slices.Sorted(maps.Keys(d.ObjectSince)) {
			if t := d.ObjectSince[name]; t != "" {
				parts = append(parts, name+" from "+t)
			} else {
				parts = append(parts, name+" whole")
			}
		}
		window += " The bundle it continues missed some objects, so they are read from earlier: " + named(parts) + "."
	}
	items := []Item{bundleItem("delta-bundle", Info, Supported, window)}

	var unlisted []string
	for _, g := range d.DeletionGaps {
		switch {
		case g.Reason == gapNotReplicateable:
			unlisted = append(unlisted, g.Object)
		case g.AvailableFrom != "":
			items = append(items, objectItem(g.Object, "delta-deletions-incomplete", Warning, Inaccessible, "Deletions before "+g.AvailableFrom+" are not listed."))
		default:
			items = append(items, objectItem(g.Object, "delta-deletions-incomplete", Warning, Inaccessible, "The source answered "+g.Reason+"."))
		}
	}
	if len(unlisted) > 0 {
		sort.Strings(unlisted)
		it := bundleItem("delta-deletions-unlisted", Info, Inaccessible, named(unlisted)+".")
		n := len(unlisted)
		it.Rows = &n
		items = append(items, it)
	}
	for _, name := range d.FullObjects {
		items = append(items, objectItem(name, "delta-object-full", Info, Supported, ""))
	}

	// A deleted/ file is read here only, so its faults are reported here.
	for _, name := range slices.Sorted(maps.Keys(in.Deleted)) {
		o := in.Deleted[name]
		header, problems := o.Header()
		_, more := countRows(o)
		if len(problems)+len(more) == 0 && !slices.ContainsFunc(header, func(h string) bool { return strings.EqualFold(h, "Id") }) {
			problems = []bundle.Problem{{Code: "csv-malformed", Path: "deleted/" + name + ".csv", Message: "The file has no Id column."}}
		}
		items = append(items, ProblemItems(append(problems, more...))...)
	}

	compare := false
	switch {
	case base == nil:
		items = append(items, bundleItem("delta-base-not-given", Info, Supported, ""))
	case base.Manifest == nil || hasBlocker(base.Problems):
		items = append(items, bundleItem("delta-base-mismatch", Blocker, Invalid, "It is not a valid bundle."))
	case d.Base != nil && d.Base.ManifestSHA256 != base.ManifestSHA256:
		items = append(items, bundleItem("delta-base-mismatch", Blocker, Invalid, "The delta continues the bundle created "+d.Base.CreatedAt+"; the one given was created "+base.Manifest.CreatedAt+"."))
	case d.Base == nil && !sameSource(in.Manifest.Source.OrgID, base.Manifest.Source.OrgID):
		items = append(items, bundleItem("delta-base-mismatch", Blocker, Invalid, "The two bundles come from different orgs."))
	default:
		since, err1 := time.Parse(time.RFC3339, d.Since)
		until, err2 := time.Parse(time.RFC3339, base.Manifest.Until())
		if err1 == nil && err2 == nil && until.Before(since) {
			items = append(items, bundleItem("delta-base-gap", Warning, Inaccessible, "The base covers the source up to "+base.Manifest.Until()+"; the delta begins at "+d.Since+"."))
		}
		if base.Manifest.Delta != nil {
			// A delta's base may be a delta too. It holds few of the org's
			// records, so counting against it would call old records new.
			items = append(items, bundleItem("delta-base-is-delta", Info, Supported, ""))
		} else {
			compare = true
		}
	}

	names := map[string]bool{}
	for n := range in.Objects {
		names[n] = true
	}
	for n := range in.Deleted {
		names[n] = true
	}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		var header []string
		rows := map[string]bool{}
		if o := in.Objects[name]; o != nil {
			header, _ = o.Header()
			rows = idSet(o)
		}
		deleted := map[string]bool{}
		if o := in.Deleted[name]; o != nil {
			deleted = idSet(o)
		}
		if len(rows) == 0 && len(deleted) == 0 {
			continue
		}
		count := len(rows)
		detail := fmt.Sprintf("%d changed or new records, %d deleted.", len(rows), len(deleted))
		if compare {
			var baseHeader []string
			changed, gone, held := 0, 0, 0
			if b := findObject(base, name); b != nil {
				baseHeader, _ = b.Header()
				eachID(b, func(id string) {
					held++
					if rows[id] {
						changed++
					}
					if deleted[id] {
						gone++
					}
				})
			}
			detail = fmt.Sprintf("%d changed and %d new records, %d deleted. The base holds %d records.", changed, len(rows)-changed, len(deleted), held)
			if missing := len(deleted) - gone; missing > 0 {
				detail += fmt.Sprintf(" %d of the deleted records are not in the base.", missing)
			}
			if added, removed := columnDiff(header, baseHeader), columnDiff(baseHeader, header); header != nil && baseHeader != nil && len(added)+len(removed) > 0 {
				var parts []string
				if len(added) > 0 {
					parts = append(parts, "Added: "+named(added)+".")
				}
				if len(removed) > 0 {
					parts = append(parts, "Removed: "+named(removed)+".")
				}
				items = append(items, objectItem(name, "delta-columns-changed", Warning, Supported, strings.Join(parts, " ")))
			}
		}
		it := objectItem(name, "delta-object", Info, Supported, detail)
		it.Rows = &count
		items = append(items, it)
	}
	return items
}

// hasBlocker reports whether a bundle's problems make it invalid. Warnings,
// such as a folder the format does not know, do not.
func hasBlocker(problems []bundle.Problem) bool {
	return slices.ContainsFunc(ProblemItems(problems), func(it Item) bool { return it.Severity == Blocker })
}

// sameSource compares org IDs in their 15- or 18-character form. A bundle
// that does not name its org matches any.
func sameSource(a, b string) bool {
	if a == "" || b == "" {
		return true
	}
	if len(a) >= 15 && len(b) >= 15 {
		return a[:15] == b[:15]
	}
	return a == b
}

// eachID calls fn with the Id of every row of o.
func eachID(o *bundle.ObjectFile, fn func(id string)) {
	header, _ := o.Header()
	col := slices.IndexFunc(header, func(h string) bool { return strings.EqualFold(h, "Id") })
	if col < 0 {
		return
	}
	o.Rows(func(_ int, rec []string) error {
		if col < len(rec) && rec[col] != "" {
			fn(strings.Clone(rec[col]))
		}
		return nil
	})
}

func idSet(o *bundle.ObjectFile) map[string]bool {
	ids := map[string]bool{}
	eachID(o, func(id string) { ids[id] = true })
	return ids
}

// columnDiff returns the columns of a that b lacks, ignoring case, sorted.
func columnDiff(a, b []string) []string {
	have := map[string]bool{}
	for _, c := range b {
		have[strings.ToLower(c)] = true
	}
	var out []string
	for _, c := range a {
		if !have[strings.ToLower(c)] {
			out = append(out, c)
		}
	}
	sort.Strings(out)
	return out
}
