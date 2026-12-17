package metadeploy

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/fieldtype"
	"salescompel/internal/formula"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"slices"
	"strconv"
	"strings"
)

func integer(n *mdapi.Node, k string) int { i, _ := strconv.Atoi(n.Value(k)); return i }
func field(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	n := c.Node
	name := n.Value("fullName")
	typ := n.Value("type")
	kind := typ
	aliases := map[string]string{"Summary": "RollupSummary", "Location": "Geolocation", "Html": "RichTextArea", "URL": "Url", "Time": "Time", "Hierarchy": "Hierarchy", "ExternalLookup": "ExternalLookup", "IndirectLookup": "IndirectLookup", "MetadataRelationship": "MetadataRelationship", "File": "File"}
	mapped, special := aliases[typ]
	if special {
		kind = mapped
	}
	k, err := fieldtype.ParseKind(kind)
	if err != nil && !special {
		m := message(c)
		m.FullName = c.Parent
		m.ComponentType = "CustomObject"
		m.Success = false
		m.ProblemType = "Error"
		m.Problem = fmt.Sprintf("Error parsing file: '%s' is not a valid value for the enum 'FieldType'", typ)
		pos := n.Child("type")
		if pos == nil {
			pos = n
		}
		m.LineNumber = pos.Line
		m.ColumnNumber = pos.Col
		return []mdapi.DeployMessage{m}, nil
	}
	if missingStandard(s, c.Parent) {
		return keep(c)
	}
	if summaryField(n) {
		return rollupField(ctx, s, c)
	}
	if n.Child("formula") != nil {
		kind = "Formula"
		k = fieldtype.Formula
	}
	vs := n.Child("valueSet")
	if k.Stored() || !k.Active() || (vs != nil && vs.Child("valueSetName") != nil) {
		return storedField(ctx, s, c, kind)
	}
	o, err := s.Object(c.Parent)
	if err != nil {
		return failure(c, "In field: object - no CustomObject named "+c.Parent+" found")
	}
	in := metadata.FieldInput{Object: o.Name, Name: name, Label: n.Value("label"), Type: kind, Length: integer(n, "length"), Precision: integer(n, "precision"), Scale: integer(n, "scale"), VisibleLines: integer(n, "visibleLines"), Required: n.Value("required") == "true", ReferenceTo: n.Value("referenceTo"), ChildRelationshipName: n.Value("relationshipName"), DisplayFormat: n.Value("displayFormat"), StartingNumber: int64(integer(n, "startingNumber")), DeleteBehavior: n.Value("deleteConstraint"), Reparentable: n.Value("reparentableMasterDetail") == "true", ExternalID: n.Value("externalId") == "true", Unique: n.Value("unique") == "true"}
	// defaultValue is a formula on a type that takes one (Plan 64); on any
	// other it stays a plain default, as before: Checkbox's true or false, a
	// multi-select picklist's value, or refused by BuildField.
	if d := n.Child("defaultValue"); d != nil {
		text := d.Text
		if metadata.DefaultFormulaKind(k) {
			in.DefaultFormula = &text
		} else {
			in.Default = &text
		}
	}
	if vs != nil {
		in.Restricted = vs.Value("restricted") == "true"
		if def := vs.Child("valueSetDefinition"); def != nil {
			for _, v := range def.Children {
				if v.Name == "value" {
					value := v.Value("fullName")
					label := v.Value("label")
					if label == "" {
						label = value
					}
					in.Values = append(in.Values, metadata.PicklistValue{Value: value, Label: label, Active: v.Value("isActive") != "false", DefaultValue: v.Value("default") == "true"})
				}
			}
		}
	}
	if f, err := s.Field(o.Name, name); err == nil {
		return updateField(s, c, in, f)
	}
	if slices.ContainsFunc(s.Stored, func(f metadata.StoredField) bool { return f.Object == o.Name && f.Name == name }) {
		return failure(c, "SalesCompel cannot change type on an existing field yet")
	}
	if in.ReferenceTo != "" {
		if missingStandard(s, in.ReferenceTo) {
			return keep(c)
		}
		if _, err := s.Object(in.ReferenceTo); err != nil || metadata.IsFlowView(in.ReferenceTo) {
			return failure(c, "In field: referenceTo - no CustomObject named "+in.ReferenceTo+" found")
		}
	}
	hasRows := false
	if in.Required && o.ID != "" {
		if err := s.Tx.QueryRow(ctx, "select exists(select from "+o.TableSQL()+" where tenant_id=$1)", s.Tenant).Scan(&hasRows); err != nil {
			return failure(c, err.Error())
		}
	}
	f, _, err := metadata.BuildField(in, o, s.Snapshot, hasRows)
	if err != nil {
		return failure(c, err.Error())
	}
	// As createFieldTx checks at the step, so the deploy names the component.
	if err := metadata.GuardRollupReference(s.Snapshot, o.Name, f); err != nil {
		return failure(c, err.Error())
	}
	var messages []mdapi.DeployMessage
	if f.DefaultValueFormula != nil {
		var refused string
		if messages, refused = checkDefault(s, c, o.Name, f, true); refused != "" {
			return failure(c, refused)
		}
	}
	for i := range s.Objects {
		if s.Objects[i].Name == o.Name {
			s.Objects[i].Fields = append(s.Objects[i].Fields, f)
			break
		}
	}
	return messages, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		_, err := metadata.CreateFieldTx(ctx, tx, s.Tenant, in)
		return err == nil, err == nil, err
	}}
}
func updateField(s *Snapshot, c mdapi.Component, in metadata.FieldInput, f metadata.Field) ([]mdapi.DeployMessage, *Step) {
	n := c.Node
	bad := ""
	switch {
	case in.Type != string(f.Kind()), f.Options.Summary != nil:
		// A plain node over a live roll-up of the same result kind is a
		// change of type as well: applying it would only relabel the field.
		bad = "type"
	case n.Child("length") != nil && in.Length != f.Length:
		bad = "length"
	case n.Child("precision") != nil && in.Precision != f.Precision:
		bad = "precision"
	case n.Child("scale") != nil && in.Scale != f.Scale:
		bad = "scale"
	case n.Child("required") != nil && in.Required == f.Nillable:
		bad = "required"
	case n.Child("unique") != nil && (n.Value("unique") == "true") != f.Unique:
		bad = "unique"
	case n.Child("externalId") != nil && (n.Value("externalId") == "true") != f.ExternalID:
		bad = "externalId"
	case in.ReferenceTo != "" && !slices.Contains(f.ReferenceTo, in.ReferenceTo):
		bad = "referenceTo"
	}
	if n.Child("valueSet") != nil {
		for _, v := range f.PicklistValues {
			if !slices.ContainsFunc(in.Values, func(new metadata.PicklistValue) bool { return new.Value == v.Value }) {
				bad = "picklist values"
				break
			}
		}
	}
	if bad != "" {
		return failure(c, "SalesCompel cannot change "+bad+" on an existing field yet")
	}
	// A plain default is refused where BuildField refuses it on a new field;
	// a Checkbox's or multi-select picklist's is kept as it was.
	if in.Default != nil && f.Kind() != fieldtype.Checkbox && f.Kind() != fieldtype.MultiselectPicklist {
		return failure(c, "default does not apply to "+string(f.Kind()))
	}
	// A custom field that can carry a default formula takes the node's: none
	// drops it. A standard field or one records cannot set on create keeps
	// its own; a wanted one is reported, not applied.
	defaults := metadata.DefaultFormulaKind(f.Kind())
	wanted := in.DefaultFormula
	var messages []mdapi.DeployMessage
	if defaults && (!strings.HasSuffix(f.Name, "__c") || !f.Createable) {
		defaults = false
		if wanted != nil {
			messages = defaultIgnored(c)
		}
	}
	differs := false
	if defaults {
		old := f.DefaultValueFormula
		differs = (wanted == nil) != (old == nil) || wanted != nil && *wanted != *old
	}
	if defaults && wanted != nil {
		next := f
		next.DefaultValueFormula = wanted
		var refused string
		// An unchanged default that is still refused only reports why.
		if messages, refused = checkDefault(s, c, in.Object, next, differs); refused != "" {
			return failure(c, refused)
		}
	}
	return messages, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		changed := false
		var err error
		if in.Label != "" {
			changed, err = metadata.UpdateFieldLabelTx(ctx, tx, s.Tenant, in.Object, in.Name, in.Label)
		}
		if err != nil {
			return false, false, err
		}
		if differs {
			updated, err := metadata.UpdateFieldDefaultFormulaTx(ctx, tx, s.Tenant, in.Object, in.Name, wanted)
			if err != nil {
				return false, false, err
			}
			changed = changed || updated
		}
		if len(in.Values) > 0 {
			count, err := metadata.AddPicklistValuesTx(ctx, tx, s.Tenant, in.Object, in.Name, in.Values)
			return changed || count > 0, false, err
		}
		return changed, false, nil
	}}
}

const defaultStoredText = "The default value is stored by SalesCompel and returned on retrieve; not applied."

// defaultIgnoredText is the Info message of an existing standard field, or
// one records cannot set on create, whose node carries a default formula:
// the field is updated, its default formula stays as it was.
const defaultIgnoredText = "The default value is not stored by SalesCompel on a standard field or a field that cannot be created; not applied."

func defaultIgnored(c mdapi.Component) []mdapi.DeployMessage {
	m := message(c)
	m.ProblemType = "Info"
	m.Problem = defaultIgnoredText
	return []mdapi.DeployMessage{m}
}

// DefaultStored is the Info message of a checked field whose default-value
// formula is stored and not applied (the dry run reports it), or "".
func DefaultStored(c Checked) string {
	if c.Component.Type != "CustomField" {
		return ""
	}
	for _, m := range c.Messages {
		if m.ProblemType == "Info" && strings.HasPrefix(m.Problem, defaultStoredText+" ") {
			return m.Problem
		}
	}
	return ""
}

// checkDefault compiles f's default-value formula. When strict, a problem
// no later plan solves refuses the component with the formula error; any
// other problem keeps the default stored, with the reason as an Info message.
func checkDefault(s *Snapshot, c mdapi.Component, object string, f metadata.Field, strict bool) ([]mdapi.DeployMessage, string) {
	_, problems := formula.CompileDefault(&s.Snapshot, object, f)
	if len(problems) == 0 {
		return nil, ""
	}
	for _, p := range problems {
		if strict && !formula.DeferredField(p.Code) {
			return nil, ruleProblemText(p)
		}
	}
	m := message(c)
	m.ProblemType = "Info"
	m.Problem = defaultStoredText + " " + problems[0].Message
	return []mdapi.DeployMessage{m}, ""
}

func storedField(ctx context.Context, s *Snapshot, c mdapi.Component, kind string) ([]mdapi.DeployMessage, *Step) {
	n := c.Node
	name := n.Value("fullName")
	label := n.Value("label")
	o, e := s.Object(c.Parent)
	if e != nil {
		return failure(c, "In field: object - no CustomObject named "+c.Parent+" found")
	}
	if !metadata.ValidAPIName(name) || label == "" {
		return failure(c, "invalid stored definition name or label")
	}
	if f, e := s.Field(c.Parent, name); e == nil && (f.Formula == nil || kind != "Formula") {
		return failure(c, "SalesCompel cannot change type on an existing field yet")
	}
	messages := info(c)
	if kind == "Formula" {
		var refused string
		if messages, refused = formulaField(ctx, s, c); refused != "" {
			return failure(c, refused)
		}
	}
	exists := false
	for _, f := range s.Stored {
		if f.Object == c.Parent && f.Name == name {
			if f.Kind != kind {
				return failure(c, "SalesCompel cannot change type on an existing field yet")
			}
			exists = true
			break
		}
	}
	if !exists {
		s.Stored = append(s.Stored, metadata.StoredField{Object: c.Parent, Name: name, Kind: kind, Label: label})
	}
	raw, _ := json.Marshal(map[string]string{"name": name, "label": label, "type": kind, "xml": string(n.Marshal())})
	return messages, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		if exists {
			tag, err := tx.Exec(ctx, "update sc_catalog.artifacts set source=$4,kind=$5 where tenant_id=$1 and object_id=$2 and api_name=$3 and not active and source is distinct from $4", s.Tenant, o.ID, name, raw, kind)
			return tag.RowsAffected() > 0, false, err
		}
		_, err := metadata.CreateMetadataStoredFieldTx(ctx, tx, s.Tenant, c.Parent, raw)
		return err == nil, err == nil, err
	}}
}
