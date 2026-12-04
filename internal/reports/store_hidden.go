package reports

import (
	"slices"
	"strings"

	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

// Restore unreadable entries at their saved positions, including their options
// and values. Submitted placeholders (or attempted replacements) cannot erase
// hidden semantics. Copy slices so the caller's definition is not mutated.
// spec: rpt-07
func restoreHidden[T any](old, next []T, path func(T) string, hidden func(string) bool) []T {
	keys := map[string]bool{}
	for _, v := range old {
		if hidden(path(v)) {
			keys[strings.ToLower(path(v))] = true
		}
	}
	out := []T{}
	for _, v := range next {
		if !keys[strings.ToLower(path(v))] {
			out = append(out, v)
		}
	}
	for i, v := range old {
		if hidden(path(v)) {
			out = slices.Insert(out, min(i, len(out)), v)
		}
	}
	return out
}
func keepHidden(snap metadata.Snapshot, p policy.Principal, old, next Definition) Definition {
	base, e := snap.Object(old.Object)
	if e != nil {
		return next
	}
	hidden, displayHidden := hiddenPredicates(snap, p, base)
	next.Columns = restoreHidden(old.Columns, next.Columns, func(s string) string { return s }, displayHidden)
	next.Filters = restoreHidden(old.Filters, next.Filters, func(f listviews.Filter) string { return f.Field }, hidden)
	next.Groupings = restoreHidden(old.Groupings, next.Groupings, func(g Grouping) string { return g.Path }, displayHidden)
	next.Measures = restoreHidden(old.Measures, next.Measures, func(m Measure) string { return m.Path }, hidden)
	if old.SortPath != "" && hidden(old.SortPath) {
		next.SortPath = old.SortPath
		next.SortDirection = old.SortDirection
	}
	// A hidden path retains its original interpretation and Summary grouping.
	hasHidden := false
	for _, raw := range old.Columns {
		hasHidden = hasHidden || displayHidden(raw)
	}
	for _, f := range old.Filters {
		hasHidden = hasHidden || hidden(f.Field)
	}
	for _, g := range old.Groupings {
		hasHidden = hasHidden || displayHidden(g.Path)
	}
	for _, m := range old.Measures {
		hasHidden = hasHidden || hidden(m.Path)
	}
	hasHidden = hasHidden || (old.SortPath != "" && hidden(old.SortPath))
	if hasHidden {
		next.Object = old.Object
		next.Format = old.Format
	}
	return next
}

// Get and Update use identical path access checks. Deleted paths remain
// removable rather than becoming protected hidden entries.
func hiddenPredicates(snap metadata.Snapshot, p policy.Principal, base metadata.Object) (func(string) bool, func(string) bool) {
	hidden := func(raw string) bool {
		path, e := ResolvePath(snap, base, raw)
		// Deleted paths can be explicitly removed; only existing hidden paths
		// are protected from edits made without field access.
		return e == nil && !readable(path, p.Perms)
	}
	displayHidden := func(raw string) bool {
		if hidden(raw) {
			return true
		}
		path, e := ResolvePath(snap, base, raw)
		if e != nil {
			return false
		}
		for _, dependency := range referencePaths(path) {
			target, e := ResolvePath(snap, base, dependency)
			if e == nil && !readable(target, p.Perms) {
				return true
			}
		}
		return false
	}
	return hidden, displayHidden
}

// redactHidden keeps paths for execution-time access errors and safe round-trip
// editing, while withholding unreadable filter values from presentation.
// spec: rpt-03, rpt-07
func redactHidden(snap metadata.Snapshot, p policy.Principal, r Report) Report {
	base, e := snap.Object(r.Definition.Object)
	if e != nil {
		return r
	}
	hidden, displayHidden := hiddenPredicates(snap, p, base)
	seen := map[string]bool{}
	mark := func(path string) {
		key := strings.ToLower(path)
		if !seen[key] {
			r.HiddenPaths = append(r.HiddenPaths, path)
			seen[key] = true
		}
	}
	for _, path := range r.Definition.Columns {
		if displayHidden(path) {
			mark(path)
		}
	}
	for i, f := range r.Definition.Filters {
		if hidden(f.Field) {
			mark(f.Field)
			r.Definition.Filters[i].Value = ""
		}
	}
	for _, g := range r.Definition.Groupings {
		if displayHidden(g.Path) {
			mark(g.Path)
		}
	}
	for _, m := range r.Definition.Measures {
		if hidden(m.Path) {
			mark(m.Path)
		}
	}
	if r.Definition.SortPath != "" && hidden(r.Definition.SortPath) {
		mark(r.Definition.SortPath)
	}
	return r
}
