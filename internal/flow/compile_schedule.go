package flow

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"salescompel/internal/flow/value"
)

type ScheduledPath struct {
	Name, Label  string
	Offset       int
	Unit, Source string
	Async        bool
	BatchSize    int
	Graph        *Graph
}

type Schedule struct {
	Frequency, StartDate, StartTime, Object string
	Filters                                 []Condition
	FilterLogic                             string
	FilterFormula                           *FormulaRef
}

func (c *compiler) declareSchedule(doc *xmlOption) {
	start := doc.child("start")
	if start == nil || start.field("triggerType") != "Scheduled" || c.g.ProcessType != "AutoLaunchedFlow" {
		return
	}
	s := &Schedule{Object: start.field("object")}
	c.g.Schedule = s
	if s.Object == "" {
		return
	}
	if c.snap != nil {
		obj, err := c.snap.Object(s.Object)
		if err != nil {
			c.element = start
			c.invalid(start.at("object"), s.Object)
		} else {
			s.Object = obj.Name
			c.use(obj.Name)
		}
	}
	c.names["$Record"] = string(Variable)
	c.g.Resources["$Record"] = &Resource{Name: "$Record", Kind: Variable, Type: value.Type{Kind: value.KRecord, Object: s.Object}}
}

func (c *compiler) scheduleStart(e *xmlOption) {
	c.schema(e, placement+"connector triggerType schedule object filters filterFormula filterLogic")
	s := c.g.Schedule
	opt := e.child("schedule")
	if opt == nil {
		c.unsupported(e, "missing schedule")
		return
	}
	s.Frequency = opt.field("frequency")
	if !listed("Once Daily Weekly", s.Frequency) {
		c.reason(opt.at("frequency"), CodeUnsupportedOption, fmt.Sprintf("Only Once, Daily and Weekly schedules are supported. When the TriggerType field is set to \"Scheduled\", the Frequency field can't be set to %q.", s.Frequency))
	}
	s.StartDate = opt.field("startDate")
	if _, err := time.Parse(time.DateOnly, s.StartDate); err != nil {
		c.unsupported(opt.at("startDate"), "startDate")
	}
	wall, err := time.Parse(time.TimeOnly, strings.TrimSuffix(opt.field("startTime"), "Z"))
	if err != nil {
		c.unsupported(opt.at("startTime"), "startTime")
	} else {
		s.StartTime = wall.Format(time.TimeOnly)
	}
	filters := Trigger{FilterLogic: e.field("filterLogic")}
	if filters.FilterLogic == "" {
		filters.FilterLogic = "and"
	}
	c.entryFilters(e, &filters)
	s.Filters, s.FilterLogic = filters.Filters, filters.FilterLogic
	c.g.Start = c.connector(e, "connector")
}

func (c *compiler) scheduledPaths(e *xmlOption, tr *Trigger) {
	seen := map[string]bool{}
	for _, ch := range e.Children {
		if ch.XMLName.Local != "scheduledPaths" {
			continue
		}
		c.element = ch
		p := ScheduledPath{Name: ch.field("name"), Label: ch.field("label"), BatchSize: 200, Graph: &Graph{Start: c.connector(ch, "connector")}}
		if ch.child("connector") == nil {
			c.invalid(ch, "missing scheduled path connector")
		}
		if ch.child("maxBatchSize") != nil {
			n, err := strconv.Atoi(ch.field("maxBatchSize"))
			if err != nil || n < 1 || n > 200 {
				c.reason(ch.at("maxBatchSize"), CodeUnsupportedOption, p.Name+" (Scheduled Path) - Enter a batch size between 1 and 200.")
			}
			p.BatchSize = n
		}
		p.Async = ch.field("pathType") == "AsyncAfterCommit"
		if p.Async {
			if seen[""] {
				c.reason(ch, CodeUnsupportedOption, "You can have only one FlowScheduledPath of pathType AsyncAfterCommit in a flow.")
			}
			seen[""] = true
			for _, key := range strings.Fields("name offsetNumber offsetUnit timeSource recordField") {
				if ch.child(key) != nil {
					c.unsupported(ch.at(key), key+" on AsyncAfterCommit")
				}
			}
		} else {
			if ch.child("pathType") != nil {
				c.unsupported(ch.at("pathType"), ch.field("pathType"))
			}
			if p.Name == "" || seen[p.Name] {
				c.invalid(ch.at("name"), p.Name)
			}
			seen[p.Name] = true
			c.timedPath(ch, tr, &p)
		}
		tr.Paths = append(tr.Paths, p)
	}
	c.element = e
}

func (c *compiler) timedPath(ch *xmlOption, tr *Trigger, p *ScheduledPath) {
	offset, err := strconv.Atoi(ch.field("offsetNumber"))
	if err != nil {
		c.unsupported(ch.at("offsetNumber"), "offsetNumber")
	}
	p.Offset = offset
	p.Unit = ch.field("offsetUnit")
	if !listed("Minutes Hours Days Weeks Months", p.Unit) {
		c.reason(ch.at("offsetUnit"), CodeUnsupportedOption, fmt.Sprintf("'%s' is not a valid value for the enum 'FlowScheduledPathOffsetUnit'", p.Unit))
	}
	switch ch.field("timeSource") {
	case "RecordTriggerEvent":
		if tr.OnUpdate && !tr.RequireChange {
			c.reason(ch, CodeUnsupportedOption, "This flow has a scheduled path with a time source based on when a record is created or updated. Configure the flow to run only when a record is updated to meet the condition requirements.")
		}
		if ch.child("recordField") != nil {
			c.unsupported(ch.at("recordField"), "recordField on RecordTriggerEvent")
		}
	case "RecordField":
		p.Source = ch.field("recordField")
		valid := p.Source != ""
		if valid && c.snap != nil {
			f, err := c.snap.Field(tr.Object, p.Source)
			valid = err == nil && (f.Type == "date" || f.Type == "datetime")
			if valid {
				p.Source = f.Name
				c.use(tr.Object, f.Name)
			}
		}
		if !valid {
			c.reason(ch.at("recordField"), CodeInvalidReference, fmt.Sprintf("%s (Scheduled Path) - The scheduled path has an invalid time source. The %s field %q is an unsupported system field, or it’s not a date or date/time field.", p.Name, tr.Object, p.Source))
		}
	default:
		c.unsupported(ch.at("timeSource"), "timeSource")
	}
}

// Build path views after all nodes, resources and fields have been compiled.
func (c *compiler) finishPaths(doc *xmlOption) {
	tr := c.g.Trigger
	if tr != nil && tr.Process {
		c.finishWaits(doc)
		return
	}
	if tr == nil || len(tr.Paths) == 0 {
		return
	}
	// Keep the trigger context for record operations without nesting path graphs.
	pathTrigger := *tr
	pathTrigger.Paths = nil
	var pending []string
	for _, p := range tr.Paths {
		c.g.pathView(&p, &pathTrigger)
		pending = append(pending, p.Graph.Start)
	}
	reachable := c.g.reachable(pending, nil)
	for _, e := range doc.Children {
		name := e.field("name")
		if reachable[name] && e.XMLName.Local == "customErrors" {
			// A path runs after the save has committed, so there is no save left to fail.
			c.element = e
			c.reason(e, CodeUnsupportedOption, msgCustomErrorScheduled)
		}
		if reachable[name] && c.referencesPrior(name, map[string]bool{}) {
			c.element = e
			kind := map[string]string{"recordCreates": "Create Records", "recordUpdates": "Update Records", "recordDeletes": "Delete Records", "recordLookups": "Get Records", "assignments": "Assignment", "decisions": "Decision", "loops": "Loop", "customErrors": "Custom Error"}[e.XMLName.Local]
			c.reason(e, CodeInvalidReference, fmt.Sprintf("%s (%s) - Only flow paths that run immediately can reference the prior values of the triggering record. Remove the $Record__Prior reference from the %q %s element.", name, kind, name, kind))
		}
	}
}

func (c *compiler) referencesPrior(owner string, seen map[string]bool) bool {
	if seen[owner] {
		return false
	}
	seen[owner] = true
	for _, ref := range c.resourceRefs[owner] {
		if ref == "$Record__Prior" {
			return true
		}
		if resourceKind(c.names[ref]) && c.referencesPrior(ref, seen) {
			return true
		}
	}
	return false
}

func (g *Graph) pathView(p *ScheduledPath, tr *Trigger) {
	start := p.Graph.Start
	*p.Graph = *g
	p.Graph.Trigger = tr
	p.Graph.Start = start
}

// A stop node belongs to the result, but none of its outgoing edges are followed.
func (g *Graph) reachable(pending []string, stop func(*Node) bool) map[string]bool {
	reachable := map[string]bool{}
	for len(pending) > 0 {
		name := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		n := g.Nodes[name]
		if n == nil || reachable[name] {
			continue
		}
		reachable[name] = true
		if stop != nil && stop(n) {
			continue
		}
		pending = n.appendTargets(pending)
	}
	return reachable
}

// An empty target ends the path. A missing fault connector propagates the fault.
func (n *Node) appendTargets(dst []string) []string {
	if n.Fault != "" {
		dst = append(dst, n.Fault)
	}
	switch {
	case n.Kind == "decisions":
		dst = append(dst, n.DefaultNext)
		for _, r := range n.Rules {
			dst = append(dst, r.Next)
		}
	case n.Loop != nil:
		dst = append(dst, n.Loop.NextValue, n.Loop.NoMoreValues)
	default:
		dst = append(dst, n.Next)
	}
	return dst
}
