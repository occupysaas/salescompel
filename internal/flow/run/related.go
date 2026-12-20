package run

import (
	"errors"
	"slices"
	"strings"
	"time"

	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
)

type relatedKey struct{ object, id string }

// relatedRows holds the related records that one element has read, so that its
// interviews share them. It must not outlive the element: a later one has to
// see what an earlier action changed (P74 R1).
type relatedRows map[relatedKey]map[string]any

// relatedField sets out to the related field of each interview. The first
// lookup comes from the interview's own copy of the record, and a blank one,
// or a record that is gone, leaves null.
func (e *evaluation) relatedField(rel flow.RelatedField, out []value.Value) {
	for j, v := range e.ref(rel.Base + "." + rel.Hops[0].Name) {
		out[j] = value.Null(value.FieldType(rel.Field))
		id, _ := v.Param().(string)
		for k, hop := range rel.Hops {
			if id == "" || e.err != nil || e.members[j].done() {
				break
			}
			row := e.relatedRow(hop.ReferenceTo[0], id)
			if k+1 < len(rel.Hops) {
				id, _ = row[rel.Hops[k+1].Name].(string)
				continue
			}
			var err error
			if out[j], err = value.FromField(rel.Field, row[rel.Field.Name]); err != nil {
				e.members[j].fail("UNKNOWN_EXCEPTION", err.Error())
			}
		}
	}
}

func (e *evaluation) relatedRow(object, id string) map[string]any {
	key := relatedKey{object, id}
	row, read := e.related[key]
	if read {
		return row
	}
	if e.auto == nil {
		e.err = errors.New("related records require a bound transaction")
		return nil
	}
	row, e.err = e.auto.RelatedRecord(e.ctx, object, id, e.relatedFields(object), func() time.Time { return e.now })
	e.related[key] = row
	return row
}

// relatedFields lists every field the flow reads from related records of
// object, so that one read serves the whole element.
func (e *evaluation) relatedFields(object string) []string {
	fields := []string{"Id"}
	for _, rel := range e.g.Related {
		for k, hop := range rel.Hops {
			f := rel.Field
			if k+1 < len(rel.Hops) {
				f = rel.Hops[k+1]
			}
			if strings.EqualFold(hop.ReferenceTo[0], object) && !slices.Contains(fields, f.Name) {
				fields = append(fields, f.Name)
			}
		}
	}
	slices.Sort(fields)
	return fields
}
