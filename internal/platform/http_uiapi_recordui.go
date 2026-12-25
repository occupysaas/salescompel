package platform

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"salescompel/internal/metadata"
	"salescompel/internal/uiapi"
)

// serveUIRecordUI answers GET ui-api/record-ui/{ids} (D99-40): the ids and
// the parameters are checked before any query, then the records, the object
// infos and the layouts are read as p in one transaction. One id that does
// not answer 200 fails the whole request with that id's answer, so a hidden
// and an unknown id give the one not-found body (D99-05). The answer carries
// no Last-Modified (D99-22). A failed request records nothing: its
// transaction is rolled back.
func serveUIRecordUI(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, raw string) {
	ids, err := uiapi.ParseIDs(raw, uiapi.MaxRecordIDs)
	if err != nil {
		writeError(w, err)
		return
	}
	params, err := uiapi.ParseRecordUIParams(r.URL.Query())
	if err != nil {
		writeError(w, err)
		return
	}
	var body map[string]any
	var failed *uiapi.Entry
	err = s.within(ctx, p, func(txStore *Store, p Principal) error {
		var e error
		body, failed, e = txStore.recordUITx(ctx, p, ids, params)
		if e == nil && failed != nil {
			// The request fails as a whole: roll back what the reads
			// recorded, such as the views of updateMru (D99-21).
			return errRecordUIFailed
		}
		return e
	})
	switch {
	case failed != nil && errors.Is(err, errRecordUIFailed):
		writeJSON(w, failed.StatusCode, failed.Result)
	case err != nil:
		writeError(w, err)
	default:
		writeUITagged(w, r, body, nil)
	}
}

// errRecordUIFailed rolls back the transaction of a record-ui request that
// one id failed; the handler answers with that id's entry.
var errRecordUIFailed = errors.New("record-ui: an id failed")

// recordUITx builds the RecordUi of ids as p on the transaction s is bound
// to (D99-40). The records are read as on records/batch (uiRecordsTx); the
// first entry that is not 200, in the order of ids, is returned as failed
// and nothing else is built. objectInfos holds the object of each record
// and every object a lookup of it points to, where p's describe holds both
// the lookup field and the target (uiapi.LookupTargets). layouts holds, for
// each record's object and record type, p's layout in each requested mode;
// an object whose layout p can't see adds none.
func (s *Store) recordUITx(ctx context.Context, p Principal, ids []string, params uiapi.RecordParams) (map[string]any, *uiapi.Entry, error) {
	entries, err := s.uiRecordsTx(ctx, p, ids, params)
	if err != nil {
		return nil, nil, err
	}
	recs := make(map[string]uiapi.Record, len(ids))
	var objects []string
	type typed struct{ object, recordType string }
	var kinds []typed
	for i := range entries {
		if entries[i].StatusCode != http.StatusOK {
			return nil, &entries[i], nil
		}
		rec, ok := entries[i].Result.(uiapi.Record)
		if !ok {
			return nil, nil, problem(500, "INTERNAL_ERROR", "Request failed")
		}
		recs[ids[i]] = rec
		object, _ := rec["apiName"].(string)
		recordType, _ := rec["recordTypeId"].(string)
		if recordType == "" {
			recordType = metadata.MasterRecordTypeID
		}
		if !slices.Contains(objects, object) {
			objects = append(objects, object)
		}
		if k := (typed{object, recordType}); !slices.Contains(kinds, k) {
			kinds = append(kinds, k)
		}
	}
	d := uiDescriber(p)
	infos := map[string]any{}
	add := func(object string) error {
		if _, done := infos[object]; done {
			return nil
		}
		info, e := s.objectInfoTx(ctx, p, d, object)
		if e != nil {
			return e
		}
		infos[object] = info
		return nil
	}
	for _, object := range objects {
		o, ok := d(object)
		if !ok {
			return nil, nil, problem(500, "INTERNAL_ERROR", "Request failed")
		}
		if err := add(object); err != nil {
			return nil, nil, err
		}
		for _, target := range uiapi.LookupTargets(o, d) {
			if err := add(target); err != nil {
				return nil, nil, err
			}
		}
	}
	layouts := map[string]any{}
	for _, k := range kinds {
		byMode := map[string]any{}
		for _, mode := range params.Modes {
			l, e := s.layoutTx(ctx, p, d, k.object, k.recordType, mode)
			switch {
			case uiIsNotFound(e):
				continue
			case e != nil:
				return nil, nil, e
			}
			byMode[mode] = l
		}
		if len(byMode) == 0 {
			continue
		}
		byType, _ := layouts[k.object].(map[string]any)
		if byType == nil {
			byType = map[string]any{}
			layouts[k.object] = byType
		}
		byType[k.recordType] = map[string]any{"Full": byMode}
	}
	return uiapi.RecordUI(recs, infos, layouts), nil, nil
}
