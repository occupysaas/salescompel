package platform

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"salescompel/internal/records"
	"salescompel/internal/uiapi"
)

// serveUIObjectDirectory answers GET ui-api/object-info: the objects p can
// read, each from p's own describe (D99-32).
func serveUIObjectDirectory(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request) {
	var objects []records.Object
	err := s.within(ctx, p, func(_ *Store, p Principal) error {
		d := uiDescriber(p)
		for _, o := range p.Catalog.Objects {
			if !records.Readable(p, o.Name) {
				continue
			}
			if described, ok := d(o.Name); ok {
				objects = append(objects, described)
			}
		}
		return nil
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeUITagged(w, r, uiapi.Directory(objects), nil)
}

// serveUIObjectInfo answers GET ui-api/object-info/{object}. A hidden and an
// unknown object give the one not-found body (D99-05, D99-31).
func serveUIObjectInfo(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, object string) {
	var info map[string]any
	err := s.within(ctx, p, func(txStore *Store, p Principal) error {
		var e error
		info, e = txStore.objectInfoTx(ctx, p, uiDescriber(p), object)
		return e
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeUITagged(w, r, info, nil)
}

// serveUIObjectInfoBatch answers GET ui-api/object-info/batch/{objects}: 200
// with one entry per name, in order; a hidden and an unknown object give
// the one not-found entry (D99-08, D99-33). Up to uiapi.MaxObjectNames
// names, checked before any lookup.
func serveUIObjectInfoBatch(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, raw string) {
	names, err := uiapi.ParseObjectNames(raw)
	if err != nil {
		writeError(w, err)
		return
	}
	pieces := make([][]byte, len(names))
	err = s.within(ctx, p, func(txStore *Store, p Principal) error {
		d := uiDescriber(p)
		// Each object is built and encoded once, under the name the
		// catalog gives it (found as the catalog finds it), and every name
		// the catalog doesn't know shares one entry: the work and the
		// memory of a request are bounded by the objects of the catalog,
		// not by the number of names or their spellings.
		built := map[string][]byte{}
		for i, name := range names {
			key := ""
			if o, e := p.Catalog.Object(name); e == nil {
				key = o.Name
			}
			if piece, ok := built[key]; ok {
				pieces[i] = piece
				continue
			}
			var entry uiapi.Entry
			info, e := txStore.objectInfoTx(ctx, p, d, key)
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
			built[key], pieces[i] = piece, piece
		}
		return nil
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeUIResults(w, r, pieces)
}

// objectInfoTx is the ObjectInfo of object as p sees it, on the transaction
// s is bound to: built from p's describe d and the object's record types
// (D99-31, D99-35). An object d does not describe answers uiapi.NotFound.
func (s *Store) objectInfoTx(ctx context.Context, p Principal, d uiapi.Describer, object string) (map[string]any, error) {
	o, ok := d(object)
	if !ok {
		return nil, uiapi.NotFound()
	}
	rts, err := records.RecordTypeInfos(ctx, s.tx, p, o.Name)
	if err != nil {
		return nil, problem(500, "INTERNAL_ERROR", "Request failed")
	}
	return uiapi.ObjectInfo(o, rts, d), nil
}

// uiIsNotFound reports the fixed not-found refusal.
func uiIsNotFound(err error) bool {
	var api *APIError
	return errors.As(err, &api) && api.Status == http.StatusNotFound
}
