package platform

import (
	"context"
	"net/http"

	"salescompel/internal/listviews"
)

// candidateListViewDefinition returns editable storage values without exposing
// the owner's identity. Its write fields use exactly the POST/PATCH names.
func candidateListViewDefinition(v listviews.View, user string) map[string]any {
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
		"visibility": v.Visibility, "builtin": builtin, "ownedByMe": v.OwnerID == user,
		"filterScope": v.FilterScope, "filters": filters, "columns": v.Columns,
		"sortField": v.SortField, "sortDirection": v.SortDirection,
	}
}

func serveCandidateListViewDefinitions(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, parts []string) {
	var out any
	e := s.within(ctx, p, func(s *Store, p Principal) error {
		if len(parts) == 5 {
			v, e := listviews.Get(ctx, s.tx, p, parts[2], parts[4])
			if e != nil {
				return e
			}
			out = candidateListViewDefinition(v, p.User)
			return nil
		}
		views, e := listviews.List(ctx, s.tx, p, parts[2])
		if e != nil {
			return e
		}
		definitions := []any{}
		for _, v := range views {
			definitions = append(definitions, candidateListViewDefinition(v, p.User))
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
