package flow

import (
	"strconv"

	"salescompel/internal/flow/value"
)

type Trigger struct {
	Object             string
	OnCreate, OnUpdate bool
	Filters            []Condition
	FilterLogic        string
	Formula            *FormulaRef
	RequireChange      bool
	Order              *int
}

func (c *compiler) declareTrigger(doc *xmlOption) {
	start := doc.child("start")
	if start == nil || start.field("triggerType") != "RecordBeforeSave" || c.g.ProcessType != "AutoLaunchedFlow" {
		return
	}
	c.element = start
	tr := &Trigger{Object: start.field("object")}
	c.g.Trigger = tr
	if tr.Object == "" {
		c.invalid(start.at("object"), "object")
	} else if c.snap != nil {
		obj, err := c.snap.Object(tr.Object)
		if err != nil {
			c.invalid(start.at("object"), tr.Object)
		} else {
			tr.Object = obj.Name
		}
	}
	for _, name := range []string{"$Record", "$Record__Prior"} {
		kind := Variable
		if name == "$Record__Prior" {
			kind = Constant
		}
		c.names[name] = string(kind)
		c.g.Resources[name] = &Resource{Name: name, Kind: kind, Type: value.Type{Kind: value.KRecord, Object: tr.Object}}
	}
	if ch := doc.child("triggerOrder"); ch != nil {
		n, err := strconv.Atoi(doc.field("triggerOrder"))
		if err != nil || n < 1 || n > 2000 {
			c.element = ch
			c.unsupported(ch, "triggerOrder")
		} else {
			tr.Order = &n
		}
	}
}

func (c *compiler) refuseBefore(e *xmlOption, code string) {
	c.element = e
	c.reason(e, code, e.XMLName.Local+" isn't supported in before-save flows")
}

// Return true when this element needs trigger-specific compilation.
func (c *compiler) beforeElement(e *xmlOption) bool {
	k := e.XMLName.Local
	switch k {
	case "start":
		c.triggerStart(e)
	case "recordUpdates":
		if e.field("inputReference") != "$Record" || e.child("inputAssignments") == nil || e.child("object") != nil || e.child("filters") != nil || e.child("filterLogic") != nil {
			c.refuseBefore(e, CodeUnsupportedOption)
			return true
		}
		c.schema(e, placement+"connector faultConnector inputReference inputAssignments")
		if n := c.g.Nodes[e.field("name")]; n != nil {
			n.Kind = "assignments"
			n.Next = c.connector(e, "connector")
			n.Fault = c.connector(e, "faultConnector")
			for _, ch := range e.Children {
				if ch.XMLName.Local != "inputAssignments" {
					continue
				}
				target := "$Record." + ch.field("field")
				n.Assign = append(n.Assign, c.assignment(ch, "field", target, "Assign"))
			}
		}
	case "customErrors":
		c.refuseBefore(e, CodeRuntimeMissing)
	case "variables", "constants", "formulas", "textTemplates", "assignments", "decisions", "loops", "recordLookups":
		return false
	default:
		c.refuseBefore(e, CodeUnsupportedOption)
	}
	return true
}

func (c *compiler) triggerStart(e *xmlOption) {
	tr := c.g.Trigger
	c.schema(e, placement+"connector triggerType recordTriggerType object filters filterFormula filterLogic doesRequireRecordChangedToMeetCriteria scheduledPaths")
	tr.FilterLogic = e.field("filterLogic")
	if tr.FilterLogic == "" {
		tr.FilterLogic = "and"
	}
	tr.RequireChange = c.recordBool(e, "doesRequireRecordChangedToMeetCriteria")
	switch e.field("recordTriggerType") {
	case "Create":
		tr.OnCreate = true
	case "Update":
		tr.OnUpdate = true
	case "CreateAndUpdate":
		tr.OnCreate, tr.OnUpdate = true, true
	default:
		c.unsupported(e.at("recordTriggerType"), "recordTriggerType")
	}
	for _, ch := range e.Children {
		switch ch.XMLName.Local {
		case "filters":
			cond := Condition{Left: "$Record." + ch.field("field"), Operator: ch.field("operator")}
			left := c.reference(ch.at("field"), cond.Left, false)
			v, right := c.requiredOperand(ch, "value")
			cond.Right = v
			if cond.Operator == "IsChanged" {
				if left != nil {
					c.reference(ch, "$Record__Prior."+ch.field("field"), false)
				}
				if right == nil || right.Kind != value.KBoolean || right.Collection || v.Literal == nil {
					c.unsupported(ch, "IsChanged requires a booleanValue")
				}
			} else if !listed(compareOperators, cond.Operator) || left != nil && right != nil && !left.CanCompare(cond.Operator, *right) {
				c.unsupported(ch.at("operator"), cond.Operator)
			}
			tr.Filters = append(tr.Filters, cond)
		case "filterFormula":
			tr.Formula = c.compileFormula(ch, value.Type{Kind: value.KBoolean})
		}
	}
	if !validConditionLogic(tr.FilterLogic, len(tr.Filters)) {
		c.unsupported(e.at("filterLogic"), tr.FilterLogic)
	}
	c.g.Start = c.connector(e, "connector")
}
