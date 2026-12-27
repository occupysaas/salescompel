package flow

import (
	"bytes"
	"encoding/xml"
	"slices"
	"sort"
	"strconv"
	"strings"

	"salescompel/internal/flow/value"
	"salescompel/internal/metadata"
)

const (
	CodeUnsupportedOption = "unsupported-option"
	CodeInvalidReference  = "invalid-reference"
)

type xmlOption struct {
	XMLName  xml.Name
	Text     string       `xml:",chardata"`
	Children []*xmlOption `xml:",any"`
	order    int
}

func (e *xmlOption) child(k string) *xmlOption {
	for _, ch := range e.Children {
		if ch.XMLName.Local == k {
			return ch
		}
	}
	return nil
}
func (e *xmlOption) field(k string) string {
	if ch := e.child(k); ch != nil {
		return strings.TrimSpace(ch.Text)
	}
	return ""
}
func (e *xmlOption) index(i *int) {
	e.order = *i
	*i++
	for _, ch := range e.Children {
		ch.index(i)
	}
	e.Children = slices.DeleteFunc(e.Children, func(ch *xmlOption) bool { return ch.XMLName.Local == "processMetadataValues" })
}

type diagnostic struct {
	order  int
	reason Reason
}
type compiler struct {
	processMeta                   map[string]*xmlOption
	recordVariable, priorVariable string
	refusedFields                 map[string]bool
	autoSubflows                  map[string]bool
	services                      serviceIndex
	processWriters                map[string][]string
	resourceRefs                  map[string][]string
	formulaEnv                    *formulaEnv
	apex                          *apexIndex
	names                         map[string]string
	g                             *Graph
	snap                          *metadata.Snapshot
	element                       *xmlOption
	diagnostics                   []diagnostic
}

func (c *compiler) reason(at *xmlOption, code, message string) {
	c.diagnostics = append(c.diagnostics, diagnostic{at.order, Reason{c.element.XMLName.Local, c.element.field("name"), code, message}})
}
func (c *compiler) unsupported(at *xmlOption, option string) {
	c.reason(at, CodeUnsupportedOption, c.sourceRef(option)+" isn't supported in flows yet")
}
func (c *compiler) invalid(at *xmlOption, ref string) {
	c.reason(at, CodeInvalidReference, "Invalid flow reference: "+c.sourceRef(ref))
}

const inertHeaders = "areMetricsLoggedToDataCloud isTemplate timeZoneSidKey isAdditionalPermissionRequiredToRun sourceTemplate migratedFromWorkflowRuleName customProperties"

const headers = "apiVersion description environments interviewLabel label processType runInMode status triggerOrder"

func listed(list, name string) bool {
	return slices.Contains(strings.Fields(list), name)
}
func resourceKind(s string) bool {
	return listed("variables constants formulas textTemplates choices", s)
}
func recordKind(s string) bool {
	return listed("recordLookups recordUpdates recordCreates recordDeletes", s)
}

// Compile checks the entire flow and returns a graph only when all checks pass.
// A nil snapshot defers catalog lookups.
func Compile(snap *metadata.Snapshot, content []byte) (*Graph, Report) {
	dec := xml.NewDecoder(bytes.NewReader(content))
	root, err := firstElement(dec)
	var doc xmlOption
	if err == nil && root.Name.Local != "Flow" {
		return nil, unreadable("root element is " + root.Name.Local + ", not Flow")
	}
	if err == nil {
		err = dec.DecodeElement(&doc, &root)
	}
	if err == nil {
		err = rest(dec)
	}
	if err != nil {
		return nil, unreadable(err.Error())
	}
	g := &Graph{ProcessType: doc.field("processType"), RunInMode: doc.field("runInMode"), APIVersion: doc.field("apiVersion"), Resources: map[string]*Resource{}, Nodes: map[string]*Node{}}
	c := compiler{resourceRefs: make(map[string][]string), g: g, snap: snap, names: make(map[string]string)}
	if g.ProcessType == "Workflow" {
		c.processMeta = processMetadata(&doc)
	}
	i := 0
	doc.index(&i)
	c.normalizeProcess(&doc)
	c.declareTrigger(&doc)
	c.declareSchedule(&doc)
	triggered := c.declare(&doc)
	c.declareProcessOutcomes(&doc)
	c.declareCallOutputs(&doc)
	c.declareLookupOutputs(&doc)
	c.declareLoopItems(&doc)
	c.declareScreenFields(&doc)
	var reasons []Reason
	if !SupportsType(g.ProcessType, g.TriggerType) || triggered && g.TriggerType == "" {
		name := g.ProcessType
		if g.TriggerType != "" {
			name += "/" + g.TriggerType
		}
		reasons = append(reasons, Reason{"processType", name, CodeRuntimeMissing, msgRuntimeMissing})
	}
	if doc.child("start") == nil {
		reasons = append(reasons, Reason{Element: "start", Code: CodeInvalidReference, Message: "The flow has no start element"})
	}
	for _, e := range doc.Children {
		c.checkElement(e)
	}
	c.formulaCycles(&doc)
	c.finishPaths(&doc)
	sort.SliceStable(c.diagnostics, func(i, j int) bool { return c.diagnostics[i].order < c.diagnostics[j].order })
	for _, d := range c.diagnostics {
		reasons = append(reasons, d.reason)
	}
	if len(reasons) > 0 {
		return nil, Report{Reasons: reasons}
	}
	g.markLastScreens()
	sort.Strings(g.Inputs)
	sort.Strings(g.Outputs)
	return g, Report{Supported: true}
}

// Index declarations before checking bodies so forward and unreachable references resolve alike.
func (c *compiler) declare(doc *xmlOption) bool {
	g := c.g
	triggered := false
	singletons := map[string]bool{}
	for _, e := range doc.Children {
		k := e.XMLName.Local
		name := e.field("name")
		c.element = e
		switch {
		case k == "start":
			if singletons[k] {
				c.unsupported(e, "duplicate start")
			}
			singletons[k] = true
			g.TriggerType = e.field("triggerType")
			for _, ch := range e.Children {
				key := strings.ToLower(ch.XMLName.Local)
				if strings.Contains(key, "trigger") || strings.Contains(key, "schedule") {
					triggered = true
				}
			}
		case listed(inertHeaders, k):
			continue
		case listed(headers, k):
			if singletons[k] && k != "environments" {
				c.unsupported(e, "duplicate "+k)
			}
			singletons[k] = true
			continue
		default:
			if name == "" && !Supports(k) {
				continue
			}
			if name == "" || c.names[name] != "" {
				c.invalid(e, name)
				continue
			}
			c.names[name] = k
			if !Supports(k) {
				continue
			}
			if k == "choices" || k == "dynamicChoiceSets" {
				c.declareChoice(e)
			} else if resourceKind(k) {
				r := &Resource{Name: name, Kind: ResourceKind(k), Input: e.field("isInput") == "true", Output: e.field("isOutput") == "true"}
				r.Type = value.Type{Kind: dataTypes[e.field("dataType")], Object: e.field("objectType"), Collection: e.field("isCollection") == "true"}
				r.Type.Scale, _ = strconv.Atoi(e.field("scale"))
				c.declareApex(e, r)
				g.Resources[name] = r
				if r.Input {
					g.Inputs = append(g.Inputs, name)
				}
				if r.Output {
					g.Outputs = append(g.Outputs, name)
				}
			} else {
				g.Nodes[name] = &Node{Name: name, Kind: k}
			}
		}
	}
	return triggered
}

// A loop also exposes its current item under the loop's own name.
func (c *compiler) declareLoopItems(doc *xmlOption) {
	for _, e := range doc.Children {
		if e.XMLName.Local != "loops" {
			continue
		}
		name := e.field("name")
		n := c.g.Nodes[name]
		src := c.g.Resources[e.field("collectionReference")]
		if n == nil || n.Kind != "loops" || src == nil || !src.Type.Collection || c.g.Resources[name] != nil {
			continue
		}
		typ := src.Type
		typ.Collection = false
		c.g.Resources[name] = &Resource{Name: name, Kind: Variable, Type: typ}
	}
}

func (c *compiler) checkElement(e *xmlOption) {
	g := c.g
	k := e.XMLName.Local
	c.element = e
	if listed(inertHeaders, k) {
		// The org restricts such a flow to permitted users; there is no permission model for it yet.
		if k == "isAdditionalPermissionRequiredToRun" && strings.TrimSpace(e.Text) == "true" {
			c.unsupported(e, k)
		}
		return
	}
	if listed(headers, k) {
		c.schema(e, "")
		if k == "runInMode" && !listed("DefaultMode SystemModeWithSharing SystemModeWithoutSharing", strings.TrimSpace(e.Text)) {
			c.unsupported(e, e.Text)
		}
		if k == "interviewLabel" {
			c.parts(e)
		}
		return
	}
	if g.IsProcess() && c.checkProcessElement(e) {
		return
	}
	if k == "start" && g.Schedule != nil && Supports(k) {
		c.scheduleStart(e)
		return
	}
	if g.Trigger != nil && c.beforeElement(e) {
		return
	}
	if k == "customErrors" && Supports(k) && !c.customErrorAllowed() {
		c.reason(e, CodeRuntimeMissing, msgCustomErrorPlace)
		return
	}
	// Only processes have waits, and checkProcessElement has handled those.
	if !Supports(k) || k == "waits" {
		c.reason(e, CodeRuntimeMissing, msgRuntimeMissing)
		return
	}
	if recordKind(k) {
		if n := g.Nodes[e.field("name")]; n != nil {
			n.Record = c.record(e)
			n.Next = c.connector(e, "connector")
			n.Fault = c.connector(e, "faultConnector")
		}
		return
	}
	c.schema(e, schemas[k])
	switch {
	case k == "screens":
		if g.ProcessType != "Flow" {
			c.unsupported(e, k)
		} else if n := g.Nodes[e.field("name")]; n != nil {
			c.screen(e, n)
		}
	case k == "choices" || k == "dynamicChoiceSets":
		c.checkChoice(e)
	case k == "subflows" || k == "actionCalls":
		if n := g.Nodes[e.field("name")]; n != nil {
			c.call(e, n)
		}
	case k == "start":
		g.Start = c.connector(e, "connector")
	case resourceKind(k):
		if r := g.Resources[e.field("name")]; r != nil {
			c.resource(e, r)
		}
	default:
		if n := g.Nodes[e.field("name")]; n != nil {
			c.logic(e, n)
		}
	}
}
func unreadable(msg string) Report {
	return Report{Reasons: []Reason{{Code: CodeUnparseable, Message: "The flow file can't be read: " + msg}}}
}

const placement = "name description label locationX locationY "
const targets = "targetReference"
const literals = "stringValue numberValue booleanValue dateValue dateTimeValue elementReference"

var schemas = map[string]string{
	"screens":             placement + "allowBack allowFinish allowPause pausedText connector fields showHeader showFooter styleProperties",
	"defaultValue":        literals,
	"validationRule":      "errorMessage formulaExpression",
	"visibilityRule":      "conditionLogic conditions",
	"choices":             "name description dataType choiceText value",
	"dynamicChoiceSets":   "name description dataType object displayField valueField sortField sortOrder filterLogic filters limit picklistObject picklistField",
	"subflows":            placement + "connector flowName inputAssignments outputAssignments storeOutputAutomatically",
	"actionCalls":         placement + "connector faultConnector actionName actionType flowTransactionModel nameSegment versionSegment versionString offset inputParameters outputParameters storeOutputAutomatically",
	"inputParameters":     "name value",
	"outputParameters":    "name assignToReference",
	"recordLookups":       recordPlacement + recordFilters + "sortField sortOrder getFirstRecordOnly queriedFields storeOutputAutomatically outputReference outputAssignments assignNullValuesIfNoRecordsFound",
	"recordCreates":       recordPlacement + "inputReference inputAssignments assignRecordIdToReference",
	"recordUpdates":       recordPlacement + recordFilters + "inputReference inputAssignments",
	"recordDeletes":       recordPlacement + recordFilters + "inputReference",
	"filters":             "field operator value",
	"inputAssignments":    "field value",
	"outputAssignments":   "field assignToReference",
	"start":               placement + "connector triggerType recordTriggerType object",
	"waitEvents":          "name label description conditionLogic conditions connector eventType inputParameters",
	"scheduledPaths":      "name label connector pathType timeSource recordField offsetNumber offsetUnit maxBatchSize",
	"schedule":            "frequency startDate startTime",
	"variables":           "name description dataType objectType apexClass scale isCollection isInput isOutput value",
	"constants":           "name description dataType scale value",
	"formulas":            "name description dataType scale expression",
	"textTemplates":       "name description text isViewedAsPlainText",
	"assignments":         placement + "assignmentItems connector",
	"customErrors":        placement + "connector customErrorMessages",
	"customErrorMessages": "errorMessage fieldSelection isFieldError",
	"decisions":           placement + "rules defaultConnectorLabel defaultConnector",
	"loops":               placement + "collectionReference iterationOrder assignNextValueToReference nextValueConnector noMoreValuesConnector",
	"assignmentItems":     "assignToReference operator value",
	"rules":               "name label description conditionLogic conditions connector",
	"conditions":          "leftValueReference operator rightValue",
	"connector":           targets, "faultConnector": targets, "defaultConnector": targets, "nextValueConnector": targets, "noMoreValuesConnector": targets,
	"value": literals, "rightValue": literals,
}

func (c *compiler) schema(e *xmlOption, allowed string) {
	if allowed != "" && strings.TrimSpace(e.Text) != "" {
		c.unsupported(e, "unexpected text in "+e.XMLName.Local)
	}
	seen := map[string]bool{}
	for _, ch := range e.Children {
		k := ch.XMLName.Local
		if c.g.Trigger != nil && !c.g.Trigger.AfterSave && e.XMLName.Local == "start" && k == "scheduledPaths" {
			// Only an after-save flow has scheduled paths.
			c.refuseBefore(ch, CodeUnsupportedOption)
			c.element = e
			continue
		}
		if !listed(allowed, k) || seen[k] && !listed("assignmentItems rules conditions scheduledPaths waitEvents filters queriedFields inputAssignments outputAssignments inputParameters outputParameters fields choiceReferences customErrorMessages", k) {
			c.unsupported(ch, k)
			continue
		}
		seen[k] = true
		if e.XMLName.Local == "screens" && k == "fields" || k == "styleProperties" {
			continue
		}
		fields := schemas[k]
		if e.XMLName.Local == "subflows" {
			switch k {
			case "inputAssignments":
				fields = schemas["inputParameters"]
			case "outputAssignments":
				fields = schemas["outputParameters"]
			}
		}
		c.schema(ch, fields)
	}
}
func (c *compiler) unregistered(name string) bool {
	kind, ok := c.names[name]
	return ok && !Supports(kind)
}

func (c *compiler) connector(e *xmlOption, key string) string {
	ch := e.child(key)
	if ch == nil {
		return ""
	}
	ref := ch.field("targetReference")
	if c.g.Nodes[ref] == nil && !c.unregistered(ref) {
		c.invalid(ch.at("targetReference"), ref)
	}
	return ref
}
