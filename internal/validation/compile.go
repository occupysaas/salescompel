package validation

import (
	"context"
	"regexp"
	"strings"

	"salescompel/internal/formula"
	"salescompel/internal/metadata"
)

// CodeSetupObject marks a rule on a setup object (User, Group, ...) or a flow
// view. Setup writes don't run validation rules yet, and nothing writes the
// flow views, so such a rule is stored but never enforced.
const CodeSetupObject = "setup-object"

// Check compiles the rule and adds a deferred problem for setup objects and
// the flow views.
func Check(snap *metadata.Snapshot, r Rule) (*formula.Checked, []formula.Problem) {
	c, problems := compile(snap, r)
	switch {
	case metadata.IsFlowView(r.Object):
		problems = append(problems, formula.Problem{Code: CodeSetupObject, Message: "Validation rules on flow views never run: nothing writes these objects.", Pos: formula.Pos{Line: 1, Col: 1}})
	case metadata.IsSetupObject(r.Object):
		problems = append(problems, formula.Problem{Code: CodeSetupObject, Message: "Validation rules on setup objects aren't enforced yet.", Pos: formula.Pos{Line: 1, Col: 1}})
	}
	return c, problems
}

func compile(snap *metadata.Snapshot, r Rule) (*formula.Checked, []formula.Problem) {
	return formula.Compile(snap, r.Object, r.Formula, formula.Options{Type: formula.TBool, Blanks: formula.BlankAsBlank, Context: formula.ContextValidation})
}

var objectTypeField = regexp.MustCompile(`(?i)\$ObjectType[[:space:]]*\.[[:space:]]*([A-Za-z_][A-Za-z0-9_]*)[[:space:]]*\.[[:space:]]*Fields[[:space:]]*\.[[:space:]]*([A-Za-z_][A-Za-z0-9_]*)`)
var referencePath = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*(?:[[:space:]]*\.[[:space:]]*[A-Za-z_][A-Za-z0-9_]*)*`)

// Uncompiled rules have no bound reads. Follow each possible relationship
// path from the owner, including every target of a polymorphic lookup.
func textReferences(snap *metadata.Snapshot, r Rule, object, field string) bool {
	// VLOOKUP names its lookup object's fields as $ObjectType.Obj.Fields.F.
	for _, m := range objectTypeField.FindAllStringSubmatch(r.Formula, -1) {
		if strings.EqualFold(m[1], object) && (field == "" || strings.EqualFold(m[2], field)) {
			return true
		}
	}
	for _, path := range referencePath.FindAllString(r.Formula, -1) {
		owners := []string{r.Object}
		parts := strings.Split(path, ".")
		for i, part := range parts {
			name := strings.TrimSpace(part)
			var targets []string
			for _, owner := range owners {
				if i == len(parts)-1 {
					if strings.EqualFold(owner, object) && strings.EqualFold(name, field) {
						return true
					}
					continue
				}
				o, _ := snap.Object(owner)
				for _, f := range o.Fields {
					if f.RelationshipName != nil && strings.EqualFold(*f.RelationshipName, name) {
						if strings.EqualFold(owner, object) && strings.EqualFold(f.Name, field) {
							return true
						}
						targets = append(targets, f.ReferenceTo...)
					}
				}
			}
			owners = targets
		}
	}
	return false
}

func references(snap *metadata.Snapshot, r Rule, object, field string) bool {
	c, p := compile(snap, r)
	if len(p) > 0 {
		if field != "" {
			return textReferences(snap, r, object, field)
		}
		o, _ := snap.Object(object)
		for _, f := range o.Fields {
			if textReferences(snap, r, object, f.Name) {
				return true
			}
		}
		return false
	}
	matches := func(owner, name string) bool {
		return strings.EqualFold(owner, object) && (field == "" || strings.EqualFold(name, field))
	}
	for _, read := range c.Reads {
		owner := r.Object
		for _, hop := range read.Path {
			if matches(owner, hop.Name) {
				return true
			}
			// Compile binds only single-target relationships (formula
			// relationship() requires len(ReferenceTo) == 1), so a compiled
			// path never crosses a polymorphic lookup.
			owner = hop.ReferenceTo[0]
		}
		if matches(owner, read.Field.Name) {
			return true
		}
	}
	for _, f := range c.Prior {
		if matches(r.Object, f.Name) {
			return true
		}
	}
	for _, l := range c.Lookups {
		if matches(l.Object, l.Field.Name) {
			return true
		}
	}
	return false
}

// Referencing returns matching rule names in List order. An empty field matches any field on object.
func Referencing(ctx context.Context, tx formula.Querier, snap *metadata.Snapshot, object, field string) ([]string, error) {
	rules, err := List(ctx, tx, snap.Tenant, "")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, r := range rules {
		// Destructive preflight can already have removed the rule's owning
		// object from its snapshot; its rules go with it at apply time.
		if _, err := snap.Object(r.Object); err != nil {
			continue
		}
		if references(snap, r, object, field) {
			names = append(names, r.FullName())
		}
	}
	return names, nil
}

// DeferredFeature reports whether a problem code marks a feature a later plan
// adds: unsupported-function (including globals), unsupported-field-type
// (including formula fields), currency-cross-object, and setup-object.
// Rules refused only for these are stored but not enforced.
func DeferredFeature(code string) bool {
	switch code {
	case formula.CodeUnsupportedFunction, formula.CodeUnsupportedFieldType, formula.CodeCurrencyCrossObject, CodeSetupObject:
		return true
	default:
		return false
	}
}
