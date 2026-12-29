package platform

import (
	"context"
	"encoding/json"
	"net/http"

	"salescompel/internal/layout"
	"salescompel/internal/records"
	"salescompel/internal/uiapi"
)

// uiRetrievable is d with REST's retrieve check applied (D100-27): an object
// refuseRetrieve refuses describes as false, as a hidden or unknown one
// does. Every related-list read describes the parent, the layout and the
// child objects through it.
func uiRetrievable(p Principal, d uiapi.Describer) uiapi.Describer {
	return func(name string) (records.Object, bool) {
		if refuseRetrieve(p, name) != nil {
			return records.Object{}, false
		}
		return d(name)
	}
}

// serveUIRelatedSummary answers GET ui-api/related-list-info/{parent}
// (D100-26, D100-29, D100-31): the related lists of p's layout of the parent
// object that p can see. A query that does not parse and a recordTypeId
// given twice are refused before anything is read (D100-46). Nothing is
// recorded. The answer carries an ETag and answers 304 to a matching
// If-None-Match (D100-45).
func serveUIRelatedSummary(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, parent string) {
	q, err := uiapi.ListQuery(r.URL.RawQuery)
	if err != nil {
		writeError(w, err)
		return
	}
	rawRT, hasRT, err := uiapi.ParseRelatedRecordType(q)
	if err != nil {
		writeError(w, err)
		return
	}
	var body map[string]any
	err = s.within(ctx, p, func(txStore *Store, p Principal) error {
		d := uiRetrievable(p, uiDescriber(p))
		o, rt, dl, _, e := txStore.relatedLayoutTx(ctx, p, d, parent, hasRT, rawRT)
		if e != nil {
			return e
		}
		body = uiapi.RelatedListSummaries(o.Name, rt, uiapi.LayoutRelated(dl), d)
		return nil
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeUITagged(w, r, body, nil)
}

// serveUIRelatedInfo answers GET ui-api/related-list-info/{parent}/{id}
// (D100-27 to D100-31): the Related List Info of one related list. The
// parameters are checked first; then the parent object, the record type and
// the layout, then the list, then fields and optionalFields against the
// child object. A hidden list answers exactly as an unknown one (D100-03).
func serveUIRelatedInfo(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, parent, id string) {
	q, err := uiapi.ListQuery(r.URL.RawQuery)
	if err != nil {
		writeError(w, err)
		return
	}
	params, err := uiapi.ParseRelatedInfoParams(q)
	if err != nil {
		writeError(w, err)
		return
	}
	var body map[string]any
	err = s.within(ctx, p, func(txStore *Store, p Principal) error {
		d := uiRetrievable(p, uiDescriber(p))
		o, rt, dl, placed, e := txStore.relatedLayoutTx(ctx, p, d, parent, params.HasRecordType, params.RecordTypeID)
		if e != nil {
			return e
		}
		body, e = uiRelatedInfo(p, o, rt, dl, placed, id, params.Fields, params.Optional, d)
		return e
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeUITagged(w, r, body, nil)
}

// serveUIRelatedInfoBatch answers GET
// ui-api/related-list-info/batch/{parent}/{names} (D100-36): 200 with one
// entry per name, in order, each the answer GET related-list-info/{parent}/
// {name} gives without parameters; a hidden and an unknown list give the
// one not-found entry. The names, restrictColumnsToLayout (false is
// refused, as on one list: G100-11) and recordTypeId are checked before
// anything is read; the parent object, the record type and the layout fail
// the whole request.
func serveUIRelatedInfoBatch(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, parent, raw string) {
	q, err := uiapi.ListQuery(r.URL.RawQuery)
	if err != nil {
		writeError(w, err)
		return
	}
	names, err := uiapi.ParseRelatedListNames(raw)
	if err != nil {
		writeError(w, err)
		return
	}
	rawRT, hasRT, err := uiapi.ParseRelatedBatchParams(q)
	if err != nil {
		writeError(w, err)
		return
	}
	pieces := make([][]byte, len(names))
	err = s.within(ctx, p, func(txStore *Store, p Principal) error {
		d := uiRetrievable(p, uiDescriber(p))
		o, rt, dl, placed, e := txStore.relatedLayoutTx(ctx, p, d, parent, hasRT, rawRT)
		if e != nil {
			return e
		}
		// A repeated name is built and encoded once (D99-33).
		built := map[string][]byte{}
		for i, name := range names {
			if piece, ok := built[name]; ok {
				pieces[i] = piece
				continue
			}
			var entry uiapi.Entry
			info, e := uiRelatedInfo(p, o, rt, dl, placed, name, nil, nil, d)
			switch {
			case e == nil:
				entry = uiapi.Entry{StatusCode: http.StatusOK, Result: info}
			case uiIsNotFound(e):
				entry = uiErrorEntry(e)
			default:
				return e
			}
			piece, e := json.Marshal(entry)
			if e != nil {
				return problem(500, "INTERNAL_ERROR", "Request failed")
			}
			built[name], pieces[i] = piece, piece
		}
		return nil
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeUIResults(w, r, pieces)
}

// relatedLayoutTx is the parent object, the record type and p's layout of
// the parent that the related-list reads use, on the transaction s is bound
// to (D100-26, D100-29). d is p's describe with the retrieve check
// (uiRetrievable). The parent is checked first, so a hidden and an unknown
// parent answer uiapi.NotFound whatever the record type; then an empty
// recordTypeId given (hasRT) answers uiapi.MalformedID, and rawRT is checked
// as uiRecordTypeID checks it. The layout is picked by profile and holds
// only what d describes; no layout answers uiapi.NotFound. placed is the
// resolved layout's related lists, which uiapi.FindRelated needs so that a list
// ForCaller left out is never served as a child relationship (D100-27).
func (s *Store) relatedLayoutTx(ctx context.Context, p Principal, d uiapi.Describer, parent string, hasRT bool, rawRT string) (o records.Object, rtID string, dl layout.DescribeLayout, placed []layout.RelatedList, err error) {
	if p.Catalog == nil {
		return records.Object{}, "", layout.DescribeLayout{}, nil, uiapi.NotFound()
	}
	o, ok := d(parent)
	if !ok {
		return records.Object{}, "", layout.DescribeLayout{}, nil, uiapi.NotFound()
	}
	if hasRT && rawRT == "" {
		return records.Object{}, "", layout.DescribeLayout{}, nil, uiapi.MalformedID()
	}
	if rtID, err = s.uiRecordTypeID(ctx, p, o.Name, rawRT); err != nil {
		return records.Object{}, "", layout.DescribeLayout{}, nil, err
	}
	l, err := layout.Resolve(ctx, s.tx, *p.Catalog, p.Tenant, p.ProfileID, o.Name)
	if err != nil {
		return records.Object{}, "", layout.DescribeLayout{}, nil, problem(500, "INTERNAL_ERROR", "Request failed")
	}
	layouts := layout.ForCaller(l, *p.Catalog, d)
	if len(layouts.Layouts) == 0 {
		return records.Object{}, "", layout.DescribeLayout{}, nil, uiapi.NotFound()
	}
	return o, rtID, layouts.Layouts[0], l.Body.Related, nil
}

// uiRelatedInfo is the Related List Info of the list id of the parent o in
// the layout dl, as p sees it through d: the layout's list, else a child
// relationship p can see (uiapi.FindRelated), else uiapi.NotFound. fields
// and optional are qualified with the child object and checked as Plan 99
// checks them (D100-12, D100-30): a name in fields that is unknown or hidden
// answers the one INVALID_FIELD.
func uiRelatedInfo(p Principal, o records.Object, rt string, dl layout.DescribeLayout, placed []layout.RelatedList, id string, fields, optional []string, d uiapi.Describer) (map[string]any, error) {
	rl, ok := uiapi.FindRelated(o.Name, dl, placed, p.Catalog.ChildRelationships(o.Name), id, d)
	if !ok {
		return nil, uiapi.NotFound()
	}
	qualified, err := uiapi.Qualify(rl.Child, fields)
	if err != nil {
		return nil, err
	}
	qualifiedOptional, err := uiapi.Qualify(rl.Child, optional)
	if err != nil {
		return nil, err
	}
	_, failed, err := uiapi.CheckPaths([]string{rl.Child}, qualified, qualifiedOptional, d)
	if err != nil {
		return nil, err
	}
	if refused := failed[rl.Child]; refused != nil {
		return nil, refused
	}
	info := uiapi.RelatedListInfo(o.Name, rl, rt, qualified, qualifiedOptional, d)
	if info == nil {
		return nil, uiapi.NotFound()
	}
	return info, nil
}
