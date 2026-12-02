package platform

import (
	"net/http"

	"salescompel/internal/layout"
	"salescompel/internal/records"
)

func handleDescribeLayouts(s *Store, p Principal, w http.ResponseWriter, r *http.Request, object string, parts []string) {
	if !method(w, r, "GET") {
		return
	}
	if len(parts) > 5 || len(parts) == 5 && parts[4] != layout.MasterRecordTypeID {
		writeError(w, problem(404, "NOT_FOUND", "Record type not found"))
		return
	}
	var out layout.DescribeLayouts
	err := s.within(r.Context(), p, func(txStore *Store, p Principal) error {
		if !records.Readable(p, object) {
			return problem(404, "NOT_FOUND", "Object not found")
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
			access := p.Perms.Object(d.Name)
			for i, f := range d.Fields {
				editable := p.Perms.FieldEdit(d.Name, f)
				d.Fields[i].Createable = f.Createable && editable && access.Create
				d.Fields[i].Updateable = f.Updateable && editable && access.Edit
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
