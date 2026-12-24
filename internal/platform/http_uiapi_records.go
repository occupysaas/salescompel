package platform

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"salescompel/internal/layout"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
	soqleng "salescompel/internal/soql"
	"salescompel/internal/uiapi"
)

// uiStampLayout is how the query engine writes a date/time value.
const uiStampLayout = "2006-01-02T15:04:05.000+0000"

// uiQueryBatch is the page size of a record read: more than the most ids
// one request may name (uiapi.MaxRecordIDs), so no locator is ever stored.
const uiQueryBatch = 2000

// serveUIRecord answers GET ui-api/records/{id}: the id and the parameters
// are checked before any query, then the record is read as the caller in
// one transaction (D99-05 to D99-22).
func serveUIRecord(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, raw string) {
	entries, ok := uiReadRecords(s, ctx, p, w, r, raw, 1)
	if !ok {
		return
	}
	if len(entries) != 1 {
		writeError(w, problem(500, "INTERNAL_ERROR", "Request failed"))
		return
	}
	if entries[0].StatusCode != http.StatusOK {
		writeJSON(w, entries[0].StatusCode, entries[0].Result)
		return
	}
	writeUITagged(w, r, entries[0].Result, uiModified(entries[0].Result))
}

// serveUIRecordBatch answers GET ui-api/records/batch/{ids}: 200 with one
// entry per id, in order, and hasErrors when any entry failed (D99-08,
// D99-13). Up to uiapi.MaxRecordIDs ids, checked before any query.
func serveUIRecordBatch(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, raw string) {
	entries, ok := uiReadRecords(s, ctx, p, w, r, raw, uiapi.MaxRecordIDs)
	if !ok {
		return
	}
	hasErrors := false
	for _, e := range entries {
		hasErrors = hasErrors || e.StatusCode != http.StatusOK
	}
	writeUITagged(w, r, map[string]any{"hasErrors": hasErrors, "results": entries}, nil)
}

// uiReadRecords checks the ids (at most limit) and the parameters before any
// query, then reads the records as p in one transaction. When it returns
// false it has written the error.
func uiReadRecords(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, raw string, limit int) ([]uiapi.Entry, bool) {
	ids, err := uiapi.ParseIDs(raw, limit)
	if err != nil {
		writeError(w, err)
		return nil, false
	}
	params, err := uiapi.ParseRecordParams(r.URL.Query())
	if err != nil {
		writeError(w, err)
		return nil, false
	}
	var entries []uiapi.Entry
	err = s.within(ctx, p, func(txStore *Store, p Principal) error {
		var e error
		entries, e = txStore.uiRecordsTx(ctx, p, ids, params)
		return e
	})
	if err != nil {
		writeError(w, err)
		return nil, false
	}
	return entries, true
}

// uiRecordsTx reads the records ids as p on the transaction s is bound to
// and returns one entry per id, in the order of ids. An id whose object is
// unknown, hidden from p or not retrieveable, and a record p can't read, all
// get the one not-found entry (D99-05, D99-06, D99-09). A fields entry that
// fails fails the entries of its object (D99-11, D99-13). An error fails the
// whole request; its body never carries the engine's text (D99-10).
func (s *Store) uiRecordsTx(ctx context.Context, p Principal, ids []string, params uiapi.RecordParams) ([]uiapi.Entry, error) {
	d := uiDescriber(p)
	entries := make([]uiapi.Entry, len(ids))
	objectOf := make([]string, len(ids))
	var objects []string
	for i, id := range ids {
		obj, ok := uiVisibleObject(p, id, d)
		if !ok {
			entries[i] = uiErrorEntry(uiapi.NotFound())
			continue
		}
		objectOf[i] = obj
		if !slices.Contains(objects, obj) {
			objects = append(objects, obj)
		}
	}
	if len(objects) == 0 {
		// Nothing the caller can see: every id answers as an unknown one,
		// whatever the field lists name.
		return entries, nil
	}
	optional, err := s.uiLayoutNames(ctx, p, objects, params, d)
	if err != nil {
		return nil, err
	}
	paths, failed, err := uiapi.CheckPaths(objects, params.Fields, optional, d)
	if err != nil {
		return nil, err
	}
	for _, obj := range objects {
		var at []int
		var want []string
		for i, o := range objectOf {
			if o == obj {
				at, want = append(at, i), append(want, ids[i])
			}
		}
		refused := failed[obj]
		var found map[string]uiapi.Record
		if refused == nil {
			if found, refused, err = s.uiReadObject(ctx, p, obj, want, paths[obj], d, params.UpdateMRU); err != nil {
				return nil, err
			}
		}
		for _, i := range at {
			switch rec, ok := found[strings.ToLower(ids[i])]; {
			case refused != nil:
				entries[i] = uiErrorEntry(refused)
			case ok:
				entries[i] = uiapi.Entry{StatusCode: http.StatusOK, Result: rec}
			default:
				entries[i] = uiErrorEntry(uiapi.NotFound())
			}
		}
	}
	return entries, nil
}

// uiVisibleObject is the object of id by its key prefix, when p may read
// records of it by id: the object is known, retrieveable and described to p.
func uiVisibleObject(p Principal, id string, d uiapi.Describer) (string, bool) {
	if len(id) < 3 || p.Catalog == nil {
		return "", false
	}
	o, ok := p.Catalog.ObjectByPrefix(id[:3])
	if !ok || refuseRetrieve(p, o.Name) != nil {
		return "", false
	}
	if _, ok = d(o.Name); !ok {
		return "", false
	}
	return o.Name, true
}

// uiLayoutNames is params.Optional plus, for layoutTypes=Full, the fields of
// p's layout of each object in each requested mode (D99-15). The layout
// names are optional: an unknown or hidden one is left out (CheckPaths
// still refuses the whole request past its limits).
func (s *Store) uiLayoutNames(ctx context.Context, p Principal, objects []string, params uiapi.RecordParams, d uiapi.Describer) ([]string, error) {
	optional := slices.Clone(params.Optional)
	if !slices.Contains(params.LayoutTypes, "Full") {
		return optional, nil
	}
	modes := params.Modes
	if len(modes) == 0 {
		modes = []string{"View"}
	}
	for _, obj := range objects {
		l, err := layout.Resolve(ctx, s.tx, *p.Catalog, p.Tenant, p.ProfileID, obj)
		if err != nil {
			return nil, problem(500, "INTERNAL_ERROR", "Request failed")
		}
		if dl := layout.ForCaller(l, *p.Catalog, d); len(dl.Layouts) > 0 {
			optional = append(optional, uiapi.LayoutPaths(dl.Layouts[0], obj, modes)...)
		}
	}
	return optional, nil
}

// uiReadObject reads the records ids of obj with paths through the query
// engine as p (D99-10) and returns their Records by lower-case id; a record
// the query doesn't return (hidden by sharing, deleted, another tenant's)
// is absent. refused is set when the engine refused the query; err fails
// the request.
func (s *Store) uiReadObject(ctx context.Context, p Principal, obj string, ids []string, paths []uiapi.Path, d uiapi.Describer, forView bool) (found map[string]uiapi.Record, refused, err error) {
	var infos []metadata.RecordTypeInfo
	typed := uiHasRecordTypes(obj, d)
	if typed {
		if infos, err = records.RecordTypeInfos(ctx, s.tx, p, obj); err != nil {
			return nil, nil, problem(500, "INTERNAL_ERROR", "Request failed")
		}
	}
	q := uiapi.RecordQuery(obj, ids, paths, d, forView)
	if q == nil {
		return nil, nil, nil
	}
	res, e := s.recordTx(p).QueryAST(ctx, q, soqleng.Options{BatchSize: uiQueryBatch})
	if e != nil {
		refused, err = uiQueryError(e)
		return nil, refused, err
	}
	found = make(map[string]uiapi.Record, len(res.Records))
	for _, row := range res.Records {
		id, _ := row["Id"].(string)
		if id == "" {
			continue
		}
		var rt *uiapi.RecordTypeRef
		if typed {
			rt = uiRecordType(row, infos)
		}
		if rec := uiapi.BuildRecord(obj, row, paths, d, rt); rec != nil {
			found[strings.ToLower(id)] = rec
		}
	}
	return found, nil, nil
}

// uiQueryError maps an error of the query engine to a fixed answer, so the
// engine's text never reaches the caller (D99-04, D99-10): a refused query
// (400) is the fixed INVALID_FIELD for the entries of its object; anything
// else fails the request with a fixed 500.
func uiQueryError(err error) (refused, failed error) {
	var api *APIError
	if errors.As(err, &api) && api.Status == http.StatusBadRequest {
		return uiapi.InvalidField(), nil
	}
	return nil, problem(500, "INTERNAL_ERROR", "Request failed")
}

// uiHasRecordTypes reports whether the caller's describe of obj has the
// RecordTypeId field.
func uiHasRecordTypes(obj string, d uiapi.Describer) bool {
	o, ok := d(obj)
	if !ok {
		return false
	}
	for _, f := range o.Fields {
		if strings.EqualFold(f.Name, "RecordTypeId") {
			return true
		}
	}
	return false
}

// uiRecordType is the record type of row (D99-19): its RecordTypeId, the
// master record type when that is empty, with the matching entry of infos
// as its recordTypeInfo.
func uiRecordType(row map[string]any, infos []metadata.RecordTypeInfo) *uiapi.RecordTypeRef {
	id, _ := row["RecordTypeId"].(string)
	if id == "" {
		id = metadata.MasterRecordTypeID
	}
	for _, info := range infos {
		if info.RecordTypeID == id {
			return &uiapi.RecordTypeRef{ID: id, Info: map[string]any{
				"available":                info.Available,
				"defaultRecordTypeMapping": info.Default,
				"master":                   info.Master,
				"name":                     info.Name,
				"recordTypeId":             info.RecordTypeID,
			}}
		}
	}
	return &uiapi.RecordTypeRef{ID: id}
}

// uiDescriber is the caller's describe (records.Describe), each object
// described at most once per request. A hidden and an unknown object both
// give false.
func uiDescriber(p Principal) uiapi.Describer {
	type entry struct {
		o  records.Object
		ok bool
	}
	cache := map[string]entry{}
	return func(name string) (records.Object, bool) {
		if e, hit := cache[name]; hit {
			return e.o, e.ok
		}
		o, err := records.Describe(p, name)
		cache[name] = entry{o, err == nil}
		return o, err == nil
	}
}

// uiModified is the lastModifiedDate of a Record, or nil when it has none
// that can be read.
func uiModified(v any) *time.Time {
	rec, ok := v.(uiapi.Record)
	if !ok {
		return nil
	}
	raw, ok := rec["lastModifiedDate"].(string)
	if !ok {
		return nil
	}
	t, err := time.Parse(uiStampLayout, raw)
	if err != nil {
		return nil
	}
	return &t
}
