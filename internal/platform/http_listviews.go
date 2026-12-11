package platform

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/records"
	soqleng "salescompel/internal/soql"
)

func serveListViews(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, parts []string, candidate bool) {
	if candidate {
		parts = parts[1:]
	}
	if len(parts) < 3 || len(parts) > 5 {
		writeError(w, problem(404, "NOT_FOUND", "List view not found"))
		return
	}
	allowed := []string{"GET"}
	if candidate {
		allowed = []string{"POST"}
		if len(parts) == 4 {
			allowed = []string{"PATCH", "DELETE"}
		}
		if len(parts) == 5 && parts[4] == "soql" {
			allowed = []string{"GET"}
		}
	}
	if !method(w, r, allowed...) {
		return
	}
	var out any
	status := 200
	e := s.within(ctx, p, func(s *Store, p Principal) error {
		o, e := p.Catalog.Object(parts[1])
		if e != nil || !o.Searchable || !records.Readable(p, o.Name) {
			return problem(404, "NOT_FOUND", "Object not found")
		}
		if len(parts) == 3 {
			if candidate {
				v, e := decodeListView(r, listviews.View{})
				if e != nil {
					return e
				}
				v.Object = o.Name
				id, e := listviews.Create(ctx, s.tx, p, v)
				out = map[string]any{"id": id}
				status = 201
				return e
			}
			views, e := listviews.List(ctx, s.tx, p, o.Name)
			if e != nil {
				return e
			}
			out = listViewCollection(o.Name, views)
			return nil
		}
		if len(parts) == 4 && !candidate && parts[3] == "recent" {
			views, e := listviews.Recent(ctx, s.tx, p, o.Name)
			out = listViewCollection(o.Name, views)
			return e
		}
		v, e := listviews.Get(ctx, s.tx, p, o.Name, parts[3])
		if e != nil {
			return e
		}
		if candidate && len(parts) == 4 {
			status = 204
			if r.Method == "DELETE" {
				return listviews.Delete(ctx, s.tx, p, o.Name, v.ID)
			}
			next, e := decodeListView(r, v)
			if e != nil {
				return e
			}
			next, e = mergeCandidateListView(p, o, v, next)
			if e != nil {
				return e
			}
			return listviews.Update(ctx, s.tx, p, next)
		}
		if len(parts) == 4 && !candidate {
			out = listViewEntry(v)
			return nil
		}
		if len(parts) != 5 || candidate && parts[4] != "soql" || !candidate && parts[4] != "describe" && parts[4] != "results" {
			return problem(404, "NOT_FOUND", "List view not found")
		}
		// Opening a list view makes it recently used (D58-06).
		if e = listviews.RecordUse(ctx, s.tx, p, v); e != nil {
			return e
		}
		var override *listviews.Sort
		if candidate && (r.URL.Query().Has("sort") || r.URL.Query().Has("direction")) {
			sort, dir := r.URL.Query().Get("sort"), r.URL.Query().Get("direction")
			override = &listviews.Sort{Field: sort, Direction: strings.ToUpper(dir)}
		}
		// D42-05 observed Name ASC for mru describe, independent of saved sort.
		if !candidate && parts[4] == "describe" && v.Builtin == "Recent" {
			v.SortField = "Name"
			v.SortDirection = "ASC"
		}
		v, query, ast, e := prepareListView(p, o, v, override)
		if e != nil {
			return e
		}
		if candidate {
			response := map[string]any{"query": query}
			if v.Builtin == "Recent" {
				result, e := runListViewQuery(ctx, s, p, ast)
				if e != nil {
					return e
				}
				visible := map[string]bool{}
				for _, row := range result.Records {
					id, _ := row["Id"].(string)
					visible[id] = true
				}
				recent := []string{}
				for _, id := range v.RecentIDs {
					if visible[id] {
						recent = append(recent, id)
					}
				}
				response["recentIds"] = recent
			}
			out = response
			return nil
		}
		columns := listViewColumns(p, o, v)
		if parts[4] == "describe" {
			out = listViewDescribe(o, v, query, columns)
			return nil
		}
		limit, offset, e := listViewBounds(r, o.Name)
		if e != nil {
			return e
		}
		// Recent is a bounded 200-ID set. Apply paging after SOQL security and the
		// recency ordering; hidden records never consume a page slot.
		if v.Builtin != "Recent" {
			ast.Limit = &limit
			ast.Offset = &offset
		}
		result, e := runListViewQuery(ctx, s, p, ast)
		if e != nil {
			return e
		}
		rows := result.Records
		if v.Builtin == "Recent" {
			byID := map[string]map[string]any{}
			for _, row := range rows {
				id, _ := row["Id"].(string)
				byID[id] = row
			}
			rows = []map[string]any{}
			for _, id := range v.RecentIDs {
				if row := byID[id]; row != nil {
					rows = append(rows, row)
				}
			}
			start := min(offset, len(rows))
			rows = rows[start:min(start+limit, len(rows))]
		}
		wireRows := []any{}
		for _, row := range rows {
			cells := []any{}
			for _, c := range columns {
				name := c["fieldNameOrPath"].(string)
				f, _ := listviews.Field(o, name)
				cells = append(cells, map[string]any{"fieldNameOrPath": name, "value": listViewValue(f, row[name])})
			}
			wireRows = append(wireRows, map[string]any{"columns": cells})
		}
		out = map[string]any{"columns": columns, "developerName": v.DeveloperName, "done": true, "id": v.ID[:15], "label": v.Label, "records": wireRows, "size": len(wireRows)}
		return nil
	})
	if e != nil {
		writeError(w, e)
		return
	}
	writeJSON(w, status, out)
}

// listViewCollection is the body of the list view collection and of
// listviews/recent.
func listViewCollection(object string, views []listviews.View) map[string]any {
	entries := []any{}
	for _, v := range views {
		entries = append(entries, listViewEntry(v))
	}
	return map[string]any{"done": true, "listviews": entries, "nextRecordsUrl": nil, "size": len(entries), "sobjectType": object}
}

func decodeListView(r *http.Request, v listviews.View) (listviews.View, error) {
	// Merge PATCH fields while refusing server-owned identity and scope state.
	// JSON decoding reuses slice capacity. Keep the stored definition intact so
	// field security checks and hidden-column merging see its original contents.
	v.Columns = append([]string(nil), v.Columns...)
	v.Filters = append([]listviews.Filter(nil), v.Filters...)
	var fields map[string]json.RawMessage
	dec := json.NewDecoder(r.Body)
	if e := dec.Decode(&fields); e != nil || fields == nil {
		return v, invalid("JSON_PARSER_ERROR", "Expected a JSON object")
	}
	var trailing any
	if dec.Decode(&trailing) != io.EOF {
		return v, invalid("JSON_PARSER_ERROR", "Unexpected trailing JSON")
	}
	targets := map[string]any{"developerName": &v.DeveloperName, "label": &v.Label, "visibility": &v.Visibility, "filterScope": &v.FilterScope, "filters": &v.Filters, "columns": &v.Columns, "sortField": &v.SortField, "sortDirection": &v.SortDirection}
	for key, raw := range fields {
		target, ok := targets[key]
		if !ok {
			return v, invalid("FIELD_INTEGRITY_EXCEPTION", "Invalid list view property")
		}
		if string(raw) == "null" || json.Unmarshal(raw, target) != nil {
			return v, invalid("FIELD_INTEGRITY_EXCEPTION", "Invalid list view property")
		}
	}
	return v, nil
}
func prepareListView(p Principal, o metadata.Object, v listviews.View, override *listviews.Sort) (listviews.View, string, *soqleng.Query, error) {
	if e := listviews.Validate(o, v); e != nil {
		return v, "", nil, e
	}
	var sortErr error
	v, sortErr = listViewSortForCaller(p, o, v, override)
	if sortErr != nil {
		return v, "", nil, sortErr
	}
	// Unreadable filters fail because removing them would widen the view.
	// Stored sort fields use the same fallback as candidate definitions.
	// Projection fields are independently masked for this caller.
	for _, filter := range v.Filters {
		f, _ := listviews.Field(o, filter.Field)
		if !p.Perms.FieldRead(o.Name, f) {
			return v, "", nil, invalid("INVALID_FIELD", "Field is unavailable")
		}
	}
	cols := []string{}
	for _, name := range v.Columns {
		f, _ := listviews.Field(o, name)
		if p.Perms.FieldRead(o.Name, f) {
			cols = append(cols, f.Name)
		}
	}
	if len(cols) == 0 {
		cols = []string{"Id"}
	}
	v.Columns = cols
	query, e := listviews.Compile(o, v, p.User, nil)
	if e != nil {
		return v, "", nil, e
	}
	// Hidden system projections do not count toward the 15 saved columns.
	extras := []string{}
	for _, name := range []string{"CreatedDate", "LastModifiedDate", "SystemModstamp"} {
		f, ok := listviews.Field(o, name)
		if !ok || !p.Perms.FieldRead(o.Name, f) {
			continue
		}
		found := false
		for _, c := range v.Columns {
			found = found || strings.EqualFold(c, f.Name)
		}
		if !found {
			extras = append(extras, f.Name)
		}
	}
	if len(extras) > 0 {
		query = strings.Replace(query, " FROM ", ", "+strings.Join(extras, ", ")+" FROM ", 1)
	}
	ast, e := soqleng.Parse(query)
	if e != nil {
		return v, "", nil, invalid("FIELD_INTEGRITY_EXCEPTION", "Invalid list view query")
	}
	if _, e = soqleng.Bind(ast, *p.Catalog, p, nil); e != nil {
		return v, "", nil, invalid("FIELD_INTEGRITY_EXCEPTION", "Invalid list view query")
	}
	return v, query, ast, nil
}
func listViewBounds(r *http.Request, object string) (int, int, error) {
	limit, offset := 25, 0
	var e error
	if r.URL.Query().Has("limit") {
		limit, e = strconv.Atoi(r.URL.Query().Get("limit"))
		if e != nil || limit < 0 {
			return 0, 0, invalid("NUMBER_OUTSIDE_VALID_RANGE", "List view limit must be a non-negative value")
		}
	}
	if limit > 2000 {
		limit = 2000
	}
	if r.URL.Query().Has("offset") {
		offset, e = strconv.Atoi(r.URL.Query().Get("offset"))
		if e != nil || offset < 0 {
			return 0, 0, invalid("NUMBER_OUTSIDE_VALID_RANGE", "SOQL offset must be a non-negative value")
		}
	}
	if offset > 2000 {
		return 0, 0, invalid("NUMBER_OUTSIDE_VALID_RANGE", "Maximum SOQL offset allowed for apiName "+object+" is 2000")
	}
	return limit, offset, nil
}

// Keep all engine diagnostics behind a static list-view error boundary.
func runListViewQuery(ctx context.Context, s *Store, p Principal, q *soqleng.Query) (soqleng.Result, error) {
	execution, e := policy.ForAPI(p, "65.0")
	if e != nil {
		return soqleng.Result{}, invalid("FIELD_INTEGRITY_EXCEPTION", "Invalid list view query")
	}
	result, e := soqleng.RunAST(ctx, s.tx, execution, *p.Catalog, q, soqleng.Options{BatchSize: 2000})
	if e != nil {
		return soqleng.Result{}, invalid("FIELD_INTEGRITY_EXCEPTION", "Invalid list view query")
	}
	return result, nil
}
