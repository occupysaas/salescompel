package platform

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"salescompel/internal/uiapi"
)

// serveUIPicklistValues answers GET
// ui-api/object-info/{object}/picklist-values/{recordTypeId}, and with field
// set .../{recordTypeId}/{field} (D99-36, D99-37). The object is looked up
// first, in p's describe, so a hidden and an unknown object answer alike
// whatever the id is (D99-05). A malformed record type id answers 400
// (D99-07); an unknown one, another object's or another tenant's answers
// not found. A field that is unknown, hidden or not a picklist answers not
// found. The answer carries no Last-Modified (D99-22).
func serveUIPicklistValues(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, object, rawRT, field string) {
	var body map[string]any
	err := s.within(ctx, p, func(txStore *Store, p Principal) error {
		o, ok := uiDescriber(p)(object)
		if !ok {
			return uiapi.NotFound()
		}
		id, err := txStore.recordTypeOf(ctx, p, o.Name, rawRT)
		switch {
		case errors.Is(err, errRecordTypeMalformed):
			return uiapi.MalformedID()
		case errors.Is(err, errRecordTypeNotFound):
			return uiapi.NotFound()
		case err != nil:
			return problem(500, "INTERNAL_ERROR", "Request failed")
		}
		if field == "" {
			body = uiapi.PicklistFieldValues(o.Name, id, o.Fields)
			return nil
		}
		for _, f := range o.Fields {
			if strings.EqualFold(f.Name, field) && uiapi.IsPicklist(f) {
				body = uiapi.PicklistValues(o.Name, id, f)
				return nil
			}
		}
		return uiapi.NotFound()
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeUITagged(w, r, body, nil)
}
