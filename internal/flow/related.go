package flow

import (
	"regexp"
	"strings"

	"salescompel/internal/flow/value"
	"salescompel/internal/formula"
	"salescompel/internal/metadata"
)

// maxRelatedHops is how many lookups one reference may follow, as in SOQL.
const maxRelatedHops = 5

// RelatedField is a field of another record, reached through the lookups Hops
// from the record resource Base. Each lookup has one target object.
type RelatedField struct {
	Base  string
	Hops  []metadata.Field
	Field metadata.Field
}

// relatedPath resolves a path such as Account.Owner.Name from object. The code
// is empty when a process can read the path. Without a catalog it checks only
// the path's shape.
func (c *compiler) relatedPath(object, path string) (RelatedField, string) {
	var rel RelatedField
	steps := strings.Split(path, ".")
	for _, step := range steps {
		if step == "" {
			return rel, CodeInvalidReference
		}
	}
	last := len(steps) - 1
	if last > maxRelatedHops {
		return rel, CodeUnsupportedOption
	}
	if c.snap == nil {
		return rel, ""
	}
	for _, step := range steps[:last] {
		hop, ok := c.lookupNamed(object, step)
		if !ok {
			return rel, CodeInvalidReference
		}
		if len(hop.ReferenceTo) != 1 {
			return rel, CodeUnsupportedOption
		}
		rel.Hops = append(rel.Hops, hop)
		c.use(object, hop.Name)
		object = hop.ReferenceTo[0]
	}
	f, err := c.snap.Field(object, steps[last])
	if err != nil {
		return rel, CodeInvalidReference
	}
	if f.Compound() {
		return rel, CodeUnsupportedOption
	}
	c.use(object, f.Name)
	rel.Field = f
	return rel, ""
}

func (c *compiler) lookupNamed(object, relationship string) (metadata.Field, bool) {
	o, err := c.snap.Object(object)
	if err != nil {
		return metadata.Field{}, false
	}
	for _, f := range o.Fields {
		if f.RelationshipName != nil && strings.EqualFold(*f.RelationshipName, relationship) {
			return f, true
		}
	}
	return metadata.Field{}, false
}

// relatedReference checks a read through one or more lookups of the record base.
func (c *compiler) relatedReference(at *xmlOption, ref string, base value.Type) *value.Type {
	name, path, _ := strings.Cut(ref, ".")
	if base.Kind != value.KRecord || base.Collection {
		c.invalid(at, ref)
		return nil
	}
	rel, code := c.relatedPath(base.Object, path)
	switch {
	case code == CodeInvalidReference:
		c.invalid(at, ref)
		return nil
	case code != "":
		c.unsupported(at, ref)
		return nil
	case c.snap == nil:
		return nil
	}
	rel.Base = name
	if c.g.Related == nil {
		c.g.Related = map[string]RelatedField{}
	}
	c.g.Related[ref] = rel
	// The run starts from the lookup on the base record, so a Get Records
	// element that fills that record has to read it.
	if c.g.Fields == nil {
		c.g.Fields = map[string]metadata.Field{}
	}
	c.g.Fields[name+"."+rel.Hops[0].Name] = rel.Hops[0]
	typ := value.FieldType(rel.Field)
	return &typ
}

var formulaRelatedRef = regexp.MustCompile(`\{!\s*(\$?[A-Za-z_][A-Za-z_0-9]*)((?:\.[A-Za-z_][A-Za-z_0-9]*){2,})\s*\}`)

// declareRelatedRefs offers the formula compiler the related fields that src
// may read, as declareFormulaCallRefs does for subflow outputs. It returns the
// refused references by the problem the formula compiler reports for each.
func (c *compiler) declareRelatedRefs(src string) map[string]string {
	if !c.g.IsProcess() {
		return nil
	}
	refused := map[string]string{}
	env := c.formulaResources()
	for _, m := range formulaRelatedRef.FindAllStringSubmatch(src, -1) {
		// Formulas name resources without case. Names that differ only in case
		// stay ambiguous, as they are for a direct field.
		var r *Resource
		matches := 0
		for name, res := range c.g.Resources {
			if strings.EqualFold(name, m[1]) {
				r = res
				matches++
			}
		}
		if matches != 1 {
			continue
		}
		ref := r.Name + m[2]
		var rel RelatedField
		code := CodeInvalidReference
		if r.Type.Kind == value.KRecord && !r.Type.Collection {
			rel, code = c.relatedPath(r.Type.Object, m[2][1:])
		}
		if code != "" {
			refused[formula.UnsupportedPath(c.sourceRef(m[1]+m[2]))] = ref
			continue
		}
		key := strings.ToLower(ref)
		env.types[key], env.names[key] = scalarFormulaType(value.FieldType(rel.Field)), ref
	}
	return refused
}
