// Package rollup decides whether a roll-up summary definition becomes a live
// calculated field, stays a stored artifact, or is refused.
package rollup

import (
	"errors"
	"fmt"
	"strings"

	"salescompel/internal/metadata"
)

// Verdict is the outcome of classifying a roll-up summary definition.
type Verdict int

const (
	// Supported definitions become live calculated fields.
	Supported Verdict = iota
	// Unsupported definitions are kept as stored artifacts with a reason.
	Unsupported
	// Invalid definitions are refused with the failed check's message.
	Invalid
)

// Computed reports whether object.field is a formula or roll-up that the
// catalog keeps or the same bundle adds. nil means the snapshot alone.
type Computed func(object, field string) bool

// operations are the roll-up operations, in their stored lower-case form.
var operations = []string{"count", "sum", "min", "max"}

// Operation returns the stored form of a roll-up operation written in any
// case, and false when op is not one.
func Operation(op string) (string, bool) {
	lower := strings.ToLower(op)
	for _, known := range operations {
		if lower == known {
			return known, true
		}
	}
	return "", false
}

// Classify decides what a roll-up summary definition becomes. The reasons a
// live roll-up cannot be calculated are checked first, then the filters,
// then the definition is built against the master. It scans the snapshot's
// fields and never uses the RollupsOver index, because a deploy changes its
// working snapshot as it goes. in is not modified.
func Classify(s metadata.Snapshot, computed Computed, in metadata.FieldInput) (Verdict, string, error) {
	if in.Type != "RollupSummary" {
		return Invalid, "", fmt.Errorf("type %q is not a roll-up summary", in.Type)
	}
	if in.Summary == nil {
		return Invalid, "", errors.New("a roll-up summary field needs a summary definition")
	}
	master, err := s.Object(in.Object)
	if err != nil {
		return Invalid, "", err
	}
	if detail, err := s.Object(in.Summary.Detail); err == nil {
		if reason := detailReason(s, detail); reason != "" {
			return Unsupported, reason, nil
		}
		if reason := operandReason(s, computed, detail, in.Summary); reason != "" {
			return Unsupported, reason, nil
		}
		reason, err := CheckFilters(detail, in.Summary.Filters)
		if err != nil {
			return Invalid, "", err
		}
		if reason != "" {
			return Unsupported, reason, nil
		}
	}
	normal, err := normalise(in)
	if err != nil {
		return Invalid, "", err
	}
	if old, ok := fieldNamed(master, in.Name); ok && old.Options.Summary != nil {
		_, _, err = metadata.BuildRollupChange(normal, master, s)
	} else {
		_, _, err = metadata.BuildField(normal, master, s, false)
	}
	if err != nil {
		return Invalid, "", err
	}
	return Supported, "", nil
}

// detailReason reports why rows of detail cannot feed a live roll-up.
func detailReason(s metadata.Snapshot, detail metadata.Object) string {
	if detail.Standard {
		return "the detail object is a standard object"
	}
	if metadata.BinAlongReaches(s, detail.Name) {
		return "a price book entry cascade can delete the detail rows"
	}
	return ""
}

// operandReason reports a summarized or filter field that is itself
// calculated (G63-03, G63-04), then a filter field kept only as a stored
// definition (G63-23). References that do not resolve are left to the later
// checks.
func operandReason(s metadata.Snapshot, computed Computed, detail metadata.Object, def *metadata.Summary) string {
	if def.Field != "" {
		if name, err := FieldRef(detail.Name, def.Field); err == nil && isComputed(s, computed, detail, name) {
			return "the summarized field is a formula or a roll-up"
		}
	}
	for _, item := range def.Filters {
		if name, err := FieldRef(detail.Name, item.Field); err == nil && isComputed(s, computed, detail, name) {
			return "a filter field is a formula or a roll-up"
		}
	}
	for _, item := range def.Filters {
		if name, err := FieldRef(detail.Name, item.Field); err == nil && storedOnly(s, detail, name) {
			return "a filter field is kept only as a stored definition"
		}
	}
	return ""
}

// storedOnly reports whether detail's field name is not a live field but is
// kept as a stored definition (a Time field, a picklist on a global value
// set): a valid reference that a live roll-up has no column to filter on.
func storedOnly(s metadata.Snapshot, detail metadata.Object, name string) bool {
	if _, ok := fieldNamed(detail, name); ok {
		return false
	}
	for _, stored := range s.Stored {
		if strings.EqualFold(stored.Object, detail.Name) && strings.EqualFold(stored.Name, name) {
			return true
		}
	}
	return false
}

// isComputed reports whether detail's field name is calculated in the
// catalog, kept as a stored formula or roll-up artifact, or computed by the
// caller's bundle.
func isComputed(s metadata.Snapshot, computed Computed, detail metadata.Object, name string) bool {
	f, ok := fieldNamed(detail, name)
	if ok && f.Calculated {
		return true
	}
	if ok {
		name = f.Name // the catalog's spelling, for the caller's computed
	}
	for _, stored := range s.Stored {
		if strings.EqualFold(stored.Object, detail.Name) && strings.EqualFold(stored.Name, name) &&
			(stored.Kind == "Formula" || stored.Kind == "RollupSummary") {
			return true
		}
	}
	return computed != nil && computed(detail.Name, name)
}

// fieldNamed finds the field of o named name, case-insensitively.
func fieldNamed(o metadata.Object, name string) (metadata.Field, bool) {
	for _, f := range o.Fields {
		if strings.EqualFold(f.Name, name) {
			return f, true
		}
	}
	return metadata.Field{}, false
}

// normalise returns a copy of in with the operation in its stored form and
// every field reference bare. in and its summary are not modified.
func normalise(in metadata.FieldInput) (metadata.FieldInput, error) {
	def := *in.Summary
	op, ok := Operation(def.Operation)
	if !ok {
		return in, fmt.Errorf("roll-up operation %q is not count, sum, min or max", def.Operation)
	}
	def.Operation = op
	var err error
	if def.ForeignKey, err = FieldRef(def.Detail, def.ForeignKey); err != nil {
		return in, err
	}
	if def.Field, err = FieldRef(def.Detail, def.Field); err != nil {
		return in, err
	}
	if in.Summary.Filters != nil {
		def.Filters = make([]metadata.SummaryFilter, len(in.Summary.Filters))
		for i, item := range in.Summary.Filters {
			if item.Field, err = FieldRef(def.Detail, item.Field); err != nil {
				return in, err
			}
			def.Filters[i] = item
		}
	}
	in.Summary = &def
	return in, nil
}
