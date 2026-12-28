package flow

import (
	"maps"
	"regexp"
	"slices"
	"strings"

	"salescompel/internal/extsvc"
	"salescompel/internal/flow/value"
	"salescompel/internal/formula"
)

// apexIndex holds the Apex-defined types of the snapshot's External Service
// registrations for one compile, by lower-case class name.
type apexIndex struct {
	types   map[string]*extsvc.Type
	names   map[string]string // the class name as the model spells it
	classes map[string]*value.ApexClass
	// nested names, per class, the fields left out of the class because
	// their type is a nested anonymous array (S5), by lower-case flow name.
	nested map[string]map[string]bool
}

// apexTypes indexes the Apex-defined types once per compile. Class names are
// unique ignoring case; should two registrations still spell one alike, the
// first by registration name wins.
func (c *compiler) apexTypes() *apexIndex {
	if c.apex != nil {
		return c.apex
	}
	ix := &apexIndex{types: map[string]*extsvc.Type{}, names: map[string]string{}, classes: map[string]*value.ApexClass{}, nested: map[string]map[string]bool{}}
	if c.snap != nil {
		for _, key := range slices.Sorted(maps.Keys(c.snap.ExternalServices)) {
			m := c.snap.ExternalServices[key].Model
			if m == nil {
				continue
			}
			for _, name := range slices.Sorted(maps.Keys(m.Types)) {
				lower := strings.ToLower(name)
				if _, dup := ix.types[lower]; dup || m.Types[name] == nil {
					continue
				}
				ix.types[lower], ix.names[lower] = m.Types[name], name
			}
		}
	}
	c.apex = ix
	return ix
}

// apexClass returns the class named name, ignoring case, converted from the
// model once per compile and recorded in the graph for the run.
func (c *compiler) apexClass(name string) (*value.ApexClass, bool) {
	ix := c.apexTypes()
	lower := strings.ToLower(name)
	if cl, ok := ix.classes[lower]; ok {
		return cl, true
	}
	t, ok := ix.types[lower]
	if !ok {
		return nil, false
	}
	cl := &value.ApexClass{Name: ix.names[lower]}
	nested := map[string]bool{}
	for _, f := range t.Fields {
		if apexNested(f.Type) {
			nested[strings.ToLower(f.FlowName)] = true
			continue
		}
		if typ, ok := apexFieldType(f.Type); ok {
			cl.Fields = append(cl.Fields, value.ApexField{Name: f.FlowName, Wire: f.Name, Type: typ})
		}
	}
	if t.Map != nil {
		cl.Fields = append(cl.Fields, value.ApexField{Name: "properties", Map: true})
	}
	ix.classes[lower], ix.nested[lower] = cl, nested
	if c.g.Apex == nil {
		c.g.Apex = map[string]*value.ApexClass{}
	}
	c.g.Apex[lower] = cl
	return cl, true
}

// apexNested reports a list whose element is a list (S5).
func apexNested(d extsvc.DataType) bool {
	return d.NestedArray || d.List && (d.Elem == nil || d.Elem.List)
}

// apexFieldType returns the flow type of a model field; false for a type
// the flow can't hold.
func apexFieldType(d extsvc.DataType) (value.Type, bool) {
	if d.List {
		if d.Elem == nil {
			return value.Type{}, false
		}
		t, ok := apexFieldType(*d.Elem)
		t.Collection = true
		return t, ok
	}
	switch d.Kind {
	case extsvc.KindString:
		return value.Type{Kind: value.KString}, true
	case extsvc.KindDate:
		return value.Type{Kind: value.KDate}, true
	case extsvc.KindDateTime:
		return value.Type{Kind: value.KDateTime}, true
	case extsvc.KindBoolean:
		return value.Type{Kind: value.KBoolean}, true
	case extsvc.KindNumber:
		// An OpenAPI number has no scale of its own: it takes the largest
		// scale a flow number has, 18, so no digit is rounded away (a
		// decision of Plan 105, Task 17).
		scale := d.Scale
		if scale == extsvc.ScaleAny {
			scale = 18
		}
		return value.Type{Kind: value.KNumber, Scale: scale}, true
	case extsvc.KindObject:
		return value.Type{Kind: value.KApex, Object: d.Object}, d.Object != ""
	}
	return value.Type{}, false
}

// declareApex types an Apex-defined variable by its class, spelled as the
// model spells it. apexResource reports what is wrong with it.
func (c *compiler) declareApex(e *xmlOption, r *Resource) {
	if r.Kind != Variable || e.field("dataType") != "Apex" {
		return
	}
	r.Type.Kind, r.Type.Object = value.KApex, e.field("apexClass")
	if cl, ok := c.apexClass(r.Type.Object); ok {
		r.Type.Object = cl.Name
	}
}

// apexResource reports whether r is an Apex-defined variable, after refusing
// what such a variable can't be. Only variables take an apexClass. A compile
// without a catalog can't know the class and keeps its name: Activate refuses
// what such a compile refuses before it loads the catalog.
func (c *compiler) apexResource(e *xmlOption, r *Resource) bool {
	if r.Type.Kind != value.KApex {
		if ch := e.child("apexClass"); ch != nil && r.Kind == Variable {
			c.unsupported(ch, "apexClass")
		}
		return false
	}
	if name := e.field("apexClass"); name == "" {
		c.unsupported(e, "missing apexClass")
	} else if _, ok := c.apexClass(name); !ok && c.snap != nil {
		c.unsupported(e.at("apexClass"), "Apex class "+name)
	}
	// REST describe and invoke have no shape for such a value (a gap).
	for _, k := range []string{"isInput", "isOutput"} {
		if e.field(k) == "true" {
			c.unsupported(e.at(k), k+" on an Apex-defined variable")
		}
	}
	return true
}

// apexReference types ref, a path from the Apex-defined resource r, and
// records it for the run.
func (c *compiler) apexReference(at *xmlOption, ref string, r *Resource) *value.Type {
	_, path, _ := strings.Cut(ref, ".")
	typ, _, problem, ok := c.apexPath(r, strings.Split(path, "."))
	if !ok {
		if problem != "" {
			c.unsupported(at, problem)
		}
		return nil
	}
	if c.g.ApexRefs == nil {
		c.g.ApexRefs = map[string]value.Type{}
	}
	c.g.ApexRefs[ref] = typ
	return &typ
}

// apexPath resolves the fields of steps from r, exact names first, else
// ignoring case. It returns the last field's type and the fields' names as
// the classes spell them. A refused path returns what to report, or "" when
// r's own class is unknown, which its declaration reports.
func (c *compiler) apexPath(r *Resource, steps []string) (value.Type, []string, string, bool) {
	typ := r.Type
	names := make([]string, len(steps))
	for k, step := range steps {
		ref := r.Name + "." + strings.Join(steps[:k+1], ".")
		if typ.Kind != value.KApex || typ.Collection {
			return typ, nil, ref, false
		}
		cl, ok := c.apexClass(typ.Object)
		if !ok {
			if k == 0 {
				return typ, nil, "", false
			}
			return typ, nil, ref, false
		}
		f := apexField(cl, step)
		switch {
		case f == nil && c.apex.nested[strings.ToLower(cl.Name)][strings.ToLower(step)]:
			return typ, nil, "the nested array field " + ref, false
		case f == nil:
			return typ, nil, ref, false
		case f.Map:
			return typ, nil, "the map field " + ref, false
		}
		names[k] = f.Name
		typ = f.Type
	}
	return typ, names, "", true
}

// apexField finds a field as value.Value.Member does: exactly, else ignoring case.
func apexField(cl *value.ApexClass, name string) *value.ApexField {
	var fold *value.ApexField
	for i := range cl.Fields {
		f := &cl.Fields[i]
		if f.Name == name {
			return f
		}
		if fold == nil && strings.EqualFold(f.Name, name) {
			fold = f
		}
	}
	return fold
}

var formulaApexRef = regexp.MustCompile(`\{!\s*([A-Za-z_][A-Za-z_0-9]*)((?:\.[A-Za-z_][A-Za-z_0-9]*)+)\s*\}`)

// declareApexRefs offers the formula compiler the Apex-defined fields src
// may read, as declareRelatedRefs does for related fields: classes can be
// recursive, so the paths come from the source, not from the classes. A
// refused path goes into refused by the problems the formula compiler
// reports for an undeclared name, so it is reported as outside formulas.
func (c *compiler) declareApexRefs(src string, refused map[string]string) map[string]string {
	env := c.formulaResources()
	for _, m := range formulaApexRef.FindAllStringSubmatch(src, -1) {
		var r *Resource
		matches := 0
		for name, res := range c.g.Resources {
			if strings.EqualFold(name, m[1]) {
				r = res
				matches++
			}
		}
		if matches != 1 || r.Type.Kind != value.KApex {
			continue
		}
		typ, names, _, ok := c.apexPath(r, strings.Split(m[2][1:], "."))
		if !ok {
			if refused == nil {
				refused = map[string]string{}
			}
			written := c.sourceRef(m[1] + m[2])
			refused[formula.UnsupportedPath(written)] = r.Name + m[2]
			refused["Unknown flow reference "+written] = r.Name + m[2]
			continue
		}
		ref := r.Name + "." + strings.Join(names, ".")
		key := strings.ToLower(ref)
		if _, seen := env.types[key]; !seen {
			env.types[key], env.names[key] = scalarFormulaType(typ), ref
		}
	}
	return refused
}

// ApexClasses looks up the Apex-defined classes the compiler resolved.
func (g *Graph) ApexClasses() value.Classes {
	return func(name string) (*value.ApexClass, bool) {
		cl, ok := g.Apex[strings.ToLower(name)]
		return cl, ok
	}
}
