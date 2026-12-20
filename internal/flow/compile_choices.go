package flow

import (
	"strconv"

	"salescompel/internal/flow/value"
)

func (c *compiler) declareChoice(e *xmlOption) {
	name := e.field("name")
	typ := value.Type{Kind: dataTypes[e.field("dataType")]}
	if e.XMLName.Local == "choices" {
		if c.g.Choices == nil {
			c.g.Choices = map[string]*Choice{}
		}
		c.g.Resources[name] = &Resource{Name: name, Type: typ, Kind: ChoiceResource}
		c.g.Choices[name] = &Choice{Name: name, Type: typ}
	} else {
		if c.g.ChoiceSets == nil {
			c.g.ChoiceSets = map[string]*ChoiceSet{}
		}
		c.g.ChoiceSets[name] = &ChoiceSet{Name: name, Type: typ, Limit: 200}
	}
}
func (c *compiler) typedOperand(e *xmlOption, want value.Type) *Operand {
	op, typ := c.operand(e)
	if typ != nil && !want.Accepts(*typ) {
		c.unsupported(e, "value type")
	}
	return &op
}
func (c *compiler) choiceReference(at *xmlOption, name string, want value.Type) {
	var typ value.Type
	if ch := c.g.Choices[name]; ch != nil {
		typ = ch.Type
	} else if set := c.g.ChoiceSets[name]; set != nil {
		typ = set.Type
	} else {
		if !c.unregistered(name) {
			c.invalid(at, name)
		}
		return
	}
	if !want.Accepts(typ) {
		c.unsupported(at, name+" choice type")
	}
}
func (c *compiler) checkChoice(e *xmlOption) {
	dt := e.field("dataType")
	if kind, ok := dataTypes[dt]; !ok || kind == value.KRecord {
		c.unsupported(e.at("dataType"), dt)
	}
	name := e.field("name")
	if e.XMLName.Local == "choices" {
		ch := c.g.Choices[name]
		if ch == nil {
			return
		}
		if label := e.child("choiceText"); label != nil {
			ch.Label = c.parts(label)
		}
		if v := e.child("value"); v != nil {
			ch.Value = c.typedOperand(v, ch.Type)
			c.g.Resources[name].Default = ch.Value
		} else {
			c.unsupported(e, "missing value")
		}
		return
	}
	s := c.g.ChoiceSets[name]
	if s == nil {
		return
	}
	s.PicklistObject = e.field("picklistObject")
	s.PicklistField = e.field("picklistField")
	if e.child("picklistObject") != nil || e.child("picklistField") != nil {
		for _, key := range []string{"object", "displayField", "valueField", "sortField", "sortOrder", "filters", "filterLogic", "limit"} {
			if ch := e.child(key); ch != nil && !(listed("object displayField", key) && e.field(key) == "") {
				c.unsupported(ch, key)
			}
		}
		if s.PicklistObject == "" || s.PicklistField == "" {
			c.invalid(e, "picklistObject/picklistField")
			return
		}
		field, typ := c.recordField(e.at("picklistField"), s.PicklistObject, s.PicklistField)
		s.PicklistField = field
		if typ != nil && typ.Kind != value.KPicklist && typ.Kind != value.KMultipicklist {
			c.unsupported(e.at("picklistField"), s.PicklistObject+"."+field)
		}
		return
	}
	r := RecordOp{Object: e.field("object")}
	c.recordSource(e, &r)
	c.recordFields(e, &r)
	s.Object = r.Object
	s.Filters = r.Filters
	s.FilterLogic = e.field("filterLogic")
	if s.FilterLogic == "" {
		s.FilterLogic = "and"
	}
	if !validConditionLogic(s.FilterLogic, len(s.Filters)) {
		c.unsupported(e.at("filterLogic"), s.FilterLogic)
	}
	s.DisplayField, _ = c.recordField(e.at("displayField"), s.Object, e.field("displayField"))
	field, typ := c.recordField(e.at("valueField"), s.Object, e.field("valueField"))
	s.ValueField = field
	if typ != nil && !s.Type.Accepts(*typ) {
		c.unsupported(e.at("valueField"), "valueField type")
	}
	if e.child("sortField") != nil {
		s.SortField, _ = c.recordField(e.at("sortField"), s.Object, e.field("sortField"))
		s.SortOrder = e.field("sortOrder")
		if s.SortOrder == "" {
			s.SortOrder = "Asc"
		} else if !listed("Asc Desc", s.SortOrder) {
			c.unsupported(e.at("sortOrder"), s.SortOrder)
		}
	} else if e.child("sortOrder") != nil {
		c.unsupported(e.at("sortOrder"), "sortOrder without sortField")
	}
	if ch := e.child("limit"); ch != nil {
		n, err := strconv.Atoi(e.field("limit"))
		if err != nil || n < 1 {
			c.unsupported(ch, "limit")
		} else {
			s.Limit = min(n, 200)
		}
	}
}
