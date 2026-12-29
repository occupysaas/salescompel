package platform

import (
	"context"
	"net/http"
	"strings"

	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/recentviews"
	"salescompel/internal/records"
	"salescompel/internal/search"
	soqleng "salescompel/internal/soql"
	"salescompel/internal/uiapi"
)

// uiLookupRecentLimit is the number of recent ids the store keeps per object
// and user, all of which a Recent lookup reads before it pages (D100-39).
const uiLookupRecentLimit = 200

// serveUILookups answers POST ui-api/lookups/{object}/{field} (D100-38 to
// D100-44): the records each target of the lookup field offers the caller.
// The URL query and the body are checked before anything is read
// (uiapi.ParseLookup); then, as the caller in one transaction, the object,
// the field and its targets, and each target's page. Nothing is written or
// recorded: no record view and no list use (D100-10). The answer carries no
// ETag (D100-45); any other method answers 405 (G100-06).
func serveUILookups(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, object, field string) {
	q, err := uiapi.ListQuery(r.URL.RawQuery)
	if err != nil {
		writeError(w, err)
		return
	}
	req, err := uiapi.ParseLookup(q, r.Body, uiapi.LookupPaging)
	if err != nil {
		writeError(w, err)
		return
	}
	var body map[string]any
	err = s.within(ctx, p, func(txStore *Store, p Principal) error {
		var e error
		body, e = txStore.uiLookupTx(ctx, p, uiRelatedDescriber(p), object, field, req)
		return e
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, body)
}

// uiLookupTx answers a checked lookup as p on the transaction-bound store.
// An object d doesn't describe, and a field FieldTargets doesn't find among
// the caller's fields as a reference, answer the one uiapi.NotFound, so a
// hidden object, a hidden field, a non-reference field and an unknown one
// answer alike (D100-03). targetApiName narrows the targets before any
// record is read; a name that is not a visible target answers 400
// (D100-38). d is p's describe with REST's retrieve check
// (uiRelatedDescriber), so a target that check refuses is no target.
func (s *Store) uiLookupTx(ctx context.Context, p Principal, d uiapi.Describer, object, field string, req uiapi.LookupRequest) (map[string]any, error) {
	o, ok := d(object)
	if !ok {
		return nil, uiapi.NotFound()
	}
	f, targets, ok := uiapi.FieldTargets(o, field, d)
	if !ok {
		return nil, uiapi.NotFound()
	}
	targets, err := uiapi.NarrowTargets(targets, req.Target)
	if err != nil {
		return nil, err
	}
	results := make(map[string]map[string]any, len(targets))
	for _, t := range targets {
		coll, e := s.uiLookupPage(ctx, p, d, t, req)
		if e != nil {
			return nil, e
		}
		results[t] = coll
	}
	return uiapi.Lookup(results, o.Name, f, targets), nil
}

// uiLookupPage is the page of one target (D100-39 to D100-41, D100-43): its
// records as p reads them, each holding Id and the target's first readable
// name field. A target with no such field, or one d doesn't describe,
// answers an empty collection. Recent reads p's recent ids of the target,
// newest first, then the records among them p can read; TypeAhead the
// records whose name starts with q; Search runs REST's search as p, or the
// TypeAhead query for an object search doesn't index. Every engine and
// search error is mapped to a fixed body (uiQueryError). d is a parameter so
// that TestUIListEngineErrorsMappedLookups can pass a forged describe.
func (s *Store) uiLookupPage(ctx context.Context, p Principal, d uiapi.Describer, target string, req uiapi.LookupRequest) (map[string]any, error) {
	var term any
	if req.Type != uiapi.LookupRecent {
		term = req.Q
	}
	empty := uiapi.LookupCollection(req.Page, nil, false, term)
	td, ok := d(target)
	if !ok {
		return empty, nil
	}
	name, ok := uiapi.LookupNameField(td)
	if !ok {
		return empty, nil
	}
	cat, err := p.Catalog.Object(td.Name)
	if err != nil {
		return nil, problem(500, "INTERNAL_ERROR", "Request failed")
	}
	paths := uiapi.LookupPaths(td.Name, name)
	shape, ok := uiapi.NewRecordShape(td.Name, paths, d)
	if !ok {
		return empty, nil
	}
	var recs []uiapi.Record
	var more bool
	switch {
	case req.Type == uiapi.LookupRecent:
		recs, more, err = s.uiLookupRecent(ctx, p, d, td.Name, cat.ID, paths, req.Page)
	case req.Type == uiapi.LookupSearch && cat.Searchable:
		recs, more, err = s.uiLookupSearch(ctx, p, d, td.Name, shape, paths, req)
	default:
		q := uiapi.TypeAheadQuery(td.Name, name, req.Q, req.Page, paths, d)
		if q == nil {
			return empty, nil
		}
		res, e := s.recordTx(p).QueryAST(ctx, q, soqleng.Options{BatchSize: uiQueryBatch})
		if e != nil {
			return nil, uiLookupError(e)
		}
		recs, more, err = s.uiLookupRows(ctx, p, d, td.Name, shape, res.Records, req.Page.Size)
	}
	if err != nil {
		return nil, err
	}
	return uiapi.LookupCollection(req.Page, recs, more, term), nil
}

// uiLookupRecent is a Recent page (D100-39): p's recent ids of the object
// (objectID), newest first, read as p through the query engine, recording no
// view; a record p can't read (hidden by sharing, deleted, another tenant's)
// is absent and takes no place. The page is cut from what remains.
func (s *Store) uiLookupRecent(ctx context.Context, p Principal, d uiapi.Describer, object, objectID string, paths []uiapi.Path, pg uiapi.Page) ([]uiapi.Record, bool, error) {
	ids, err := recentviews.IDs(ctx, s.tx, p.Tenant, p.User, objectID, uiLookupRecentLimit)
	if err != nil {
		return nil, false, problem(500, "INTERNAL_ERROR", "Request failed")
	}
	if len(ids) == 0 {
		return nil, false, nil
	}
	found, refused, err := s.uiReadObject(ctx, p, object, ids, paths, d, false)
	if err != nil {
		return nil, false, err
	}
	if refused != nil {
		return nil, false, refused
	}
	ordered := make([]uiapi.Record, 0, len(found))
	for _, id := range ids {
		if rec, ok := found[strings.ToLower(id)]; ok {
			ordered = append(ordered, rec)
		}
	}
	if pg.Offset >= len(ordered) {
		return nil, false, nil
	}
	end := min(pg.Offset+pg.Size, len(ordered))
	return ordered[pg.Offset:end], len(ordered) > pg.Offset+pg.Size, nil
}

// uiLookupSearch is a Search page of a searchable object (D100-41): REST's
// search as p, the terms of uiapi.SearchTerms, over the tree of
// uiapi.SearchQuery, which skips the earlier pages in rows p can see and asks
// for one row more than the page. A q with no word search takes has no
// terms and finds no record; nothing is searched.
func (s *Store) uiLookupSearch(ctx context.Context, p Principal, d uiapi.Describer, object string, shape uiapi.RecordShape, paths []uiapi.Path, req uiapi.LookupRequest) ([]uiapi.Record, bool, error) {
	if req.Terms.TSQuery() == "" {
		return nil, false, nil
	}
	tree := uiapi.SearchQuery(object, req.Page, paths, d)
	if tree == nil {
		return nil, false, nil
	}
	exec, err := policy.ForAPI(p, "65.0")
	if err != nil {
		return nil, false, uiLookupError(err)
	}
	rows, err := search.Execute(ctx, s.tx, exec, *p.Catalog, search.Request{
		Terms:    req.Terms,
		Objects:  []search.ObjectSearch{{Query: tree}},
		Limit:    req.Page.Size + 1,
		LimitSet: true,
	})
	if err != nil {
		return nil, false, uiLookupError(err)
	}
	return s.uiLookupRows(ctx, p, d, object, shape, rows, req.Page.Size)
}

// uiLookupRows shapes the rows of a page read with one row more than size:
// more reports that extra row, which is dropped. Each record carries its
// record type where the object has them, as related-list records do.
func (s *Store) uiLookupRows(ctx context.Context, p Principal, d uiapi.Describer, object string, shape uiapi.RecordShape, rows []map[string]any, size int) ([]uiapi.Record, bool, error) {
	more := len(rows) > size
	if more {
		rows = rows[:size]
	}
	var infos []metadata.RecordTypeInfo
	typed := uiHasRecordTypes(object, d)
	if typed {
		var err error
		if infos, err = records.RecordTypeInfos(ctx, s.tx, p, object); err != nil {
			return nil, false, problem(500, "INTERNAL_ERROR", "Request failed")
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
	return recs, more, nil
}

// uiLookupError is uiQueryError as one error: a refused query or search is
// the fixed INVALID_FIELD, anything else the fixed 500 (D100-41).
func uiLookupError(err error) error {
	refused, failed := uiQueryError(err)
	if refused != nil {
		return refused
	}
	return failed
}
