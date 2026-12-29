package flow

import (
	"strconv"

	"salescompel/internal/flow/value"
)

type Trigger struct {
	Waits           []Wait
	CancelVar       string
	Paths           []ScheduledPath
	Process, Repeat bool
	AfterSave       bool
	// BeforeDelete marks a flow that runs before a record is deleted. Its
	// $Record is read-only and it has no $Record__Prior.
	BeforeDelete       bool
	Object             string
	OnCreate, OnUpdate bool
	Filters            []Condition
	FilterLogic        string
	Formula            *FormulaRef
	RequireChange      bool
	Order              *int
}

// Actions reports whether the flow may act on other records: its record
// elements write through the save pipeline, and it may call subflows and
// actions. An after-save and a before-delete flow may; a before-save flow
// only changes its own record.
func (t *Trigger) Actions() bool { return t.AfterSave || t.BeforeDelete }

func (c *compiler) declareTrigger(doc *xmlOption) {
	tr := c.g.Trigger
	var object *xmlOption
	if tr != nil && tr.Process {
		c.element = c.processMeta["ObjectType"]
		if c.element == nil {
			c.element = doc
		}
		object = c.element
	} else {
		start := doc.child("start")
		if start == nil || !listed("RecordBeforeSave RecordAfterSave RecordBeforeDelete", start.field("triggerType")) || c.g.ProcessType != "AutoLaunchedFlow" {
			return
		}
		tr = &Trigger{Object: start.field("object"), AfterSave: start.field("triggerType") == "RecordAfterSave", BeforeDelete: start.field("triggerType") == "RecordBeforeDelete"}
		c.g.Trigger = tr
		c.element, object = start, start.at("object")
	}
	if tr.Object == "" {
		c.invalid(object, "object")
	} else if c.snap != nil {
		obj, err := c.snap.Object(tr.Object)
		if err != nil {
			c.invalid(object, tr.Object)
		} else {
			tr.Object = obj.Name
			c.use(obj.Name)
		}
	}
	for _, name := range []string{"$Record", "$Record__Prior"} {
		kind := Variable
		if name == "$Record__Prior" {
			if tr.BeforeDelete {
				continue // a record being deleted has no earlier version
			}
			kind = Constant
		}
		if tr.BeforeDelete {
			kind = Constant // the record being deleted is read-only (D87-03)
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
	if e.XMLName.Local == "scheduledPaths" {
		c.reason(e, code, "Flows with the trigger type "+c.g.TriggerType+" can't have scheduled paths.")
		return
	}
	c.reason(e, code, e.XMLName.Local+" isn't supported in before-save flows")
}

// Return true when this element needs trigger-specific compilation.
func (c *compiler) beforeElement(e *xmlOption) bool {
	k := e.XMLName.Local
	if k == "start" {
		if c.g.Trigger.Actions() && !Supports(k) {
			return false
		}
		c.triggerStart(e)
		return true
	}
	if k == "customErrors" && Supports(k) && c.customErrorAllowed() {
		c.customErrors(e)
		return true
	}
	if c.g.Trigger.Actions() {
		if k != "recordUpdates" || e.field("inputReference") != "$Record" || !Supports(k) {
			return false
		}
		c.schema(e, placement+"connector faultConnector inputReference inputAssignments")
		if n := c.g.Nodes[e.field("name")]; n != nil {
			n.Record = &RecordOp{Op: "update", Object: c.g.Trigger.Object, Input: "$Record", FilterLogic: "and"}
			c.recordFields(e, n.Record)
			n.Next = c.connector(e, "connector")
			n.Fault = c.connector(e, "faultConnector")
		}
		return true
	}
	switch k {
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
	if tr.BeforeDelete {
		// A delete has one event. The start may name it or leave it out.
		if event := e.field("recordTriggerType"); event != "Delete" && e.child("recordTriggerType") != nil {
			c.unsupported(e.at("recordTriggerType"), "recordTriggerType")
		}
		if tr.RequireChange {
			c.unsupported(e.at("doesRequireRecordChangedToMeetCriteria"), "doesRequireRecordChangedToMeetCriteria")
		}
		c.entryFilters(e, tr)
		c.g.Start = c.connector(e, "connector")
		return
	}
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
	c.entryFilters(e, tr)
	if tr.AfterSave {
		c.scheduledPaths(e, tr)
	}
	c.g.Start = c.connector(e, "connector")
}

func (c *compiler) entryFilters(e *xmlOption, tr *Trigger) {
	for _, ch := range e.Children {
		switch ch.XMLName.Local {
		case "filters":
			cond := Condition{Left: "$Record." + ch.field("field"), Operator: ch.field("operator")}
			left := c.reference(ch.at("field"), cond.Left, false)
			v, right := c.requiredOperand(ch, "value")
			cond.Right = v
			if cond.Operator == "IsChanged" && c.g.Trigger != nil {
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
			if c.g.Schedule != nil {
				c.reason(ch, CodeUnsupportedOption, "The formula expression is invalid.")
				continue
			}
			tr.Formula = c.compileFormula(ch, value.Type{Kind: value.KBoolean})
		}
	}
	if !validConditionLogic(tr.FilterLogic, len(tr.Filters)) {
		c.unsupported(e.at("filterLogic"), tr.FilterLogic)
	}
}
