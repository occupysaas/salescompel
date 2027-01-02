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
	Related                                         map[string]RelatedField     // by reference, in processes only
	Apex                                            map[string]*value.ApexClass // the resolved Apex-defined classes, by lower-case name
	ApexRefs                                        map[string]value.Type       // the type of each Apex-defined field path, by reference
	ProcessType, TriggerType, RunInMode, APIVersion string
	Start                                           string
	Resources                                       map[string]*Resource
	Nodes                                           map[string]*Node
	Inputs, Outputs                                 []string
	Uses                                            Uses
	Callouts                                        bool
}
type ResourceKind string

const (
	Outcome        ResourceKind = "rules"
	ChoiceResource ResourceKind = "choices"
	Variable       ResourceKind = "variables"
	Constant       ResourceKind = "constants"
	Formula        ResourceKind = "formulas"
	TextTemplate   ResourceKind = "textTemplates"
)

type Resource struct {
	Decision      string // owning decision for an outcome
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
	Wait         *Wait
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
	Launch  bool // A process action that requires an active target.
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
	Service    *ServiceCall // an External Service action (compile_extsvc.go)
	Message    *MessageCall // an outbound message (compile_outbound.go)
}

func (n *Node) Boundary() bool { return n.Record != nil || n.Subflow != nil || n.Action != nil }
