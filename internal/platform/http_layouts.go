package platform

import (
	"context"
	"errors"
	"net/http"

	"salescompel/internal/layout"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
)

// The refusals of recordTypeOf. REST answers both as not found; the UI API
// answers a malformed id 400 (D99-07).
var (
	errRecordTypeMalformed = errors.New("malformed record type id")
	errRecordTypeNotFound  = errors.New("record type not found")
)

// recordTypeOf is the 18-character id of raw, a record type of object in
// p's tenant, checked on the transaction s is bound to. The master id needs
// no lookup. A raw that is not a well-formed record type id gives
// errRecordTypeMalformed; an id the object has no record type for, also one
// of another object or another tenant, gives errRecordTypeNotFound.
func (s *Store) recordTypeOf(ctx context.Context, p Principal, object, raw string) (string, error) {
	id, err := recordid.Normalize("012", raw)
	if err != nil {
		return "", errRecordTypeMalformed
	}
	if id == layout.MasterRecordTypeID {
		return id, nil
	}
	var exists bool
	if err := s.tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM sc_setup.record_types WHERE tenant_id=$1 AND sobject_type=$2 AND id=$3)", p.Tenant, object, id).Scan(&exists); err != nil {
		return "", err
	}
	if !exists {
		return "", errRecordTypeNotFound
	}
	return id, nil
}

func handleDescribeLayouts(s *Store, p Principal, w http.ResponseWriter, r *http.Request, object string, parts []string) {
	if !method(w, r, "GET") {
		return
	}
	if len(parts) > 5 {
		writeError(w, problem(404, "NOT_FOUND", "Record type not found"))
		return
	}
	var out layout.DescribeLayouts
	err := s.within(r.Context(), p, func(txStore *Store, p Principal) error {
		if !records.Readable(p, object) {
			return problem(404, "NOT_FOUND", "Object not found")
		}
		if len(parts) == 5 {
			if _, e := txStore.recordTypeOf(r.Context(), p, object, parts[4]); e != nil {
				if errors.Is(e, errRecordTypeMalformed) || errors.Is(e, errRecordTypeNotFound) {
					return problem(404, "NOT_FOUND", "Record type not found")
				}
				return e
			}
		}
		l, err := layout.Resolve(r.Context(), txStore.tx, *p.Catalog, p.Tenant, p.ProfileID, object)
		if err != nil {
			return err
		}
		out = layout.ForCaller(l, *p.Catalog, func(name string) (records.Object, bool) {
			d, err := records.Describe(p, name)
			if err != nil {
				return records.Object{}, false
			}
			return d, true
		})
		return nil
	})
	if err != nil {
		writeError(w, err)
		return
	}
	if len(parts) == 5 {
		writeJSON(w, 200, out.Layouts[0])
		return
	}
	writeJSON(w, 200, out)
}
