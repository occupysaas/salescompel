package platform

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"salescompel/internal/policy"
	"salescompel/internal/recentviews"
	"salescompel/internal/records"
	"salescompel/internal/search"
	soqleng "salescompel/internal/soql"
)

// RecordViews writes and prunes recent state in the caller's query transaction.
func RecordViews(ctx context.Context, db search.DB, tenant, user string, objectID string, ids []string) error {
	return recentviews.RecordViews(ctx, db, tenant, user, objectID, ids)
}

func serveRecent(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, parts []string) {
	if len(parts) != 1 {
		writeError(w, problem(404, "NOT_FOUND", "Resource not found"))
		return
	}
	if !method(w, r, "GET") {
		return
	}
	values, err := url.ParseQuery(r.URL.RawQuery)
	limit := 200
	if err == nil && values.Has("limit") {
		limit, err = strconv.Atoi(values.Get("limit"))
	}
	if err != nil || limit < 0 {
		writeError(w, invalid("INVALID_QUERY_PARAMETER", "Invalid recent limit"))
		return
	}
	var out []map[string]any
	err = s.within(ctx, p, func(s *Store, p Principal) error {
		var err error
		out, err = s.recent(ctx, p, limit)
		return err
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, out)
}

// recent loads all candidate IDs before applying the limit so inaccessible or
// deleted records cannot consume slots. Each object has at most 200 candidates.
func (s *Store) recent(ctx context.Context, p Principal, limit int) ([]map[string]any, error) {
	out := []map[string]any{}
	if limit == 0 {
		return out, nil
	}
	rows, err := s.tx.Query(ctx, `SELECT object_id,record_id FROM sc_ui.recent_views
		WHERE tenant_id=$1 AND user_id=$2 ORDER BY viewed_at DESC,record_id`, p.Tenant, p.User)
	if err != nil {
		return nil, err
	}
	type entry struct{ object, id string }
	ordered := []entry{}
	groups := map[string][]string{}
	for rows.Next() {
		var e entry
		if err = rows.Scan(&e.object, &e.id); err != nil {
			rows.Close()
			return nil, err
		}
		ordered = append(ordered, e)
		groups[e.object] = append(groups[e.object], e.id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	exec, err := policy.ForAPI(p, "65.0")
	if err != nil {
		return nil, err
	}
	visible := map[string]map[string]any{}
	for _, o := range p.Catalog.Objects {
		ids := groups[o.ID]
		if !o.Searchable || len(ids) == 0 || !records.Readable(p, o.Name) {
			continue
		}
		// A denied Name must not be exposed or fail the whole cross-object feed.
		if _, err := policy.Field(p, o.Name, "Name"); err != nil {
			continue
		}
		q := &soqleng.Query{From: soqleng.Name(o.Name), Select: []soqleng.SelectItem{
			&soqleng.FieldRef{Path: []string{"Id"}}, &soqleng.FieldRef{Path: []string{"Name"}},
		}}
		res, err := soqleng.RunAST(ctx, s.tx, exec, *p.Catalog, q, soqleng.Options{RestrictIDs: ids})
		if err != nil {
			return nil, err
		}
		for _, row := range res.Records {
			visible[row["Id"].(string)] = row
		}
	}
	for _, e := range ordered {
		if row := visible[e.id]; row != nil {
			out = append(out, row)
			if len(out) == limit {
				break
			}
		}
	}
	return out, nil
}
