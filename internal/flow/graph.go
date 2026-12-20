package flow

import (
	"salescompel/internal/flow/value"
	"salescompel/internal/formula"
	"salescompel/internal/metadata"
)

type Graph struct {
	Choices                                         map[string]*Choice
	ChoiceSets                                      map[string]*ChoiceSet
	Deferred                                        map[string]bool
	Schedule                                        *Schedule
	Trigger                                         *Trigger
	Fields                                          map[string]metadata.Field
	ProcessType, TriggerType, RunInMode, APIVersion string
	Start                                           string
	Resources                                       map[string]*Resource
	Nodes                                           map[string]*Node
	Inputs, Outputs                                 []string
}
type ResourceKind string

const (
	ChoiceResource ResourceKind = "choices"
	Variable       ResourceKind = "variables"
	Constant       ResourceKind = "constants"
	Formula        ResourceKind = "formulas"
	TextTemplate   ResourceKind = "textTemplates"
)

type Resource struct {
	Name          string
	Kind          ResourceKind
	Type          value.Type
	Input, Output bool
	Default       *Operand
	Formula       *FormulaRef
	Template      []Part
}
type FormulaRef struct {
	Checked *formula.Checked
	Source  string
	Type    value.Type
	Refs    []string
}
type Part struct{ Text, Ref string }
type Operand struct {
	Literal *value.Value
	Ref     string
}
type Node struct {
	Screen       *ScreenOp
	Subflow      *SubflowOp
	Action       *ActionOp
	Name, Kind   string
	Next, Fault  string
	Assign       []AssignItem
	Rules        []Rule
	DefaultNext  string
	Loop         *Loop
	Record       *RecordOp
	CustomErrors []CustomMessage
}

// CustomMessage is one message of a Custom Error element. Field is empty for a
// message shown for the whole record, or the triggering object's field name.
type CustomMessage struct {
	Text  []Part
	Field string
}
type AssignItem struct {
	Target, Operator string
	Value            Operand
}
type Rule struct {
	Name, ConditionLogic, Next string
	Conditions                 []Condition
}
type Condition struct {
	Left, Operator string
	Right          Operand
}
type Loop struct{ CollectionReference, IterationOrder, AssignNextValueToReference, NextValue, NoMoreValues string }

type CallParam struct {
	Name  string
	Value Operand
}
type CallOutput struct{ Name, Target string }
type SubflowOp struct {
	Flow    string
	Inputs  []CallParam
	Outputs []CallOutput
	Auto    bool
}
type ActionOp struct {
	Type, Name string
	Inputs     []CallParam
	Outputs    []CallOutput
	Auto       bool
}

func (n *Node) Boundary() bool { return n.Record != nil || n.Subflow != nil || n.Action != nil }
