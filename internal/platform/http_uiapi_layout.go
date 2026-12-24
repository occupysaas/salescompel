package platform

import (
	"context"
	"errors"
	"net/http"

	"salescompel/internal/layout"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
	"salescompel/internal/uiapi"
)

// serveUILayout answers GET ui-api/layout/{object} (D99-38, D99-42). The
// parameters are checked first: their refusals don't depend on the object.
// Then the object is looked up in p's describe, before the record type id,
// so a hidden and an unknown object answer alike whatever the id is (D99-05);
// an empty recordTypeId answers 400 as a malformed one does (D99-07). The
// answer carries no Last-Modified (D99-22).
func serveUILayout(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, object string) {
	params, err := uiapi.ParseLayoutParams(r.URL.Query())
	if err != nil {
		writeError(w, err)
		return
	}
	var body map[string]any
	err = s.within(ctx, p, func(txStore *Store, p Principal) error {
		d := uiDescriber(p)
		if _, ok := d(object); !ok {
			return uiapi.NotFound()
		}
		if params.HasRecordType && params.RecordTypeID == "" {
			return uiapi.MalformedID()
		}
		var e error
		body, e = txStore.layoutTx(ctx, p, d, object, params.RecordTypeID, params.Mode)
		return e
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeUITagged(w, r, body, nil)
}

// layoutTx is the RecordLayout of object in mode for recordTypeID as p sees
// it, on the transaction s is bound to (D99-38, D99-42). An empty
// recordTypeID is p's default record type of the object, the master when
// there is none. The layout is p's, picked by profile (D99-15), and holds
// only the fields d describes. An object d does not describe, and a record
// type the object has no such id for, answer uiapi.NotFound; a malformed id
// answers uiapi.MalformedID.
func (s *Store) layoutTx(ctx context.Context, p Principal, d uiapi.Describer, object, recordTypeID, mode string) (map[string]any, error) {
	failed := problem(500, "INTERNAL_ERROR", "Request failed")
	o, ok := d(object)
	if !ok {
		return nil, uiapi.NotFound()
	}
	id := metadata.MasterRecordTypeID
	if recordTypeID == "" {
		rts, err := records.RecordTypeInfos(ctx, s.tx, p, o.Name)
		if err != nil {
			return nil, failed
		}
		for _, rt := range rts {
			if rt.Default && !rt.Master {
				id = rt.RecordTypeID
				break
			}
		}
	} else {
		var err error
		id, err = s.recordTypeOf(ctx, p, o.Name, recordTypeID)
		switch {
		case errors.Is(err, errRecordTypeMalformed):
			return nil, uiapi.MalformedID()
		case errors.Is(err, errRecordTypeNotFound):
			return nil, uiapi.NotFound()
		case err != nil:
			return nil, failed
		}
	}
	l, err := layout.Resolve(ctx, s.tx, *p.Catalog, p.Tenant, p.ProfileID, o.Name)
	if err != nil {
		return nil, failed
	}
	dl := layout.ForCaller(l, *p.Catalog, d)
	if len(dl.Layouts) == 0 {
		return nil, uiapi.NotFound()
	}
	catalog, err := p.Catalog.Object(o.Name)
	if err != nil {
		return nil, failed
	}
	return uiapi.RecordLayout(dl.Layouts[0], mode, id, o, catalog), nil
}
