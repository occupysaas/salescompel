package platform

import (
	"net/http"

	"salescompel/internal/layout"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
)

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
			id, e := recordid.Normalize("012", parts[4])
			if e != nil {
				return problem(404, "NOT_FOUND", "Record type not found")
			}
			if id != layout.MasterRecordTypeID {
				var exists bool
				if e := txStore.tx.QueryRow(r.Context(), "SELECT EXISTS(SELECT FROM sc_setup.record_types WHERE tenant_id=$1 AND sobject_type=$2 AND id=$3)", p.Tenant, object, id).Scan(&exists); e != nil {
					return e
				}
				if !exists {
					return problem(404, "NOT_FOUND", "Record type not found")
				}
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
