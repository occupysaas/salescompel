package formula

import (
	"errors"
	"slices"

	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

// Default-value formulas (Plan 64). The catalog keeps only a default's
// source; it is compiled where it is used. Live records, on each field that
// has one, why it is stored and not applied (DefaultReason).

func init() { metadata.CheckDefaultFormula = checkDefaultFormula }

// CompileDefault compiles f's default-value formula on object, in the
// default-value context with the field's type. A picklist's default is the
// text of a value.
func CompileDefault(snap *metadata.Snapshot, object string, f metadata.Field) (*Checked, []Problem) {
	if f.DefaultValueFormula == nil {
		return nil, []Problem{{Code: CodeSyntax, Message: "The field has no default value formula.", Pos: Pos{1, 1}}}
	}
	t, ok := fieldTypes[f.Kind()]
	if f.Kind() == fieldtype.Picklist {
		t = TText
	}
	if !ok || !metadata.DefaultFormulaKind(f.Kind()) {
		return nil, []Problem{{Code: CodeReturnType, Message: "A default value formula does not apply to a " + string(f.Kind()) + " field.", Pos: Pos{1, 1}}}
	}
	return Compile(snap, object, *f.DefaultValueFormula, Options{Context: ContextDefault, Type: t, Scale: f.Scale, Blanks: BlankAsBlank})
}

// checkDefaultFormula is metadata.CheckDefaultFormula: only a problem that
// no later plan solves refuses the default.
func checkDefaultFormula(snap metadata.Snapshot, object string, f metadata.Field) error {
	_, problems := CompileDefault(&snap, object, f)
	for _, p := range problems {
		if !DeferredField(p.Code) {
			return errors.New("invalid field: default value formula: " + p.Message)
		}
	}
	return nil
}

// defaultResult is the outcome of one field's default formula, kept in the
// Live cache so a hit gives the same DefaultReason as a miss.
type defaultResult struct {
	object int
	name   string
	reason string
}

// hasDefaults reports a catalog with a default-value formula on any field.
func hasDefaults(snap *metadata.Snapshot) bool {
	return slices.ContainsFunc(snap.Objects, func(o metadata.Object) bool {
		return slices.ContainsFunc(o.Fields, func(f metadata.Field) bool { return f.DefaultValueFormula != nil })
	})
}

// compileDefaults gives every field with a default-value formula the reason
// it is not applied, or "" when the engine accepts it, and returns the
// outcomes.
func compileDefaults(snap *metadata.Snapshot) []defaultResult {
	var out []defaultResult
	for i := range snap.Objects {
		cloned := false
		for j := range snap.Objects[i].Fields {
			f := snap.Objects[i].Fields[j]
			if f.DefaultValueFormula == nil {
				continue
			}
			reason := ""
			if _, problems := CompileDefault(snap, snap.Objects[i].Name, f); len(problems) > 0 {
				reason = problems[0].Message
			}
			// The field slice may be shared with a snapshot a caller kept.
			if !cloned {
				cloned = true
				snap.Objects[i].Fields = slices.Clone(snap.Objects[i].Fields)
			}
			snap.Objects[i].Fields[j].DefaultReason = reason
			out = append(out, defaultResult{i, f.Name, reason})
		}
	}
	return out
}

// restoreDefaults sets the cached outcomes on snap's fields, cloning an
// object's field slice once (cloned is shared with Live's own clones).
func restoreDefaults(snap *metadata.Snapshot, cached []defaultResult, cloned map[int]bool) {
	for _, d := range cached {
		fields := snap.Objects[d.object].Fields
		j := slices.IndexFunc(fields, func(f metadata.Field) bool { return f.Name == d.name && f.DefaultValueFormula != nil })
		if j < 0 {
			continue
		}
		if !cloned[d.object] {
			cloned[d.object] = true
			snap.Objects[d.object].Fields = slices.Clone(fields)
		}
		snap.Objects[d.object].Fields[j].DefaultReason = d.reason
	}
}
