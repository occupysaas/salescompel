package platform

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
)

// candidateListViewDefinition returns editable storage values without exposing
// the owner's identity. Its write fields use exactly the POST/PATCH names.
func candidateListViewDefinition(p Principal, o metadata.Object, v listviews.View) (map[string]any, error) {
	if e := candidateListViewFilters(p, o, v); e != nil {
		return nil, e
	}
	cols := []string{}
	for _, name := range v.Columns {
		if candidateListViewFieldRead(p, o, name) {
			cols = append(cols, name)
		}
	}
	v.Columns = cols
	v, _ = listViewSortForCaller(p, o, v, nil)

	var builtin any
	if v.Builtin != "" {
		builtin = v.Builtin
	}
	filters := v.Filters
	if filters == nil {
		filters = []listviews.Filter{}
	}
	return map[string]any{
		"id": v.ID, "developerName": v.DeveloperName, "label": v.Label,
		"visibility": v.Visibility, "builtin": builtin, "ownedByMe": v.OwnerID == p.User,
		"filterScope": v.FilterScope, "filters": filters, "columns": v.Columns,
		"sortField": v.SortField, "sortDirection": v.SortDirection,
	}, nil
}

func serveCandidateListViewDefinitions(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, parts []string) {
	var out any
	e := s.within(ctx, p, func(s *Store, p Principal) error {
		if len(parts) == 5 {
			v, e := listviews.Get(ctx, s.tx, p, parts[2], parts[4])
			if e != nil {
				return e
			}
			o, e := p.Catalog.Object(parts[2])
			if e != nil {
				return e
			}
			out, e = candidateListViewDefinition(p, o, v)
			return e
		}
		views, e := listviews.List(ctx, s.tx, p, parts[2])
		if e != nil {
			return e
		}
		o, e := p.Catalog.Object(parts[2])
		if e != nil {
			return e
		}
		definitions := []any{}
		for _, v := range views {
			definition, e := candidateListViewDefinition(p, o, v)
			// A definition with unreadable filters is omitted in its entirety.
			if e != nil {
				continue
			}
			definitions = append(definitions, definition)
		}
		out = map[string]any{"listviews": definitions}
		return nil
	})
	if e != nil {
		writeError(w, e)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func candidateListViewFieldRead(p Principal, o metadata.Object, name string) bool {
	f, ok := listviews.Field(o, name)
	return ok && p.Perms.FieldRead(o.Name, f)
}

func candidateListViewFilters(p Principal, o metadata.Object, v listviews.View) error {
	for _, f := range v.Filters {
		if !candidateListViewFieldRead(p, o, f.Field) {
			return invalid("INVALID_FIELD", "Field is unavailable")
		}
	}
	return nil
}

// Merge hidden stored configuration back into the caller's visible PATCH.
// Hidden columns keep their original positions where possible; their relative
// order is stable. The caller cannot replace a sort key they cannot read.
func mergeCandidateListView(p Principal, o metadata.Object, old, next listviews.View) (listviews.View, error) {
	if e := candidateListViewFilters(p, o, old); e != nil {
		return next, e
	}
	if e := candidateListViewFilters(p, o, next); e != nil {
		return next, e
	}
	cols := []string{}
	for _, name := range next.Columns {
		if candidateListViewFieldRead(p, o, name) {
			cols = append(cols, name)
			continue
		}
		if !slices.ContainsFunc(old.Columns, func(stored string) bool { return strings.EqualFold(stored, name) }) {
			return next, invalid("INVALID_FIELD", "Field is unavailable")
		}
	}
	for i, name := range old.Columns {
		if !candidateListViewFieldRead(p, o, name) {
			cols = slices.Insert(cols, min(i, len(cols)), name)
		}
	}
	next.Columns = cols
	if !candidateListViewFieldRead(p, o, old.SortField) {
		next.SortField, next.SortDirection = old.SortField, old.SortDirection
	} else if !candidateListViewFieldRead(p, o, next.SortField) {
		return next, invalid("INVALID_FIELD", "Field is unavailable")
	}
	return next, nil
}

// listViewSortForCaller preserves readable stored sorts. An unreadable stored
// sort falls back to the first readable sortable column, then Id ASC. Explicit
// field overrides must be readable; a direction-only override uses the fallback.
func listViewSortForCaller(p Principal, o metadata.Object, v listviews.View, override *listviews.Sort) (listviews.View, error) {
	if override != nil && override.Field != "" {
		if !candidateListViewFieldRead(p, o, override.Field) {
			return v, invalid("INVALID_FIELD", "Field is unavailable")
		}
		v.SortField = override.Field
	} else if !candidateListViewFieldRead(p, o, v.SortField) {
		v.SortField, v.SortDirection = "Id", "ASC"
		for _, name := range v.Columns {
			f, ok := listviews.Field(o, name)
			if ok && f.Sortable && p.Perms.FieldRead(o.Name, f) {
				v.SortField = f.Name
				break
			}
		}
	}
	if override != nil && override.Direction != "" {
		v.SortDirection = override.Direction
	}
	return v, nil
}
