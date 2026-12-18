package metadata

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"salescompel/internal/fieldtype"
)

// Summary is a roll-up summary definition: an aggregate over the rows of a
// custom detail object that reach the master through one master-detail
// field. It is persisted in Options and makes the field calculated.
type Summary struct {
	Detail     string          `json:"detail"`
	ForeignKey string          `json:"foreignKey"`
	Operation  string          `json:"operation"` // count|sum|min|max, stored lower case
	Field      string          `json:"field,omitempty"`
	Filters    []SummaryFilter `json:"filters,omitempty"`
}

// SummaryFilter limits the detail rows a roll-up aggregates. Its operation
// and value are checked by internal/rollup, not here. ValueField names a
// field to compare with instead of a value; a live roll-up refuses it, so a
// stored definition never carries it.
type SummaryFilter struct {
	Field      string `json:"field"`
	Operation  string `json:"operation"`
	Value      string `json:"value"`
	ValueField string `json:"valueField,omitempty"`
}

// MaxRollupsPerObject caps the live roll-up summary fields on one object.
const MaxRollupsPerObject = 25

// Rollup is one roll-up summary field and the master object that carries it.
type Rollup struct {
	Master string
	Field  Field
}

// rollupKinds lists, per operation, the kinds it may summarize. A count
// summarizes no field.
var rollupKinds = map[string][]fieldtype.Kind{
	"count": nil,
	"sum":   {fieldtype.Number, fieldtype.Currency, fieldtype.Percent},
	"min":   {fieldtype.Number, fieldtype.Currency, fieldtype.Percent, fieldtype.Date, fieldtype.DateTime},
	"max":   {fieldtype.Number, fieldtype.Currency, fieldtype.Percent, fieldtype.Date, fieldtype.DateTime},
}

// rollupField finds the field of o named name, case-insensitively.
func rollupField(o Object, name string) (Field, bool) {
	for _, f := range o.Fields {
		if strings.EqualFold(f.Name, name) {
			return f, true
		}
	}
	return Field{}, false
}

// BuildRollupChange builds in against target without its field named
// in.Name, so a changed or redeployed roll-up passes the name check and the
// per-object limit leaves the old field out. The caller's target is not
// modified. A same-name field that is not a roll-up is never replaced.
func BuildRollupChange(in FieldInput, target Object, snapshot Snapshot) (Field, ColumnDDL, error) {
	if in.Type != string(fieldtype.RollupSummary) {
		return Field{}, ColumnDDL{}, fail("type %q is not a roll-up summary", in.Type)
	}
	if old, ok := rollupField(target, in.Name); ok && old.Options.Summary == nil {
		return Field{}, ColumnDDL{}, fail("field %s is not a roll-up summary field", old.Name)
	}
	fields := make([]Field, 0, len(target.Fields))
	for _, f := range target.Fields {
		if !strings.EqualFold(f.Name, in.Name) {
			fields = append(fields, f)
		}
	}
	target.Fields = fields
	return buildRollup(in, target, snapshot)
}

// buildRollup checks a roll-up summary request against the catalog and
// derives the calculated field of its result's kind and the column DDL.
func buildRollup(in FieldInput, target Object, snapshot Snapshot) (Field, ColumnDDL, error) {
	ddl := ColumnDDL{}
	if in.Summary == nil {
		return Field{}, ddl, fail("a roll-up summary field needs a summary definition")
	}
	refused := []struct {
		name string
		set  bool
	}{
		{"required", in.Required},
		{"reference to", in.ReferenceTo != ""},
		{"delete behavior", in.DeleteBehavior != ""},
		{"reparentable", in.Reparentable},
		{"display format", in.DisplayFormat != ""},
		{"starting number", in.StartingNumber != 0},
		{"visible lines", in.VisibleLines != 0},
		{"relationship name", in.RelationshipName != ""},
		{"child relationship name", in.ChildRelationshipName != ""},
		{"length", in.Length != 0},
		{"precision", in.Precision != 0},
		{"scale", in.Scale != 0},
		{"default", in.Default != nil},
		{"default formula", in.DefaultFormula != nil},
		{"values", len(in.Values) > 0},
		{"restricted", in.Restricted},
		{"unique", in.Unique},
		{"external ID", in.ExternalID},
	}
	for _, r := range refused {
		if r.set {
			return Field{}, ddl, fail("%s does not apply to a roll-up summary field", r.name)
		}
	}
	if !ValidAPIName(in.Name) || !validLabel(in.Label) {
		return Field{}, ddl, fail("invalid name or label")
	}
	if _, taken := rollupField(target, in.Name); taken {
		return Field{}, ddl, errors.New("field already exists")
	}
	if schemaFixed(target.Name) {
		return Field{}, ddl, fail("%s cannot carry a roll-up summary field: its schema can't be changed", target.Name)
	}
	def := in.Summary
	detail, err := snapshot.Object(def.Detail)
	if err != nil {
		return Field{}, ddl, fail("roll-up detail object %q does not exist", def.Detail)
	}
	if detail.Standard {
		return Field{}, ddl, fail("roll-up detail object %s is not a custom object", detail.Name)
	}
	fk, ok := rollupField(detail, def.ForeignKey)
	if !ok {
		return Field{}, ddl, fail("roll-up foreign key %q is not a field of %s", def.ForeignKey, detail.Name)
	}
	if fk.Options.Kind != fieldtype.MasterDetail {
		return Field{}, ddl, fail("roll-up foreign key %s is not a master-detail field", fk.Name)
	}
	if len(fk.ReferenceTo) == 0 || !strings.EqualFold(fk.ReferenceTo[0], target.Name) {
		return Field{}, ddl, fail("roll-up foreign key %s does not point to %s", fk.Name, target.Name)
	}
	op := strings.ToLower(def.Operation)
	allowed, known := rollupKinds[op]
	if !known {
		return Field{}, ddl, fail("roll-up operation %q is not count, sum, min or max", def.Operation)
	}
	if op == "count" && def.Field != "" {
		return Field{}, ddl, fail("a count roll-up takes no summarized field")
	}
	if op != "count" && def.Field == "" {
		return Field{}, ddl, fail("a %s roll-up needs a summarized field", op)
	}
	var summarized Field
	if op != "count" {
		if summarized, err = summarizedField(detail, def.Field, op, allowed); err != nil {
			return Field{}, ddl, err
		}
	}
	var filters []SummaryFilter
	for _, item := range def.Filters {
		if item.ValueField != "" {
			return Field{}, ddl, fail("filter on %s compares with another field, which a roll-up does not support", item.Field)
		}
		ff, err := filterField(detail, item.Field)
		if err != nil {
			return Field{}, ddl, err
		}
		filters = append(filters, SummaryFilter{Field: ff.Name, Operation: item.Operation, Value: item.Value})
	}
	if len(RollupsOn(target)) >= MaxRollupsPerObject {
		return Field{}, ddl, fail("an object can have at most %d roll-up summary fields", MaxRollupsPerObject)
	}
	stored := Summary{Detail: detail.Name, ForeignKey: fk.Name, Operation: op, Field: summarized.Name, Filters: filters}
	k, p, s := fieldtype.Number, 18, 0
	switch op {
	case "sum":
		k = summarized.Options.Kind
		_, s = summarized.NumericBounds()
	case "min", "max":
		k = summarized.Options.Kind
		if k.Numeric() {
			p, s = summarized.NumericBounds()
			if p < 1 {
				p, s = 18, 0
			}
		}
	}
	f := Field{ID: randomID(), Name: in.Name, Label: in.Label, Calculated: true, Nillable: true, Options: Options{Kind: k, Summary: &stored}}
	f.Column = "f_" + f.ID
	switch k {
	case fieldtype.Date:
		ddl.Type = "date"
	case fieldtype.DateTime:
		ddl.Type = "timestamptz"
	default:
		f.Precision, f.Scale = p, s
		ddl.Type = fmt.Sprintf("numeric(%d,%d)", p, s)
	}
	if op == "count" || op == "sum" {
		// A master with no detail rows counts and sums to zero (D63-03).
		ddl.Type += " DEFAULT 0"
	}
	return Complete(f), ddl, nil
}

// summarizedField checks the detail field a sum, min or max aggregates.
func summarizedField(detail Object, name, op string, allowed []fieldtype.Kind) (Field, error) {
	f, ok := rollupField(detail, name)
	switch {
	case !ok:
		return Field{}, fail("summarized field %q is not a field of %s", name, detail.Name)
	case IsAuditField(f.Name):
		return Field{}, fail("summarized field %s is a system audit field", f.Name)
	case IsViewDateField(f.Name):
		return Field{}, fail("summarized field %s is a per-user view date", f.Name)
	case f.Options.Kind == fieldtype.AutoNumber:
		return Field{}, fail("summarized field %s is an auto number field", f.Name)
	case f.Calculated:
		return Field{}, fail("summarized field %s is calculated", f.Name)
	}
	for _, k := range allowed {
		if f.Options.Kind == k {
			return f, nil
		}
	}
	return Field{}, fail("a %s roll-up cannot summarize a %s field", op, f.Options.Kind)
}

// filterField checks the detail field a roll-up filter reads.
func filterField(detail Object, name string) (Field, error) {
	f, ok := rollupField(detail, name)
	switch {
	case !ok:
		return Field{}, fail("filter field %q is not a field of %s", name, detail.Name)
	case IsAuditField(f.Name):
		return Field{}, fail("filter field %s is a system audit field", f.Name)
	case IsViewDateField(f.Name):
		return Field{}, fail("filter field %s is a per-user view date", f.Name)
	case f.Calculated:
		return Field{}, fail("filter field %s is calculated", f.Name)
	}
	switch k := f.Options.Kind; k {
	case fieldtype.LongTextArea, fieldtype.MultiselectPicklist, fieldtype.Lookup, fieldtype.MasterDetail:
		return Field{}, fail("filter field %s cannot be a %s field", f.Name, k)
	}
	return f, nil
}

// RollupsOn lists o's roll-up summary fields in field order, or nil.
func RollupsOn(o Object) []Field {
	var out []Field
	for _, f := range o.Fields {
		if f.Options.Summary != nil {
			out = append(out, f)
		}
	}
	return out
}

// RollupsOver lists the roll-up summary fields that summarize detail, in
// object order and then field order, or nil. A snapshot read by
// LoadSnapshot answers from its index; one built by hand scans. The index
// reflects the catalog as loaded: code that changes a loaded snapshot's
// Objects or Fields (deploy's working snapshot) must not use RollupsOver.
func (s Snapshot) RollupsOver(detail string) []Rollup {
	if s.rollupsIndexed {
		// Resolve the name as Object does, so the index and the scan agree
		// on every spelling the catalog accepts.
		if o, err := s.Object(detail); err == nil {
			detail = o.Name
		}
		// A copy, so a caller's change never reaches the shared index.
		return slices.Clone(s.rollups[strings.ToLower(detail)])
	}
	var out []Rollup
	for _, o := range s.Objects {
		for _, f := range o.Fields {
			if f.Options.Summary != nil && strings.EqualFold(f.Options.Summary.Detail, detail) {
				out = append(out, Rollup{Master: o.Name, Field: f})
			}
		}
	}
	return out
}

// indexRollups builds the RollupsOver index from s's fields. The map stays
// nil when s holds no roll-up.
func indexRollups(s *Snapshot) {
	s.rollups = nil
	for _, o := range s.Objects {
		for _, f := range o.Fields {
			if f.Options.Summary == nil {
				continue
			}
			if s.rollups == nil {
				s.rollups = map[string][]Rollup{}
			}
			key := strings.ToLower(f.Options.Summary.Detail)
			if d, err := s.Object(f.Options.Summary.Detail); err == nil {
				key = strings.ToLower(d.Name)
			}
			s.rollups[key] = append(s.rollups[key], Rollup{Master: o.Name, Field: f})
		}
	}
	s.rollupsIndexed = true
}

// binAlongRoots are the objects a delete hook removes along with another
// record, outside the deleted record's own cascade (binAlong in
// internal/records/bin.go).
var binAlongRoots = []string{"PricebookEntry"}

// BinAlongReaches reports whether deleting a row of a binAlongRoots object
// can cascade to object: object is a root, or has a master-detail field or a
// Cascade lookup to a root or to an object that is itself reached. It scans
// s.Objects and never uses the RollupsOver index.
func BinAlongReaches(s Snapshot, object string) bool {
	return binAlongReaches(s, object, map[string]bool{})
}

func binAlongReaches(s Snapshot, object string, seen map[string]bool) bool {
	for _, root := range binAlongRoots {
		if strings.EqualFold(root, object) {
			return true
		}
	}
	key := strings.ToLower(object)
	if seen[key] {
		return false
	}
	seen[key] = true
	o, err := s.Object(object)
	if err != nil {
		return false
	}
	for _, f := range o.Fields {
		k := f.Options.Kind
		if k != fieldtype.MasterDetail && (k != fieldtype.Lookup || f.Options.DeleteBehavior != "Cascade") {
			continue
		}
		for _, parent := range f.ReferenceTo {
			if binAlongReaches(s, parent, seen) {
				return true
			}
		}
	}
	return false
}
