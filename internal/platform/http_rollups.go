package platform

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
	"salescompel/internal/rollup"
)

// rollupFilterView is one filter of a listed roll-up summary field.
type rollupFilterView struct {
	Field     string `json:"field"`
	Operation string `json:"operation"`
	Value     string `json:"value"`
}

// rollupView is one roll-up summary field as the candidate rollups route
// lists it. Detail, ForeignKey, Field and Filters are left out when the
// caller cannot read what they name; Filters is a pointer so that a readable
// detail with no filters still answers an empty list.
type rollupView struct {
	Name       string              `json:"name"`
	Label      string              `json:"label"`
	Operation  string              `json:"operation"`
	Status     string              `json:"status"`
	Detail     string              `json:"detail,omitempty"`
	ForeignKey string              `json:"foreignKey,omitempty"`
	Field      string              `json:"field,omitempty"`
	Filters    *[]rollupFilterView `json:"filters,omitempty"`
}

// serveRollups answers GET candidate/sobjects/{object}/rollups: the
// object's live roll-up summary fields the caller can read, in catalog
// order, with their definition and calculation status. An object the caller
// cannot read answers as an unknown one, as storedFields does (D33-02).
func serveRollups(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, object string) {
	if !method(w, r, "GET") {
		return
	}
	list := []rollupView{}
	err := s.withinTx(ctx, p, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(sc *Store, p Principal) error {
		o, e := p.Catalog.Object(object)
		if e != nil || !records.Readable(p, o.Name) { // D33-02
			return problem(404, "NOT_FOUND", "Object not found")
		}
		status, e := rollup.Status(ctx, sc.tx, p.Tenant)
		if e != nil {
			return e
		}
		for _, f := range o.Fields {
			if !f.Calculated || f.Options.Summary == nil || !p.Perms.FieldRead(o.Name, f) {
				continue
			}
			list = append(list, viewRollup(p, f, status))
		}
		return nil
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"rollups": list})
}

// viewRollup builds the listed form of roll-up f. The detail object and its
// fields appear only as far as p can read them.
func viewRollup(p Principal, f metadata.Field, status map[string]string) rollupView {
	def := f.Options.Summary
	v := rollupView{Name: f.Name, Label: f.Label, Operation: def.Operation, Status: "ready"}
	if s, ok := status[f.ID]; ok {
		v.Status = s
	}
	if !records.Readable(p, def.Detail) {
		return v
	}
	readable := func(name string) bool {
		df, e := p.Catalog.Field(def.Detail, name)
		return e == nil && p.Perms.FieldRead(def.Detail, df)
	}
	v.Detail = def.Detail
	if readable(def.ForeignKey) {
		v.ForeignKey = def.ForeignKey
	}
	if def.Field != "" && readable(def.Field) {
		v.Field = def.Field
	}
	filters := []rollupFilterView{}
	for _, item := range def.Filters {
		if readable(item.Field) {
			filters = append(filters, rollupFilterView{Field: item.Field, Operation: item.Operation, Value: item.Value})
		}
	}
	v.Filters = &filters
	return v
}
