package platform

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
	soqleng "salescompel/internal/soql"
	"salescompel/internal/uiapi"
)

// uiListViewPrefix is the key prefix of a list view id (D100-05).
const uiListViewPrefix = "00B"

// uiIllegalValue is uiapi's fixed refusal of a query parameter value, for the
// one refusal that only the stored view can tell: sortBy on the Recent list
// (D100-19). Its message never repeats the request (D100-02).
func uiIllegalValue() error {
	return invalid("ILLEGAL_QUERY_PARAMETER_VALUE", "Invalid query parameter value")
}

// serveUIListRecords answers GET and POST ui-api/list-records/{listViewId}
// and ui-api/list-records/{object}/{listViewApiName} (D100-04 to D100-19);
// byName marks the second form. The id, the URL query and a POST body are
// checked before the store is asked. Then, as the caller in one transaction,
// the view is found, a name one hop too many once qualified is refused, the
// view's use is recorded, the field and sort checks follow and the rows are
// read; a refusal rolls the transaction back, use included.
// A GET answer carries an ETag and answers 304 to a matching If-None-Match;
// a POST answer carries none (D100-45). The POST form reads its parameters
// from the body only; where or searchTerm in its query is refused.
func serveUIListRecords(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, object, idOrName string, byName bool) {
	pg := uiapi.ListPaging
	if !byName {
		id, err := uiListViewID(idOrName)
		if err != nil {
			writeError(w, err)
			return
		}
		idOrName = id
	}
	// The raw query is parsed so that a pair url.URL.Query would drop (a bad
	// escape, a ";") is refused, never read as absent (D100-46).
	q, err := uiapi.ListQuery(r.URL.RawQuery)
	if err != nil {
		writeError(w, err)
		return
	}
	var lp uiapi.ListParams
	if r.Method == http.MethodPost {
		// where and searchTerm are refused in the query of a POST as well, so
		// that a client never takes an unfiltered list for a filtered one
		// (D100-46); every other query parameter of a POST is ignored.
		for _, refused := range []string{"where", "searchTerm"} {
			if _, ok := q[refused]; ok {
				writeError(w, uiIllegalValue())
				return
			}
		}
		lp, err = uiapi.DecodeListBody(r.Body, pg, uiapi.MaxListSort)
	} else {
		lp, err = uiapi.ParseListParams(q, pg, uiapi.MaxListSort)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	var collection map[string]any
	err = s.within(ctx, p, func(txStore *Store, p Principal) error {
		var e error
		_, collection, e = txStore.uiListTx(ctx, p, object, idOrName, byName, lp, pg)
		return e
	})
	if err != nil {
		writeError(w, err)
		return
	}
	if r.Method == http.MethodPost {
		writeJSON(w, http.StatusOK, collection)
		return
	}
	writeUITagged(w, r, collection, nil)
}

// uiListViewID checks a list view id of the path before the store is asked
// (D100-04, D100-05): a well-formed id of 15 or 18 characters with the list
// view prefix, returned in its 18-character form. Anything else is Plan 99's
// fixed malformed-id refusal, which never repeats the id.
func uiListViewID(raw string) (string, error) {
	ids, err := uiapi.ParseIDs(raw, 1)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(ids[0], uiListViewPrefix) {
		return "", uiapi.MalformedID()
	}
	return ids[0], nil
}

// uiListTx reads one page of a list view as p on the transaction s is bound
// to: the view by its id (object is then ignored) or, with byName, by the
// developer name idOrName of object (listviews.RecentName for the Recent
// built-in). It records the use of the view as REST results does (D58-06,
// D100-10), never a record view, and answers the view's List Info and its
// List Record Collection. lp has been checked against pg; pg also bounds the
// next page token. Its names are qualified before the use is recorded, so
// that a name one hop too long is refused first (D100-02). A hidden or
// unknown object or view is uiapi.NotFound().
func (s *Store) uiListTx(ctx context.Context, p Principal, object, idOrName string, byName bool, lp uiapi.ListParams, pg uiapi.Paging) (info, collection map[string]any, err error) {
	o, v, err := s.uiListView(ctx, p, object, idOrName, byName)
	if err != nil {
		return nil, nil, err
	}
	if lp, err = uiapi.QualifyList(o.Name, lp); err != nil {
		return nil, nil, err
	}
	if err = listviews.RecordUse(ctx, s.tx, p, v); err != nil {
		return nil, nil, err
	}
	return s.uiListPage(ctx, p, o, v, lp, pg, uiDescriber(p))
}

// uiListView finds the list view as uiListTx describes it. A hidden object
// and another user's private view answer exactly as unknown ones (D100-03).
func (s *Store) uiListView(ctx context.Context, p Principal, object, idOrName string, byName bool) (metadata.Object, listviews.View, error) {
	if p.Catalog == nil {
		return metadata.Object{}, listviews.View{}, uiapi.NotFound()
	}
	if !byName {
		name, err := s.uiListViewObject(ctx, p, idOrName)
		if err != nil {
			return metadata.Object{}, listviews.View{}, err
		}
		object = name
	}
	o, err := p.Catalog.Object(object)
	if err != nil || !o.Searchable || !records.Readable(p, o.Name) {
		return metadata.Object{}, listviews.View{}, uiapi.NotFound()
	}
	var v listviews.View
	if byName {
		v, err = listviews.GetByName(ctx, s.tx, p, o.Name, idOrName)
	} else {
		v, err = listviews.Get(ctx, s.tx, p, o.Name, idOrName)
	}
	if err != nil {
		return metadata.Object{}, listviews.View{}, uiListStoreError(err)
	}
	return o, v, nil
}

// uiListViewObject is the name of the object of the list view id in p's
// tenant. It reads only the view's object, so that listviews.Get can be
// asked; Get then decides whether p may see the object and the view. No row,
// or an object the catalog lacks, is the one 404.
func (s *Store) uiListViewObject(ctx context.Context, p Principal, id string) (string, error) {
	var objectID string
	err := s.tx.QueryRow(ctx, `SELECT object_id FROM sc_ui.list_views WHERE tenant_id=$1 AND id=$2`, p.Tenant, id).Scan(&objectID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", uiapi.NotFound()
	}
	if err != nil {
		return "", problem(500, "INTERNAL_ERROR", "Request failed")
	}
	for _, o := range p.Catalog.Objects {
		if o.ID == objectID {
			return o.Name, nil
		}
	}
	return "", uiapi.NotFound()
}

// uiListStoreError maps an error of the list view store: its not-found is the
// UI API's one 404 (D100-04), anything else a fixed 500.
func uiListStoreError(err error) error {
	var api *APIError
	if errors.As(err, &api) && api.Status == http.StatusNotFound {
		return uiapi.NotFound()
	}
	return problem(500, "INTERNAL_ERROR", "Request failed")
}

// uiListPage reads one page of the view v of o as p, through REST's list view
// path (D100-08): prepareListView with the sortBy override, then the checked
// paths and Plan 99's stamp fields appended to the prepared tree, then
// listViewRows. d is the caller's describe; TestUIListEngineErrorsMapped
// passes a forged one so that the engine refuses the tree. Every engine
// refusal is runListViewQuery's fixed body.
func (s *Store) uiListPage(ctx context.Context, p Principal, o metadata.Object, v listviews.View, lp uiapi.ListParams, pg uiapi.Paging, d uiapi.Describer) (map[string]any, map[string]any, error) {
	// QualifyList keeps a qualified name as it is, so lp may come qualified.
	lp, err := uiapi.QualifyList(o.Name, lp)
	if err != nil {
		return nil, nil, err
	}
	fields, optional, sort := lp.Fields, lp.Optional, lp.SortBy
	prepared, ast, info, err := uiPrepareList(p, o, v, sort, d)
	if err != nil {
		return nil, nil, err
	}
	paths, failed, err := uiapi.CheckPaths([]string{o.Name}, fields, optional, d)
	if err != nil {
		return nil, nil, err
	}
	if refused := failed[o.Name]; refused != nil {
		return nil, nil, refused
	}
	all := uiListPaths(o.Name, prepared.Columns, paths[o.Name])
	extra := uiapi.RecordQuery(o.Name, nil, all, d, false)
	shape, ok := uiapi.NewRecordShape(o.Name, all, d)
	if extra == nil || !ok {
		return nil, nil, uiapi.NotFound()
	}
	uiAppendSelect(ast, extra)
	rows, more, err := listViewRows(ctx, s, p, prepared, ast, lp.Page.Size, lp.Page.Offset, true)
	if err != nil {
		return nil, nil, err
	}
	var infos []metadata.RecordTypeInfo
	typed := uiHasRecordTypes(o.Name, d)
	if typed {
		if infos, err = records.RecordTypeInfos(ctx, s.tx, p, o.Name); err != nil {
			return nil, nil, problem(500, "INTERNAL_ERROR", "Request failed")
		}
	}
	recs := make([]uiapi.Record, 0, len(rows))
	for _, row := range rows {
		var rt *uiapi.RecordTypeRef
		if typed {
			rt = uiRecordType(row, infos)
		}
		recs = append(recs, shape.Build(row, rt))
	}
	out := uiapi.ListParams{Fields: fields, Optional: optional, Page: lp.Page, SortBy: uiAppliedSort(o, prepared)}
	etag, _ := info["eTag"].(string)
	return info, uiapi.ListCollection(uiapi.ListReference(prepared, o.Name), out, lp.Page, pg, recs, more, etag), nil
}

// uiPrepareList prepares v for p as REST results does and builds its List
// Info from the prepared view (D100-20). sort, qualified, is at most one key
// of the list's own object, passed to REST's sort override, which refuses a
// hidden, unknown or dotted name with its INVALID_FIELD (D100-18). The Recent
// list takes no sortBy (D100-19). An object d doesn't describe is the one 404.
func uiPrepareList(p Principal, o metadata.Object, v listviews.View, sort []uiapi.SortKey, d uiapi.Describer) (listviews.View, *soqleng.Query, map[string]any, error) {
	var override *listviews.Sort
	if len(sort) > uiapi.MaxListSort {
		return v, nil, nil, uiapi.TooMany()
	}
	if len(sort) > 0 {
		if v.Builtin == "Recent" {
			return v, nil, nil, uiIllegalValue()
		}
		// QualifySort put the object in front; what follows it is the name of
		// the sort field, dotted when it is a path, which the override refuses.
		_, field, _ := strings.Cut(sort[0].Field, ".")
		direction := "ASC"
		if sort[0].Desc {
			direction = "DESC"
		}
		override = &listviews.Sort{Field: field, Direction: direction}
	}
	prepared, _, ast, err := prepareListView(p, o, v, override)
	if err != nil {
		return v, nil, nil, err
	}
	info := uiapi.ListInfo(o, prepared, d)
	if info == nil {
		return v, nil, nil, uiapi.NotFound()
	}
	return prepared, ast, info, nil
}

// uiListPaths are the paths of a list's Records (D100-13): the prepared
// view's columns, which prepareListView left only where p may read them, then
// the checked fields and optionalFields, without repeats.
func uiListPaths(object string, columns []string, checked []uiapi.Path) []uiapi.Path {
	seen := map[string]bool{}
	var out []uiapi.Path
	add := func(p uiapi.Path) {
		if key := strings.ToLower(p.String()); !seen[key] {
			seen[key] = true
			out = append(out, p)
		}
	}
	for _, column := range columns {
		add(uiapi.Path{Object: object, Hops: []string{column}})
	}
	for _, p := range checked {
		add(p)
	}
	return out
}

// uiAppendSelect appends to the prepared tree each field of extra's select
// list that the tree doesn't select yet, case ignored. Only select items are
// added: the tree's filter, scope and sort stay the stored view's (D100-08).
func uiAppendSelect(ast, extra *soqleng.Query) {
	seen := map[string]bool{}
	for _, item := range ast.Select {
		if f, ok := item.(*soqleng.FieldRef); ok {
			seen[strings.ToLower(strings.Join(f.Path, "."))] = true
		}
	}
	for _, item := range extra.Select {
		f, ok := item.(*soqleng.FieldRef)
		if !ok {
			continue
		}
		if key := strings.ToLower(strings.Join(f.Path, ".")); !seen[key] {
			seen[key] = true
			ast.Select = append(ast.Select, f)
		}
	}
}

// uiAppliedSort is the sort that applied to the rows, the collection's sortBy
// (D100-14): the prepared view's sort field, the stored one, its fallback or
// the override, with the list's object in front and "-" when descending. The
// Recent list has none: its rows are in recency order (D100-19).
func uiAppliedSort(o metadata.Object, v listviews.View) []uiapi.SortKey {
	if v.Builtin == "Recent" {
		return nil
	}
	f, ok := listviews.Field(o, v.SortField)
	if !ok {
		return nil
	}
	return []uiapi.SortKey{{Field: o.Name + "." + f.Name, Desc: v.SortDirection == "DESC"}}
}
