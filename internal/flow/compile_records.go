package flow

import (
	"strings"

	"salescompel/internal/flow/value"
)

type RecordOp struct {
	Op, Object        string
	Filters           []Filter
	FilterLogic       string
	Sort              *Sort
	First             bool
	Fields            []string
	Input             string
	Assignments       []FieldAssign
	Output            string
	OutputAuto        bool
	OutputAssignments []FieldAssign
	NullIfNone        bool
	IDTo              string
}
type Filter struct {
	Field, Operator string
	Value           Operand
}
type Sort struct{ Field, Order string }

// Input assignments carry a value; output assignments carry a writable target.
type FieldAssign struct {
	Field  string
	Value  Operand
	Target string
}

const recordPlacement = placement + "connector faultConnector object "
const recordFilters = "filters filterLogic "
const filterOperators = "EqualTo NotEqualTo GreaterThan LessThan GreaterThanOrEqualTo LessThanOrEqualTo StartsWith EndsWith Contains IsNull In NotIn"

var recordOps = map[string]string{"recordLookups": "lookup", "recordCreates": "create", "recordUpdates": "update", "recordDeletes": "delete"}

// Automatic Get output can be referenced before the Get element in XML order.
func (c *compiler) declareLookupOutputs(doc *xmlOption) {
	for _, e := range doc.Children {
		name := e.field("name")
		if e.XMLName.Local != "recordLookups" || c.g.Nodes[name] == nil || c.g.Resources[name] != nil || e.field("storeOutputAutomatically") != "true" {
			continue
		}
		c.g.Resources[name] = &Resource{Name: name, Kind: Variable, Type: value.Type{Kind: value.KRecord, Object: e.field("object"), Collection: e.field("getFirstRecordOnly") != "true"}}
	}
}

func (c *compiler) recordBool(e *xmlOption, key string) bool {
	if ch := e.child(key); ch != nil {
		switch strings.TrimSpace(ch.Text) {
		case "true":
			return true
		case "false":
			return false
		default:
			c.unsupported(ch, key)
		}
	}
	return false
}

func (c *compiler) recordField(at *xmlOption, object, name string) (string, *value.Type) {
	if name == "" {
		c.invalid(at, object+".")
		return name, nil
	}
	if c.snap == nil {
		return name, nil
	}
	f, err := c.snap.Field(object, name)
	if err != nil {
		c.invalid(at, object+"."+name)
		return name, nil
	}
	c.use(object, f.Name)
	typ := value.FieldType(f)
	return f.Name, &typ
}

func (c *compiler) record(e *xmlOption) *RecordOp {
	allowed := schemas[e.XMLName.Local]
	if c.g.ProcessType == "Flow" && e.XMLName.Local == "recordCreates" {
		allowed += " storeOutputAutomatically"
	}
	c.schema(e, allowed)
	r := &RecordOp{Op: recordOps[e.XMLName.Local], Object: e.field("object"), FilterLogic: e.field("filterLogic"), Input: e.field("inputReference"), Output: e.field("outputReference"), IDTo: e.field("assignRecordIdToReference")}
	r.First = c.recordBool(e, "getFirstRecordOnly")
	r.OutputAuto = c.recordBool(e, "storeOutputAutomatically")
	r.NullIfNone = c.recordBool(e, "assignNullValuesIfNoRecordsFound")
	c.recordSource(e, r)
	c.recordFields(e, r)
	if r.FilterLogic == "" {
		r.FilterLogic = "and"
	}
	if !validConditionLogic(r.FilterLogic, len(r.Filters)) {
		c.unsupported(e.at("filterLogic"), r.FilterLogic)
	}
	if r.Op == "lookup" {
		c.lookupOptions(e, r)
	}
	if ch := e.child("assignRecordIdToReference"); ch != nil {
		dst := c.reference(ch, r.IDTo, true)
		if dst != nil && (dst.Collection || dst.Kind != value.KString) {
			c.unsupported(ch, "assignRecordIdToReference type")
		}
	}
	if r.Op == "create" && r.OutputAuto {
		if r.IDTo != "" || r.Input != "" {
			c.unsupported(e, "multiple create output modes")
		}
		r.IDTo = e.field("name")
	}
	return r
}

func (c *compiler) recordSource(e *xmlOption, r *RecordOp) {
	if ch := e.child("inputReference"); ch != nil {
		if typ := c.reference(ch, r.Input, false); typ != nil {
			if typ.Kind != value.KRecord {
				c.unsupported(ch, "inputReference type")
			} else {
				r.Object = typ.Object
			}
		} else if c.g.Deferred[r.Input] {
			c.unsupported(ch, "inputReference type")
		}
		for _, key := range []string{"object", "inputAssignments", "filters", "filterLogic", "assignRecordIdToReference"} {
			if ch := e.child(key); ch != nil {
				c.unsupported(ch, key+" with inputReference")
			}
		}
	} else if r.Object == "" {
		c.invalid(e.at("object"), "object")
	}
	if c.snap != nil && r.Object != "" {
		obj, err := c.snap.Object(r.Object)
		if err != nil {
			c.invalid(e.at("object"), r.Object)
		} else {
			r.Object = obj.Name
			c.use(obj.Name)
		}
	}
}

func (c *compiler) recordFields(e *xmlOption, r *RecordOp) {
	for _, ch := range e.Children {
		switch ch.XMLName.Local {
		case "filters":
			field, left := c.recordField(ch.at("field"), r.Object, ch.field("field"))
			op := ch.field("operator")
			operand, right := c.requiredOperand(ch, "value")
			if !listed(filterOperators, op) || left != nil && right != nil && !left.CanCompare(op, *right) {
				c.unsupported(ch.at("operator"), op)
			}
			r.Filters = append(r.Filters, Filter{field, op, operand})
		case "inputAssignments":
			field, dst := c.recordField(ch.at("field"), r.Object, ch.field("field"))
			v, src := c.processOperand(ch, "value", dst, r.Op == "create" || r.Op == "update")
			if dst != nil && src != nil && !dst.CanAssign("Assign", *src) {
				c.unsupported(ch, "inputAssignments type")
			}
			r.Assignments = append(r.Assignments, FieldAssign{Field: field, Value: v})
		case "outputAssignments":
			field, src := c.recordField(ch.at("field"), r.Object, ch.field("field"))
			ref := ch.field("assignToReference")
			dst := c.reference(ch.at("assignToReference"), ref, true)
			if dst != nil && src != nil && !dst.CanAssign("Assign", *src) {
				c.unsupported(ch, "outputAssignments type")
			}
			r.OutputAssignments = append(r.OutputAssignments, FieldAssign{Field: field, Target: ref})
		case "queriedFields":
			field, _ := c.recordField(ch, r.Object, strings.TrimSpace(ch.Text))
			r.Fields = append(r.Fields, field)
		}
	}
}

func (c *compiler) lookupOptions(e *xmlOption, r *RecordOp) {
	if ch := e.child("sortField"); ch != nil {
		field, _ := c.recordField(ch, r.Object, e.field("sortField"))
		order := e.field("sortOrder")
		if order == "" {
			order = "Asc"
		} else if !listed("Asc Desc", order) {
			c.unsupported(e.at("sortOrder"), order)
		}
		r.Sort = &Sort{field, order}
	} else if ch := e.child("sortOrder"); ch != nil {
		c.unsupported(ch, "sortOrder without sortField")
	}
	if ch := e.child("outputReference"); ch != nil {
		dst := c.reference(ch, r.Output, true)
		if dst != nil && (dst.Kind != value.KRecord || !strings.EqualFold(dst.Object, r.Object) || dst.Collection == r.First) {
			c.unsupported(ch, "outputReference type")
		}
	}
	if !r.OutputAuto && r.Output == "" && len(r.OutputAssignments) == 0 {
		c.unsupported(e, "lookup without an output mode")
	}
	if r.OutputAuto && (r.Output != "" || len(r.OutputAssignments) > 0) || r.Output != "" && len(r.OutputAssignments) > 0 {
		c.unsupported(e, "multiple lookup output modes")
	}
}
