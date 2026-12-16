package formula

import (
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
	"slices"
	"strings"
)

func (f *frame) bind(x *Ref, t *typedNode, depth int, pick bool) {
	if f.opts.Context == ContextDefault {
		// The record does not exist yet when its defaults are computed.
		f.fail(x.Pos(), CodeFieldInDefault, "Default values can't reference fields of the record")
		return
	}
	object := f.object
	path := append([]metadata.Field(nil), f.path...)
	start := f.index[x.Pos()]
	last := len(x.Parts) - 1
	for i, part := range x.Parts[:last] {
		pos := f.tokens[start+2*i].pos
		rel := f.relationship(object, part)
		if rel == nil {
			f.missing(pos, part)
			return
		}
		path = append(path, *rel)
		object = rel.ReferenceTo[0]
		if !f.span(path, pos) {
			return
		}
	}
	idx := start + 2*last
	pos := f.tokens[idx].pos
	part := x.Parts[last]
	field, err := f.snap.Field(object, part)
	if err != nil {
		field.Name = part
		for _, s := range f.snap.Stored {
			if strings.EqualFold(s.Object, object) && strings.EqualFold(s.Name, part) {
				field.Name = s.Name
				field.Options.Kind = fieldtype.Kind(s.Kind)
				break
			}
		}
	}
	ref := FieldRef{path, field}
	if f.opts.Formula != nil {
		if d, ok := f.opts.Formula(object, field.Name); ok {
			t.ref = &ref
			f.out.Reads = append(f.out.Reads, ref)
			width := f.ends[idx] - f.ends[start] + len(x.Parts[0])
			f.inline(object, pos, t, d, width, depth)
			return
		}
	}
	if field.Formula != nil {
		// A live formula field has no column: its formula is read in place.
		d := Definition{field.Formula.Source, fieldTypes[field.Kind()], field.Scale, blanksOf(field.Formula)}
		t.ref = &ref
		f.out.Reads = append(f.out.Reads, ref)
		width := f.ends[idx] - f.ends[start] + len(x.Parts[0])
		f.inline(object, pos, t, d, width, depth)
		return
	}
	if err != nil && field.Kind() == "" {
		f.missing(pos, part)
		return
	}
	typ, ok := fieldTypes[field.Kind()]
	if !ok && field.Kind() == fieldtype.MultiselectPicklist && f.multi == x {
		// A multi-select picklist is read only as INCLUDES's first argument,
		// directly or through PRIORVALUE; it is a picklist there.
		typ, ok = TPicklist, true
	}
	if !ok {
		f.fail(pos, CodeUnsupportedFieldType, "Field type %s is not supported yet", field.Kind())
		return
	}
	if typ == TPicklist && !pick {
		f.fail(pos, CodePicklistUsage, "Field %s is a picklist field. Picklist fields are only supported in certain functions.", field.Name)
		return
	}
	if f.snap.MultiCurrency && len(path) > 0 && field.Kind() == fieldtype.Currency {
		f.fail(pos, CodeCurrencyCrossObject, "Cross-object currency fields are not supported yet")
		return
	}
	t.ref = &ref
	t.typ = typ
	f.out.Reads = append(f.out.Reads, ref)
}

func (f *frame) inline(object string, pos Pos, t *typedNode, d Definition, width, depth int) {
	key := object + "." + t.ref.Field.Name
	for j, k := range f.stack {
		if strings.EqualFold(k, key) {
			chain := append(slices.Clone(f.stack[j:]), k)
			f.fail(pos, CodeCycle, "Formula cannot use another formula field that directly or indirectly refers to itself. %s", strings.Join(chain, " -> "))
			return
		}
	}
	f.stack = append(f.stack, key)
	child, size := f.source(object, t.ref.Path, d, depth+1)
	f.stack = f.stack[:len(f.stack)-1]
	if child == nil {
		if f.problem.Formula == "" {
			f.problem.Formula = key
		}
		return
	}

	f.size += size - width
	t.children = []*typedNode{child}
	t.typ = child.typ
	t.definition = &d
}

func (f *frame) relationship(object, part string) *metadata.Field {
	obj, _ := f.snap.Object(object)

	for j := range obj.Fields {
		candidate := &obj.Fields[j]
		if candidate.RelationshipName != nil && strings.EqualFold(*candidate.RelationshipName, part) && len(candidate.ReferenceTo) == 1 {
			return candidate
		}
	}
	return nil
}

func (f *frame) missing(pos Pos, name string) {
	f.fail(pos, CodeUnknownField, "Field %s does not exist. Check spelling.", name)
}
func (f *frame) span(path []metadata.Field, pos Pos) bool {
	names := make([]string, len(path))
	for i, field := range path {
		names[i] = *field.RelationshipName
	}
	span := strings.Join(names, ".")
	if f.spans[span] {
		return true
	}
	if len(f.spans) == 15 {
		f.fail(pos, CodeTooManyRelationships, "The formula references fields across 16 unique relationships while only 15 are allowed. Please contact support at salesforce.com for more assistance.")
		return false
	}
	f.spans[span] = true
	f.out.Spans = append(f.out.Spans, span)
	return true
}
