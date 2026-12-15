package metadata

import (
	"fmt"
	"slices"
	"strings"

	"salescompel/internal/contract"
	"salescompel/internal/fieldtype"
)

// The guards below scan every object's fields and never use the RollupsOver
// index: a deploy removes fields from its working snapshot as it goes, and
// the index would still show what it removed (plan 63, departure 19).

// GuardRollupFieldDelete refuses to delete object.field while a live roll-up
// over object uses it as its foreign key, its summarized field or a filter
// field. A roll-up field itself, and any other field, may be deleted.
func GuardRollupFieldDelete(s Snapshot, object, field string) error {
	for _, o := range s.Objects {
		for _, f := range o.Fields {
			def := f.Options.Summary
			if def == nil || !strings.EqualFold(def.Detail, object) {
				continue
			}
			used := strings.EqualFold(def.ForeignKey, field) || strings.EqualFold(def.Field, field)
			for _, item := range def.Filters {
				used = used || strings.EqualFold(item.Field, field)
			}
			if used {
				return contract.Invalid("FIELD_INTEGRITY_EXCEPTION",
					fmt.Sprintf("%s.%s is used by roll-up summary field %s.%s and can't be deleted", object, field, o.Name, f.Name))
			}
		}
	}
	return nil
}

// GuardRollupObjectDelete refuses to delete object while it is the detail of
// a live roll-up on another object.
func GuardRollupObjectDelete(s Snapshot, object string) error {
	for _, o := range s.Objects {
		for _, f := range o.Fields {
			def := f.Options.Summary
			if def == nil || !strings.EqualFold(def.Detail, object) || strings.EqualFold(o.Name, object) {
				continue
			}
			return contract.Invalid("FIELD_INTEGRITY_EXCEPTION",
				fmt.Sprintf("%s is the detail object of roll-up summary field %s.%s and can't be deleted", object, o.Name, f.Name))
		}
	}
	return nil
}

// GuardRollupReference refuses a new master-detail field or Cascade lookup f
// on object after which a price book entry delete could remove a live
// roll-up's detail rows outside the bin's cascade (departure 23). It also
// refuses a new roll-up f over a detail reached already, so a caller that
// skipped rollup.Classify cannot create one.
func GuardRollupReference(s Snapshot, object string, f Field) error {
	if def := f.Options.Summary; def != nil && BinAlongReaches(s, def.Detail) {
		return fail("roll-up summary field %s summarizes %s, whose rows a price book entry delete can remove", f.Name, def.Detail)
	}
	k := f.Options.Kind
	if k != fieldtype.MasterDetail && (k != fieldtype.Lookup || f.Options.DeleteBehavior != "Cascade") {
		return nil
	}
	// A copy that carries f, so the caller's snapshot never changes.
	next := s
	next.Objects = slices.Clone(s.Objects)
	for i := range next.Objects {
		if strings.EqualFold(next.Objects[i].Name, object) {
			next.Objects[i].Fields = append(slices.Clone(next.Objects[i].Fields), f)
		}
	}
	for _, o := range s.Objects {
		for _, r := range o.Fields {
			if r.Options.Summary == nil {
				continue
			}
			detail := r.Options.Summary.Detail
			if !BinAlongReaches(s, detail) && BinAlongReaches(next, detail) {
				return fail("%s would let a price book entry delete the detail rows of roll-up summary field %s.%s", f.Name, o.Name, r.Name)
			}
		}
	}
	return nil
}
