package metadeploy

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/fieldtype"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/rollup"
)

const changeTypeText = "SalesCompel cannot change type on an existing field yet"

// summaryField reports a CustomField node that defines a roll-up summary:
// type Summary and no formula (a formula wins, as field() treats it).
func summaryField(n *mdapi.Node) bool {
	return n != nil && n.Value("type") == "Summary" && n.Child("formula") == nil
}

// computedNode reports a CustomField node whose value is calculated: a
// formula or a roll-up summary.
func computedNode(n *mdapi.Node) bool {
	return n != nil && (n.Child("formula") != nil || n.Value("type") == "Summary")
}

// summaryInput reads the roll-up definition of a CustomField component on
// master o. summaryForeignKey must be qualified with the detail object; the
// summarized field and each filter field may be bare or qualified with it,
// and come out bare. A known operation comes out lower case; an unknown one
// is kept as written, so the classification reports it.
func summaryInput(o metadata.Object, c mdapi.Component) (metadata.FieldInput, error) {
	n := c.Node
	in := metadata.FieldInput{Object: o.Name, Name: n.Value("fullName"), Label: n.Value("label"), Type: string(fieldtype.RollupSummary)}
	parts := strings.Split(n.Value("summaryForeignKey"), ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return in, errors.New("summaryForeignKey must be written as the detail object and its master-detail field, for example Detail__c.Master__c")
	}
	detail := parts[0]
	op := n.Value("summaryOperation")
	if known, ok := rollup.Operation(op); ok {
		op = known
	}
	def := &metadata.Summary{Detail: detail, ForeignKey: parts[1], Operation: op}
	var err error
	if def.Field, err = rollup.FieldRef(detail, n.Value("summarizedField")); err != nil {
		return in, err
	}
	for _, item := range n.Children {
		if item.Name != "summaryFilterItems" {
			continue
		}
		name, err := rollup.FieldRef(detail, item.Value("field"))
		if err != nil {
			return in, err
		}
		def.Filters = append(def.Filters, metadata.SummaryFilter{Field: name, Operation: item.Value("operation"), Value: item.Value("value"), ValueField: item.Value("valueField")})
	}
	in.Summary = def
	return in, nil
}

// infoWith is info(c) with the reason the definition stays stored. The dry
// run (Task 15) reads the reason back from the text after " Reason: ", so
// that marker and the closing period must stay as they are.
func infoWith(c mdapi.Component, reason string) []mdapi.DeployMessage {
	ms := info(c)
	ms[0].Problem = storedText + " Reason: " + reason + "."
	return ms
}

// computedField reports whether object.field is calculated: a formula or a
// Summary field of this bundle, a stored Formula or RollupSummary
// definition, or a calculated catalog field.
func (s *Snapshot) computedField(object, field string) bool {
	if s.computed[strings.ToLower(object+"."+field)] {
		return true
	}
	for _, f := range s.Stored {
		if strings.EqualFold(f.Object, object) && strings.EqualFold(f.Name, field) && (f.Kind == "Formula" || f.Kind == "RollupSummary") {
			return true
		}
	}
	f, err := s.Field(object, field)
	return err == nil && f.Calculated
}

// rollupField validates a roll-up summary field. A supported definition
// becomes a live field (new, converted from a stored definition, or a
// change of a live roll-up); an unsupported one is stored with its reason;
// an invalid one fails with the check's message.
func rollupField(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	o, err := s.Object(c.Parent)
	if err != nil {
		return failure(c, "In field: object - no CustomObject named "+c.Parent+" found")
	}
	name := c.Node.Value("fullName")
	live, liveErr := s.Field(o.Name, name)
	hasLive := liveErr == nil
	if hasLive && live.Options.Summary == nil {
		// Before Classify, so the build's "already exists" never shows.
		return failure(c, changeTypeText)
	}
	in, err := summaryInput(o, c)
	if err != nil {
		return failure(c, err.Error())
	}
	verdict, reason, err := rollup.Classify(s.Snapshot, s.computedField, in)
	if detail := in.Summary.Detail; missingStandard(s, detail) {
		// Classify checks only details the catalog has; a standard object
		// SalesCompel lacks is kept as text, as its own fields are.
		verdict, reason, err = rollup.Unsupported, "the detail object is a standard object", nil
	}
	if err == nil && verdict == rollup.Invalid {
		err = errors.New("the roll-up summary definition is not valid")
	}
	if err != nil {
		return failure(c, err.Error())
	}
	if verdict == rollup.Unsupported {
		if hasLive {
			return failure(c, "SalesCompel cannot keep this definition on the live roll-up summary field: "+reason)
		}
		ms, step := storedField(ctx, s, c, string(fieldtype.RollupSummary))
		if step != nil {
			ms = infoWith(c, reason)
		}
		return ms, step
	}
	if hasLive {
		return changeRollup(s, c, o, live, in)
	}
	stored := slices.IndexFunc(s.Stored, func(f metadata.StoredField) bool {
		return strings.EqualFold(f.Object, o.Name) && strings.EqualFold(f.Name, name)
	})
	if stored >= 0 && s.Stored[stored].Kind != string(fieldtype.RollupSummary) {
		return failure(c, changeTypeText)
	}
	f, _, err := metadata.BuildField(in, o, s.Snapshot, false)
	if err != nil {
		return failure(c, err.Error())
	}
	setField(s, o.Name, f)
	if stored >= 0 {
		s.Stored = slices.Delete(s.Stored, stored, stored+1)
		// The component existed as a stored definition, so the deploy reports
		// it changed, not created, as an update of a stored definition does.
		return nil, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
			_, err := metadata.ConvertStoredRollupTx(ctx, tx, s.Tenant, in)
			return err == nil, false, err
		}}
	}
	return nil, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		_, err := metadata.CreateFieldTx(ctx, tx, s.Tenant, in)
		return err == nil, err == nil, err
	}}
}

// changeRollup validates a supported definition over the live roll-up old.
// What RollupChange names is refused; the rest is changed in place.
func changeRollup(s *Snapshot, c mdapi.Component, o metadata.Object, old metadata.Field, in metadata.FieldInput) ([]mdapi.DeployMessage, *Step) {
	next, _, err := metadata.BuildRollupChange(in, o, s.Snapshot)
	if err != nil {
		return failure(c, err.Error())
	}
	if what := metadata.RollupChange(old, next); what != "" {
		return failure(c, "SalesCompel cannot change "+what+" on an existing field yet")
	}
	// Id, column, kind, precision and scale stay the old field's, as
	// UpdateRollupTx keeps them.
	updated := old
	updated.Label = next.Label
	updated.Options.Summary = next.Options.Summary
	setField(s, o.Name, updated)
	return nil, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		changed, err := metadata.UpdateRollupTx(ctx, tx, s.Tenant, in)
		return changed, false, err
	}}
}

// setField replaces the field of the working snapshot's object that has
// f's name, or appends f when there is none.
func setField(s *Snapshot, object string, f metadata.Field) {
	for i := range s.Objects {
		if s.Objects[i].Name != object {
			continue
		}
		fields := s.Objects[i].Fields
		if k := slices.IndexFunc(fields, func(old metadata.Field) bool { return strings.EqualFold(old.Name, f.Name) }); k >= 0 {
			// A new slice, so a snapshot that shares the old one is not changed.
			fields = slices.Clone(fields)
			fields[k] = f
			s.Objects[i].Fields = fields
		} else {
			s.Objects[i].Fields = append(fields, f)
		}
		return
	}
}
