package platform

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"

	"salescompel/internal/duplicates"
	"salescompel/internal/records"
	"salescompel/internal/uiapi"
)

// serveUIRecordCreate answers POST ui-api/records (D99-23 to D99-28). Every
// check of the request runs before the write; the record is created through
// the store's write path and committed, then read back as the caller, which
// can still fail after the save (D99-48).
func serveUIRecordCreate(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request) {
	if err := uiapi.RefuseWriteHeaders(r.Header); err != nil {
		writeError(w, err)
		return
	}
	req, data, err := uiWriteInput(r, true)
	if err != nil {
		writeError(w, err)
		return
	}
	// A hidden and an unknown object answer alike (D99-05).
	o, ok := uiDescriber(p)(req.APIName)
	if !ok {
		writeError(w, uiapi.NotFound())
		return
	}
	id, err := s.Create(uiWriteOptions(ctx, req), p, o.Name, data)
	if err != nil {
		writeUIWriteError(w, err)
		return
	}
	uiWriteAnswer(s, ctx, p, w, o.Name, id, http.StatusCreated, req, data)
}

// serveUIRecordUpdate answers PATCH ui-api/records/{id} (D99-23 to D99-29).
func serveUIRecordUpdate(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, raw string) {
	if err := uiapi.RefuseWriteHeaders(r.Header); err != nil {
		writeError(w, err)
		return
	}
	ids, err := uiapi.ParseIDs(raw, 1)
	if err != nil {
		writeError(w, err)
		return
	}
	req, data, err := uiWriteInput(r, false)
	if err != nil {
		writeError(w, err)
		return
	}
	obj, ok := uiVisibleObject(p, ids[0], uiDescriber(p))
	if !ok {
		writeError(w, uiapi.NotFound())
		return
	}
	if err = s.Update(uiWriteOptions(ctx, req), p, obj, ids[0], data); err != nil {
		writeUIWriteError(w, err)
		return
	}
	uiWriteAnswer(s, ctx, p, w, obj, ids[0], http.StatusOK, req, data)
}

// serveUIRecordDelete answers DELETE ui-api/records/{id} with 204 and no
// body (D99-24, D99-29, D99-30).
func serveUIRecordDelete(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, raw string) {
	if err := uiapi.RefuseWriteHeaders(r.Header); err != nil {
		writeError(w, err)
		return
	}
	ids, err := uiapi.ParseIDs(raw, 1)
	if err != nil {
		writeError(w, err)
		return
	}
	obj, ok := uiVisibleObject(p, ids[0], uiDescriber(p))
	if !ok {
		writeError(w, uiapi.NotFound())
		return
	}
	// A delete takes no write options, but the saves its automation makes
	// ignore the headers all the same (D99-27).
	if err = s.Delete(uiWriteOptions(ctx, uiapi.WriteRequest{}), p, obj, ids[0]); err != nil {
		writeUIWriteError(w, err)
		return
	}
	writeJSON(w, http.StatusNoContent, nil)
}

// uiWriteInput checks the parameters and the body of a write and decodes its
// fields with REST's own body decoder, so values and repeated names behave
// exactly as on REST (D99-23). With includeFieldsInBody, more fields than a
// read may name are refused before the write.
func uiWriteInput(r *http.Request, create bool) (uiapi.WriteRequest, map[string]any, error) {
	req, err := uiapi.ParseWrite(r, create)
	if err != nil {
		return uiapi.WriteRequest{}, nil, err
	}
	data, err := body(&http.Request{Body: io.NopCloser(bytes.NewReader(req.Fields))})
	if err != nil {
		return uiapi.WriteRequest{}, nil, err
	}
	if req.IncludeFieldsInBody && len(data) > uiapi.MaxFieldEntries {
		return uiapi.WriteRequest{}, nil, uiapi.TooMany()
	}
	return req, data, nil
}

// uiWriteOptions replaces the save options the request headers put into ctx
// (D99-27): Sforce-Auto-Assign and Sforce-Duplicate-Rule-Header don't count
// on a UI API write; only useDefaultRule and allowSaveOnDuplicate do, both
// false by default.
func uiWriteOptions(ctx context.Context, req uiapi.WriteRequest) context.Context {
	mode := records.AutoAssignNone
	if req.UseDefaultRule {
		mode = records.AutoAssignActive
	}
	ctx = records.WithAutoAssign(ctx, records.AutoAssign{Mode: mode})
	return duplicates.WithOptions(ctx, duplicates.Options{AllowSave: req.AllowSaveOnDuplicate})
}

// writeUIWriteError answers a refusal of the write path with REST's status
// and body (D99-24), except that every 404 is the one not-found body, so a
// record hidden by sharing answers as an unknown id (D99-05).
func writeUIWriteError(w http.ResponseWriter, err error) {
	var api *APIError
	if errors.As(err, &api) && api.Status == http.StatusNotFound {
		writeError(w, uiapi.NotFound())
		return
	}
	writeError(w, err)
}

// uiWriteAnswer reads the record id back as p after its write has committed,
// in a new transaction (D99-25, D99-26): the fields of p's Full layout in
// View mode, plus the body's fields with includeFieldsInBody. When p can't
// read the record any more, handleOwnerChange answers 204 and otherwise the
// read's 404; the write is kept either way.
func uiWriteAnswer(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, object, id string, status int, req uiapi.WriteRequest, data map[string]any) {
	params := uiapi.RecordParams{LayoutTypes: []string{"Full"}, Modes: []string{"View"}}
	if req.IncludeFieldsInBody {
		params.Optional = uiapi.FieldNames(object, data)
	}
	var entries []uiapi.Entry
	err := s.within(ctx, p, func(txStore *Store, p Principal) error {
		var e error
		entries, e = txStore.uiRecordsTx(ctx, p, []string{id}, params)
		return e
	})
	switch {
	case err != nil:
		writeError(w, err)
	case len(entries) != 1:
		writeError(w, problem(500, "INTERNAL_ERROR", "Request failed"))
	case entries[0].StatusCode == http.StatusOK:
		writeJSON(w, status, entries[0].Result)
	case entries[0].StatusCode == http.StatusNotFound && req.HandleOwnerChange:
		writeJSON(w, http.StatusNoContent, nil)
	default:
		writeJSON(w, entries[0].StatusCode, entries[0].Result)
	}
}
