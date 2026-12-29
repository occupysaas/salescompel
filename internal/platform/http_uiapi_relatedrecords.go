package platform

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"salescompel/internal/layout"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
	soqleng "salescompel/internal/soql"
	"salescompel/internal/uiapi"
)

// uiRelatedParent is the parent record of a related-list-records read and
// what every list of it shares (D100-32, D100-26): the parent object, the
// record's canonical id and record type ("" for none), and p's layout of the
// object with the record type it was picked for.
type uiRelatedParent struct {
	o            records.Object
	id           string
	recordTypeID string
	rt           string
	dl           layout.DescribeLayout
	placed       []layout.RelatedList
}

// serveUIRelatedRecords answers GET and POST
// ui-api/related-list-records/{parentRecordId}/{relatedListId} (D100-15,
// D100-32 to D100-35): one page of a related list's records under the parent
// record. The parent id, the URL query and a POST body are checked before
// anything is read. A GET answer carries an ETag and answers 304 to a
// matching If-None-Match; a POST answer carries none (D100-45). The POST
// form reads its parameters from the body only; where or searchTerm in its
// query is refused (D100-46). Nothing is recorded (D100-10).
func serveUIRelatedRecords(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, rawParent, listID string) {
	pg := uiapi.RelatedPaging
	ids, err := uiapi.ParseIDs(rawParent, 1)
	if err != nil {
		writeError(w, err)
		return
	}
	q, err := uiapi.ListQuery(r.URL.RawQuery)
	if err != nil {
		writeError(w, err)
		return
	}
	var lp uiapi.ListParams
	if r.Method == http.MethodPost {
		if err = uiRefuseQueryFilters(q); err == nil {
			lp, err = uiapi.DecodeListBody(r.Body, pg, uiapi.MaxRelatedSort)
		}
	} else {
		lp, err = uiapi.ParseListParams(q, pg, uiapi.MaxRelatedSort)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	var body map[string]any
	err = s.within(ctx, p, func(txStore *Store, p Principal) error {
		d := uiRelatedDescriber(p)
		parent, e := txStore.uiRelatedParentTx(ctx, p, d, ids[0])
		if e != nil {
			return e
		}
		body, e = txStore.uiRelatedPage(ctx, p, d, parent, listID, lp, pg)
		return e
	})
	if err != nil {
		writeError(w, err)
		return
	}
	if r.Method == http.MethodPost {
		writeJSON(w, http.StatusOK, body)
		return
	}
	writeUITagged(w, r, body, nil)
}

// serveUIRelatedRecordsBatch answers GET
// ui-api/related-list-records/batch/{parentRecordId}/{relatedListIds}
// (D100-36, D100-37): one entry per related list, in order. fields,
// optionalFields and sortBy apply to every list; pageSize is the total of
// rows across the lists, shared out in request order (uiapi.SplitRows), and
// pageToken is checked like every parameter but not used: every list starts
// at its first row (D100-37; our exception to D100-48). The shared
// fields and optionalFields count once per list toward the batch total. Everything is
// checked before anything is read; the parent fails the whole request.
func serveUIRelatedRecordsBatch(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, rawParent, rawIDs string) {
	pg := uiapi.RelatedPaging
	ids, err := uiapi.ParseIDs(rawParent, 1)
	if err != nil {
		writeError(w, err)
		return
	}
	q, err := uiapi.ListQuery(r.URL.RawQuery)
	if err != nil {
		writeError(w, err)
		return
	}
	names, err := uiapi.ParseRelatedListNames(rawIDs)
	if err != nil {
		writeError(w, err)
		return
	}
	lp, err := uiapi.ParseListParams(q, pg, uiapi.MaxRelatedSort)
	if err != nil {
		writeError(w, err)
		return
	}
	sizes, err := uiapi.SplitRows(lp.Page.Size, len(names))
	if err != nil {
		writeError(w, err)
		return
	}
	params := make([]uiapi.ListParams, len(names))
	for i, size := range sizes {
		params[i] = lp
		params[i].Page = uiapi.Page{Size: size}
	}
	// D100-47: the fields and optionalFields entries are summed over the
	// batch, so names shared by every list count once per list.
	if err = uiapi.CheckBatch(params, uiapi.MaxRelatedBatchRows, uiapi.MaxFieldEntries); err != nil {
		writeError(w, err)
		return
	}
	pieces, ok := uiRelatedBatch(s, ctx, p, w, ids[0], names, params, pg)
	if ok {
		writeUIResults(w, r, pieces)
	}
}

// serveUIRelatedRecordsBatchPost answers POST
// ui-api/related-list-records/batch/{parentRecordId} (D100-36, D100-37): one
// entry per element of relatedListParameters, in order, each with its own
// parameters. The batch totals are checked with the body
// (uiapi.DecodeRelatedBatchBody), before anything is read; where or searchTerm in the query is refused. The
// answer carries no ETag (D100-45).
func serveUIRelatedRecordsBatchPost(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, rawParent string) {
	pg := uiapi.RelatedPaging
	ids, err := uiapi.ParseIDs(rawParent, 1)
	if err != nil {
		writeError(w, err)
		return
	}
	q, err := uiapi.ListQuery(r.URL.RawQuery)
	if err == nil {
		err = uiRefuseQueryFilters(q)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	entries, err := uiapi.DecodeRelatedBatchBody(r.Body, pg)
	if err != nil {
		writeError(w, err)
		return
	}
	names := make([]string, len(entries))
	params := make([]uiapi.ListParams, len(entries))
	for i, e := range entries {
		names[i], params[i] = e.ID, e.Params
	}
	pieces, ok := uiRelatedBatch(s, ctx, p, w, ids[0], names, params, pg)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	uiResultsBody(w, pieces)
	_, _ = io.WriteString(w, "\n")
}

// uiRelatedDescriber is p's describe for the related-list-records routes:
// REST's retrieve check applies to the parent object, the child object and
// every object a field path reaches (D100-27).
func uiRelatedDescriber(p Principal) uiapi.Describer {
	return uiRetrievable(p, uiDescriber(p))
}

// uiRefuseQueryFilters refuses where and searchTerm in the query of a POST,
// whatever its body (D100-46), as serveUIListRecords does.
func uiRefuseQueryFilters(q map[string][]string) error {
	for _, refused := range []string{"where", "searchTerm"} {
		if _, ok := q[refused]; ok {
			return uiIllegalValue()
		}
	}
	return nil
}

// uiRelatedBatch reads the entries of a related-list-records batch as p in
// one transaction: the parent once, then each list names[i] with params[i]
// (D100-36). A hidden or unknown list, and a field refusal, fail their entry
// alone; anything else fails the request. An entry repeated with the same
// parameters is built and encoded once (D99-33). When it returns false it
// has written the error.
func uiRelatedBatch(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, parentID string, names []string, params []uiapi.ListParams, pg uiapi.Paging) ([][]byte, bool) {
	pieces := make([][]byte, len(names))
	err := s.within(ctx, p, func(txStore *Store, p Principal) error {
		d := uiRelatedDescriber(p)
		parent, e := txStore.uiRelatedParentTx(ctx, p, d, parentID)
		if e != nil {
			return e
		}
		built := map[string][]byte{}
		for i, name := range names {
			raw, e := json.Marshal(struct {
				ID     string
				Params uiapi.ListParams
			}{name, params[i]})
			if e != nil {
				return problem(500, "INTERNAL_ERROR", "Request failed")
			}
			key := string(raw)
			if piece, ok := built[key]; ok {
				pieces[i] = piece
				continue
			}
			var entry uiapi.Entry
			body, e := txStore.uiRelatedPage(ctx, p, d, parent, name, params[i], pg)
			switch {
			case e == nil:
				entry = uiapi.Entry{StatusCode: http.StatusOK, Result: body}
			case uiIsNotFound(e) || uiIsFieldRefusal(e):
				entry = uiErrorEntry(e)
			default:
				return e
			}
			piece, e := json.Marshal(entry)
			if e != nil {
				return problem(500, "INTERNAL_ERROR", "Request failed")
			}
			built[key], pieces[i] = piece, piece
		}
		return nil
	})
	if err != nil {
		writeError(w, err)
		return nil, false
	}
	return pieces, true
}

// uiIsFieldRefusal reports the fixed INVALID_FIELD refusal of a field path
// or of a tree the engine refused (uiapi.InvalidField).
func uiIsFieldRefusal(err error) bool {
	var api *APIError
	return errors.As(err, &api) && api.Status == http.StatusBadRequest && api.Code == "INVALID_FIELD"
}

// uiResultsBody writes {"results": [...]} from pieces, as writeUIResults
// writes its body, for a POST batch, which carries no ETag (D100-45).
func uiResultsBody(out io.Writer, pieces [][]byte) {
	_, _ = io.WriteString(out, `{"results":[`)
	for i, piece := range pieces {
		if i > 0 {
			_, _ = io.WriteString(out, ",")
		}
		_, _ = out.Write(piece)
	}
	_, _ = io.WriteString(out, "]}")
}

// uiRelatedParentTx reads the parent record id as p (D100-32): its object
// by the id's key prefix, which must pass REST's retrieve check and be
// described by d; then the record itself, Id only, through the query engine
// as p, recording no view; then p's layout of the object for p's default
// record type (relatedLayoutTx). An object d doesn't describe, a record p
// can't read (hidden by sharing, deleted, another tenant's) and an unknown
// one all answer uiapi.NotFound.
func (s *Store) uiRelatedParentTx(ctx context.Context, p Principal, d uiapi.Describer, id string) (uiRelatedParent, error) {
	obj, ok := uiVisibleObject(p, id, d)
	if !ok {
		return uiRelatedParent{}, uiapi.NotFound()
	}
	paths := []uiapi.Path{{Object: obj, Hops: []string{"Id"}}}
	found, refused, err := s.uiReadObject(ctx, p, obj, []string{id}, paths, d, false)
	if err != nil {
		return uiRelatedParent{}, err
	}
	rec, ok := found[strings.ToLower(id)]
	canonical, _ := rec["id"].(string)
	if refused != nil || !ok || canonical == "" {
		return uiRelatedParent{}, uiapi.NotFound()
	}
	recordTypeID, _ := rec["recordTypeId"].(string)
	o, rt, dl, placed, err := s.relatedLayoutTx(ctx, p, d, obj, false, "")
	if err != nil {
		return uiRelatedParent{}, err
	}
	return uiRelatedParent{o: o, id: canonical, recordTypeID: recordTypeID, rt: rt, dl: dl, placed: placed}, nil
}

// uiRelatedPage reads one page of the related list listID of parent as p
// (D100-15, D100-33, D100-34) and answers its Related List Record
// Collection: the list as uiRelatedInfo finds it (a hidden or unknown one is
// uiapi.NotFound), fields and optionalFields qualified with the child object
// and checked (a refused name in fields is the one INVALID_FIELD), the sort
// (uiapi.RelatedSort), then the rows of uiapi.RelatedQuery read as p through
// the query engine, every engine error mapped to a fixed body (uiQueryError).
// lp has been checked against pg; pg also bounds the next page token.
// listInfoETag is the eTag of the list's Related List Info without
// parameters. d is p's describe with the retrieve check (uiRelatedDescriber);
// TestUIRelatedDescriber/"engine errors mapped" passes a forged one.
func (s *Store) uiRelatedPage(ctx context.Context, p Principal, d uiapi.Describer, parent uiRelatedParent, listID string, lp uiapi.ListParams, pg uiapi.Paging) (map[string]any, error) {
	o := parent.o
	rl, ok := uiapi.FindRelated(o.Name, parent.dl, parent.placed, p.Catalog.ChildRelationships(o.Name), listID, d)
	if !ok {
		return nil, uiapi.NotFound()
	}
	info := uiapi.RelatedListInfo(o.Name, rl, parent.rt, nil, nil, d)
	if info == nil {
		return nil, uiapi.NotFound()
	}
	lp, err := uiapi.QualifyList(rl.Child, lp)
	if err != nil {
		return nil, err
	}
	checked, failed, err := uiapi.CheckPaths([]string{rl.Child}, lp.Fields, lp.Optional, d)
	if err != nil {
		return nil, err
	}
	if refused := failed[rl.Child]; refused != nil {
		return nil, refused
	}
	sort := uiapi.RelatedSort(rl, lp.SortBy, d)
	paths, labels := uiapi.RelatedRecordPaths(rl.Child, info, checked[rl.Child])
	q := uiapi.RelatedQuery(rl, parent.id, paths, sort, lp.Page, d)
	shape, ok := uiapi.NewRecordShape(rl.Child, paths, d)
	if q == nil || !ok {
		return nil, uiapi.NotFound()
	}
	res, e := s.recordTx(p).QueryAST(ctx, q, soqleng.Options{BatchSize: uiQueryBatch})
	if e != nil {
		refused, failed := uiQueryError(e)
		if refused != nil {
			return nil, refused
		}
		return nil, failed
	}
	rows := res.Records
	more := len(rows) > lp.Page.Size
	if more {
		rows = rows[:lp.Page.Size]
	}
	var infos []metadata.RecordTypeInfo
	typed := uiHasRecordTypes(rl.Child, d)
	if typed {
		if infos, err = records.RecordTypeInfos(ctx, s.tx, p, rl.Child); err != nil {
			return nil, problem(500, "INTERNAL_ERROR", "Request failed")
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
	if !lp.ColumnLabels {
		labels = nil
	}
	etag, _ := info["eTag"].(string)
	ref := uiapi.RelatedRef{ParentRecordID: parent.id, ParentObject: o.Name, RecordTypeID: parent.recordTypeID, RelatedListID: listID, Child: rl.Child}
	out := uiapi.ListParams{Fields: lp.Fields, Optional: lp.Optional, Page: lp.Page, SortBy: sort, ColumnLabels: lp.ColumnLabels}
	return uiapi.RelatedCollection(ref, out, lp.Page, pg, recs, more, labels, etag), nil
}
