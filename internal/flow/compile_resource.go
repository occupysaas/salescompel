package flow

import (
	"salescompel/internal/fieldtype"
	"salescompel/internal/flow/value"
	"salescompel/internal/metadata"
	"strconv"
	"strings"
)

var dataTypes = map[string]value.Kind{"String": value.KString, "Number": value.KNumber, "Currency": value.KCurrency, "Boolean": value.KBoolean, "Date": value.KDate, "DateTime": value.KDateTime, "Picklist": value.KPicklist, "Multipicklist": value.KMultipicklist, "SObject": value.KRecord}
var globals = map[string]value.Kind{"CurrentDate": value.KDate, "CurrentDateTime": value.KDateTime, "InterviewStartTime": value.KDateTime, "InterviewGuid": value.KString, "FaultMessage": value.KString}

func (c *compiler) resource(e *xmlOption, r *Resource) {
	if r.Kind != TextTemplate && !c.apexResource(e, r) {
		if _, ok := dataTypes[e.field("dataType")]; !ok {
			c.unsupported(e.at("dataType"), e.field("dataType"))
		}
	}
	for _, ch := range e.Children {
		k := ch.XMLName.Local
		s := strings.TrimSpace(ch.Text)
		switch k {
		case "objectType":
			if r.Type.Kind != value.KRecord {
				c.unsupported(ch, k)
			} else if c.snap != nil {
				if _, err := c.snap.Object(s); err != nil {
					c.invalid(ch, s)
				}
				c.use(s)
			}
		case "scale":
			if n, err := strconv.Atoi(s); err != nil || n < 0 || n > 18 {
				c.unsupported(ch, s)
			}
		case "isCollection", "isInput", "isOutput", "isViewedAsPlainText":
			if s != "true" && s != "false" {
				c.unsupported(ch, s)
			}
		case "text":
			r.Template = c.parts(ch)
		case "expression":
			r.Formula = c.compileFormula(ch, r.Type)
		case "value":
			operand, t := c.operand(ch)
			r.Default = &operand
			if t != nil && !r.Type.CanAssign("Assign", *t) {
				c.unsupported(ch, "default value type")
			}
		}
	}
	if r.Type.Kind == value.KRecord && r.Type.Object == "" {
		c.invalid(e, "objectType")
	}
	if r.Kind == Formula && r.Formula == nil {
		c.unsupported(e, "missing expression")
	}
}
func (e *xmlOption) at(k string) *xmlOption {
	if ch := e.child(k); ch != nil {
		return ch
	}
	return e
}
func (c *compiler) parts(e *xmlOption) []Part {
	var parts []Part
	s := e.Text
	for len(s) > 0 {
		before, tail, found := strings.Cut(s, "{!")
		if before != "" {
			parts = append(parts, Part{Text: before})
		}
		if !found {
			break
		}
		ref, after, closed := strings.Cut(tail, "}")
		if !closed {
			c.invalid(e, "{!"+tail)
			break
		}
		ref = strings.TrimSpace(ref)
		c.reference(e, ref, false)
		parts = append(parts, Part{Ref: ref})
		s = after
	}
	return parts
}
func (c *compiler) reference(at *xmlOption, ref string, write bool) *value.Type {
	base, field, qualified := strings.Cut(ref, ".")
	if c.autoSubflows[base] && qualified && field != "" && !strings.Contains(field, ".") {
		if op, ok := c.services[base]; ok {
			return c.serviceOutputRef(at, ref, op, write)
		}
		if write || listed("variables constants formulas", c.element.XMLName.Local) {
			c.unsupported(at, ref)
		} else {
			c.g.Deferred[ref] = true
			if c.g.IsProcess() {
				owner := c.element.field("name")
				c.resourceRefs[owner] = append(c.resourceRefs[owner], base)
			}
		}
		return nil
	}
	if base == "$Flow" {
		if c.g.IsProcess() {
			owner := c.element.field("name")
			c.resourceRefs[owner] = append(c.resourceRefs[owner], ref)
		}
		kind, ok := globals[field]
		if !ok || write {
			c.unsupported(at, ref)
			return nil
		}
		return &value.Type{Kind: kind}
	}
	if c.g.Schedule != nil && base == "$Record" && c.g.Schedule.Object == "" {
		c.invalid(at, ref)
		return nil
	}
	if (c.g.Schedule != nil && base == "$Record") || c.g.Trigger != nil && (base == "$Record" || base == "$Record__Prior") {
		if write && base == "$Record__Prior" {
			c.invalid(at, ref)
			return nil
		}
		if write && !qualified {
			c.unsupported(at, ref)
			return nil
		}
	} else if strings.HasPrefix(base, "$") {
		c.unsupported(at, ref)
		return nil
	}
	if c.unregistered(base) || c.refusedFields[base] {
		return nil
	}
	r := c.g.Resources[base]
	if r == nil {
		c.invalid(at, ref)
		return nil
	}
	if write && r.Kind != Variable {
		c.unsupported(at, ref)
		return nil
	}
	// A choice label can display the choice without its value depending on itself.
	if at.XMLName.Local != "choiceText" && (resourceKind(c.element.XMLName.Local) || c.g.Nodes[c.element.field("name")] != nil) {
		owner := c.element.field("name")
		if c.g.IsProcess() && write {
			if c.processWriters == nil {
				c.processWriters = make(map[string][]string)
			}
			c.processWriters[base] = append(c.processWriters[base], owner)
		} else {
			c.resourceRefs[owner] = append(c.resourceRefs[owner], base)
		}
	}
	if !qualified || r.Kind == ScreenInput && c.g.Resources[ref] == r {
		return &r.Type
	}
	if r.Type.Kind == value.KApex {
		return c.apexReference(at, ref, r)
	}
	if strings.Contains(field, ".") {
		if write || !c.g.IsProcess() {
			c.unsupported(at, ref)
			return nil
		}
		return c.relatedReference(at, ref, r.Type)
	}
	if field == "" || r.Type.Kind != value.KRecord || r.Type.Collection {
		c.invalid(at, ref)
		return nil
	}
	if c.snap == nil {
		return nil
	}
	f, err := c.snap.Field(r.Type.Object, field)
	if err != nil {
		c.invalid(at, ref)
		return nil
	}
	c.use(r.Type.Object, f.Name)
	if write && base == "$Record" && (strings.EqualFold(f.Name, "Id") || !f.Updateable || f.Calculated || f.AutoNumber || f.Formula != nil || f.CalculatedFormula != nil) {
		c.invalid(at, ref)
		return nil
	}
	if c.g.Fields == nil {
		c.g.Fields = map[string]metadata.Field{}
	}
	c.g.Fields[ref] = f
	typ := value.FieldType(f)
	return &typ
}
func (c *compiler) operand(e *xmlOption) (Operand, *value.Type) {
	if len(e.Children) != 1 {
		c.unsupported(e, "value must contain one operand")
		return Operand{}, nil
	}
	ch := e.Children[0]
	s := strings.TrimSpace(ch.Text)
	var v value.Value
	var kind value.Kind
	switch ch.XMLName.Local {
	case "elementReference":
		return Operand{Ref: s}, c.reference(ch, s, false)
	case "stringValue":
		v = value.Text(ch.Text)
		c.parts(ch)
	case "numberValue":
		var ok bool
		v, ok = value.ParseNumber(s)
		if !ok {
			c.unsupported(ch, s)
			return Operand{}, nil
		}
		kind = value.KNumber
	case "booleanValue":
		if s != "true" && s != "false" {
			c.unsupported(ch, s)
			return Operand{}, nil
		}
		v = value.Bool(s == "true")
		kind = value.KBoolean
	case "dateValue":
		d, err := fieldtype.ParseDate(s)
		if err != nil {
			c.unsupported(ch, s)
			return Operand{}, nil
		}
		v = value.Date(d)
		kind = value.KDate
	case "dateTimeValue":
		d, err := fieldtype.ParseDateTime(s)
		if err != nil {
			c.unsupported(ch, s)
			return Operand{}, nil
		}
		v = value.DateTime(d)
		kind = value.KDateTime
	default:
		return Operand{}, nil // schema reports the unknown child
	}
	return Operand{Literal: &v}, &value.Type{Kind: kind}
}

func (c *compiler) compileFormula(ch *xmlOption, typ value.Type) *FormulaRef {
	f := &FormulaRef{Source: ch.Text, Type: typ}

	if c.g.IsProcess() && !c.processFormula(ch, f) {
		return f
	}
	if c.snap != nil {
		c.declareFormulaCallRefs(f.Source)
		c.checkFormula(ch, f)
		return f
	}
	for _, p := range c.parts(ch) {
		if p.Ref != "" {
			f.Refs = append(f.Refs, p.Ref)
		}
	}
	return f
}
