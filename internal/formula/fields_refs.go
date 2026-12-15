package formula

import (
	"strings"

	"salescompel/internal/metadata"
)

// DeferredField reports a problem code for a feature a later plan adds
// (functions, globals, field types, cross-object currency, the Time return
// type). A formula field refused only for these is stored, not calculated,
// instead of being refused.
func DeferredField(code string) bool {
	switch code {
	case CodeUnsupportedFunction, CodeUnsupportedFieldType, CodeCurrencyCrossObject, CodeFieldReturnType:
		return true
	}
	return false
}

// ReferencingFields lists the live formula fields, as Object.Field, that
// read field on object, directly, through a relationship or through another
// formula field. An empty field matches every field of object and leaves
// out object's own formula fields, which go with it.
func ReferencingFields(snap *metadata.Snapshot, object, field string) []string {
	matches := func(owner, name string) bool {
		return strings.EqualFold(owner, object) && (field == "" || strings.EqualFold(name, field))
	}
	var out []string
	for _, o := range snap.Objects {
		if field == "" && strings.EqualFold(o.Name, object) {
			continue
		}
		for _, f := range o.Fields {
			if f.Formula == nil || (strings.EqualFold(o.Name, object) && strings.EqualFold(f.Name, field)) {
				continue
			}
			checked, problems := Compile(snap, o.Name, f.Formula.Source, FieldOptions(f))
			if len(problems) > 0 {
				continue
			}
			if readsField(checked, o.Name, matches) {
				out = append(out, o.Name+"."+f.Name)
			}
		}
	}
	return out
}

func readsField(c *Checked, root string, matches func(owner, name string) bool) bool {
	for _, read := range c.Reads {
		owner := root
		for _, hop := range read.Path {
			if matches(owner, hop.Name) {
				return true
			}
			owner = hop.ReferenceTo[0] // Compile binds single-target relationships only
		}
		if matches(owner, read.Field.Name) {
			return true
		}
	}
	return false
}

// BrokenDependents lists the live formula fields that read object's field
// d.Name and would stop being calculated if the field became d: a new
// return type they can't use, or a formula the engine doesn't accept.
func BrokenDependents(snap *metadata.Snapshot, object string, d FieldDefinition) []string {
	dependents := ReferencingFields(snap, object, d.Name)
	if len(dependents) == 0 {
		return nil
	}
	trial := snap
	if f, ok := d.Field(); ok && len(CheckField(snap, object, d)) == 0 {
		trial = withField(snap, object, f)
	} else {
		// Not calculated any more: readers see a stored definition.
		trial = withoutField(snap, object, d.Name)
	}
	var broken []string
	for _, full := range dependents {
		owner, name, _ := strings.Cut(full, ".")
		f, err := trial.Field(owner, name)
		if err != nil || f.Formula == nil {
			continue
		}
		if _, problems := Compile(trial, owner, f.Formula.Source, FieldOptions(f)); len(problems) > 0 {
			broken = append(broken, full)
		}
	}
	return broken
}
