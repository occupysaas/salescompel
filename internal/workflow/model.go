// Package workflow stores parsed Workflow metadata.
package workflow

import "salescompel/internal/assignment"

// Trigger is onCreateOnly, onCreateOrTriggeringUpdate, or onAllChanges.
type Trigger string
type ActionRef struct {
	Type string `xml:"type"`
	Name string `xml:"name"`
}

type TimeTrigger struct {
	ID      string      `xml:"-"`
	Offset  int         `xml:"timeLength"`
	Unit    string      `xml:"workflowTimeTriggerUnit"` // Hours or Days.
	Field   string      `xml:"offsetFromField"`         // Empty means the rule trigger date.
	Actions []ActionRef `xml:"actions"`
}

type Rule struct {
	ID             string                 `xml:"-"`
	Object         string                 `xml:"-"`
	Name           string                 `xml:"fullName"`
	BooleanFilter  string                 `xml:"booleanFilter"`
	Formula        string                 `xml:"formula"`
	Trigger        Trigger                `xml:"triggerType"`
	Position       int                    `xml:"-"`
	Active         bool                   `xml:"-"`
	DeclaredActive bool                   `xml:"active"`
	Criteria       []assignment.Criterion `xml:"-"`
	Actions        []ActionRef            `xml:"actions"`
	Timed          []TimeTrigger          `xml:"workflowTimeTriggers"`
	DeployedBy     string                 `xml:"-"`
}

type FieldUpdate struct {
	Name         string `xml:"fullName"`
	Field        string `xml:"field"`
	Operation    string `xml:"operation"`
	Literal      string `xml:"literalValue"`
	Formula      string `xml:"formula"`
	Lookup       string `xml:"lookupValue"`
	LookupType   string `xml:"lookupValueType"`
	TargetObject string `xml:"targetObject"`
	Reevaluate   bool   `xml:"reevaluateOnChange"`
	Notify       bool   `xml:"notifyAssignee"`
}

type Task struct {
	Name           string `xml:"fullName"`
	AssignedTo     string `xml:"assignedTo"`
	AssignedToType string `xml:"assignedToType"`
	Subject        string `xml:"subject"`
	Description    string `xml:"description"`
	Priority       string `xml:"priority"`
	Status         string `xml:"status"`
	OffsetField    string `xml:"offsetFromField"`
	DueOffset      int    `xml:"dueDateOffset"`
	Notify         bool   `xml:"notifyAssignee"`
}

type Other struct{ Type, Name string }

type Set struct {
	sources map[string]string
	Object  string
	Rules   []Rule
	Updates map[string]FieldUpdate
	Tasks   map[string]Task
	Others  map[string]Other
	// Messages holds the content of the outbound messages listed in Others.
	Messages map[string]OutboundMessage
}

func empty(object string) Set {
	return Set{Object: object, Updates: map[string]FieldUpdate{}, Tasks: map[string]Task{}, Others: map[string]Other{}, Messages: map[string]OutboundMessage{}}
}
