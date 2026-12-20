package flow

import (
	"fmt"
	"strconv"
	"strings"

	"salescompel/internal/flow/value"
)

type Wait struct {
	Name   string
	Events []ScheduledPath
}

func (w Wait) PathName(event string) string { return w.Name + "." + event }

func (g *Graph) WaitEvent(pathName string) (ScheduledPath, bool) {
	if g.Trigger != nil {
		for _, w := range g.Trigger.Waits {
			for _, p := range w.Events {
				if w.PathName(p.Name) == pathName {
					return p, true
				}
			}
		}
	}
	return ScheduledPath{}, false
}

func (c *compiler) finishWaits(doc *xmlOption) {
	tr := c.g.Trigger
	if r := c.g.Resources["cancelWaits"]; r != nil && r.Kind == Variable && r.Type.Kind == value.KString && r.Type.Collection && r.Output {
		tr.CancelVar = r.Name
	}
	if !Supports("waits") {
		return
	}
	type eventPath struct {
		event *xmlOption
		nodes map[string]bool
	}
	paths := map[*Graph]eventPath{}
	visits := map[string]int{}
	var elements []*xmlOption
	for _, e := range doc.Children {
		if e.XMLName.Local != "waits" || c.g.Nodes[e.field("name")] == nil {
			continue
		}
		c.element = e
		c.schema(e, placement+"defaultConnectorLabel waitEvents")
		w := Wait{Name: e.field("name")}
		seen := map[string]bool{}
		for _, event := range e.Children {
			if event.XMLName.Local != "waitEvents" {
				continue
			}
			p := c.waitEvent(event, w.Name)
			nodes := c.g.reachable([]string{p.Graph.Start}, nil)
			paths[p.Graph] = eventPath{event, nodes}
			for name := range nodes {
				visits[name]++
			}
			if p.Name == "" || strings.Contains(p.Name, ".") || seen[p.Name] {
				c.unsupported(event, "missing or ambiguous wait event name "+p.Name)
			}
			seen[p.Name] = true
			w.Events = append(w.Events, p)
		}
		if len(w.Events) == 0 {
			c.unsupported(e, "wait without events")
		}
		tr.Waits = append(tr.Waits, w)
		elements = append(elements, e)
	}
	if len(elements) == 0 {
		return
	}
	for name := range c.g.reachable([]string{c.g.Start}, nil) {
		visits[name]++
	}
	canEnd := c.g.canEndPath()
	var unguarded map[string]bool
	if tr.OnUpdate {
		unguarded = c.g.reachable([]string{c.g.Start}, func(n *Node) bool {
			return n.Kind == "decisions" && c.referencesPrior(n.Name, map[string]bool{})
		})
	}
	pathTrigger := *tr
	pathTrigger.Waits = nil
	for i, e := range elements {
		w := &tr.Waits[i]
		c.element = e
		c.g.Nodes[w.Name].Wait = w
		if unguarded[w.Name] {
			c.unsupported(e, "a wait reachable without a decision on the prior record")
		}
		for j := range w.Events {
			p := &w.Events[j]
			c.g.pathView(p, &pathTrigger)
			path := paths[p.Graph]
			if !c.eventNotRun(path.event, p.Name, path.nodes, visits) {
				c.unsupported(path.event, "wait event condition other than checking that "+p.Name+" has not run")
			}
			c.checkWaitPath(doc, w, p, path.nodes, canEnd)
		}
	}
}

func (c *compiler) waitEvent(e *xmlOption, wait string) ScheduledPath {
	p := ScheduledPath{Name: e.field("name"), Label: e.field("label"), BatchSize: 200, Graph: &Graph{Start: c.connector(e, "connector")}}
	if p.Graph.Start == "" {
		c.unsupported(e, "missing wait event connector")
	}
	params := map[string]*xmlOption{}
	allowed := "TimeOffset TimeOffsetUnit "
	switch e.field("eventType") {
	case "AlarmEvent":
		allowed += "AlarmTime"
	case "DateRefAlarmEvent":
		allowed += "TimeTableColumnEnumOrId EntityObjectId TimeFieldColumnEnumOrId"
	default:
		c.unsupported(e, "wait event type "+e.field("eventType"))
	}
	for _, ch := range e.Children {
		if ch.XMLName.Local != "inputParameters" {
			continue
		}
		k := ch.field("name")
		if _, duplicate := params[k]; duplicate || !listed(allowed, k) {
			c.unsupported(ch, "unexpected or repeated wait parameter "+k)
		}
		params[k] = ch.child("value")
	}
	param := func(name, kind string) string {
		if v := params[name]; v != nil && len(v.Children) == 1 {
			return v.field(kind)
		}
		return ""
	}
	raw := param("TimeOffset", "numberValue")
	offset, ok := value.ParseNumber(raw)
	var err error
	if ok {
		p.Offset, err = strconv.Atoi(offset.Param().(string))
	}
	if !ok || err != nil {
		c.unsupported(e, "TimeOffset must be a whole number of days or hours")
	}
	p.Unit = param("TimeOffsetUnit", "stringValue")
	if !listed("Days Hours", p.Unit) {
		c.unsupported(e, "TimeOffsetUnit "+p.Unit)
	}
	switch e.field("eventType") {
	case "AlarmEvent":
		if !c.waitStartClock(param("AlarmTime", "elementReference"), wait) {
			c.unsupported(e, "AlarmTime other than the wait's start time")
		}
	case "DateRefAlarmEvent":
		object := param("TimeTableColumnEnumOrId", "stringValue")
		if object == "" || !strings.EqualFold(object, c.g.Trigger.Object) {
			c.unsupported(e, "TimeTableColumnEnumOrId "+object)
		}
		if param("EntityObjectId", "elementReference") != "$Record.Id" {
			c.unsupported(e, "EntityObjectId other than the triggering record")
		}
		p.Source = param("TimeFieldColumnEnumOrId", "stringValue")
		valid := p.Source != "" && !strings.Contains(p.Source, ".")
		if valid && c.snap != nil {
			f, err := c.snap.Field(c.g.Trigger.Object, p.Source)
			valid = err == nil && (f.Type == "date" || f.Type == "datetime")
			if valid {
				p.Source = f.Name
			}
		}
		if !valid {
			c.unsupported(e, "TimeFieldColumnEnumOrId "+p.Source+" must be a date or date/time field")
		}
	}
	return p
}

// Only this event can mark its completion. A flag set on the save path or by
// another event would make unconditional queueing change the process's behavior.
func (c *compiler) eventNotRun(e *xmlOption, event string, nodes map[string]bool, visits map[string]int) bool {
	var condition *xmlOption
	for _, ch := range e.Children {
		if ch.XMLName.Local == "conditions" {
			if condition != nil {
				return false
			}
			condition = ch
		}
	}
	if logic := e.field("conditionLogic"); condition == nil || logic != "" && !validConditionLogic(logic, 1) {
		return false
	}
	right := condition.child("rightValue")
	if condition.field("operator") != "EqualTo" || right == nil || len(right.Children) != 1 || right.field("booleanValue") != "false" {
		return false
	}
	flag := condition.field("leftValueReference")
	r := c.g.Resources[flag]
	if r == nil || r.Kind != Variable || r.Type.Kind != value.KBoolean || r.Type.Collection || r.Input ||
		r.Default == nil || r.Default.Literal == nil || r.Default.Literal.Param() != false {
		return false
	}
	writers := c.processWriters[flag]
	for _, writer := range writers {
		n := c.g.Nodes[writer]
		if !nodes[writer] || visits[writer] != 1 || n.Kind != "assignments" {
			return false
		}
		for _, a := range n.Assign {
			if a.Target == flag && (a.Operator != "Assign" || a.Value.Literal == nil || a.Value.Literal.Param() != true) {
				return false
			}
		}
	}
	// A path that just ends can omit the post-action assignment.
	return len(writers) > 0 || flag == event+"_postActionExecutionVariable"
}

// The start time can be supplied by the variable default or an assignment before the wait.
func (c *compiler) waitStartClock(name, wait string) bool {
	r := c.g.Resources[name]
	if r == nil || r.Kind != Variable || r.Type.Collection || r.Type.Kind != value.KDateTime || r.Input {
		return false
	}
	setsClock := map[string]bool{}
	for _, owner := range c.processWriters[name] {
		n := c.g.Nodes[owner]
		if n.Kind != "assignments" {
			return false
		}
		for _, a := range n.Assign {
			if a.Target == name {
				if a.Operator != "Assign" || a.Value.Ref != "$Flow.CurrentDateTime" {
					return false
				}
				setsClock[owner] = true
			}
		}
	}
	if r.Default != nil && r.Default.Ref == "$Flow.CurrentDateTime" {
		return true
	}
	return len(setsClock) > 0 && !c.g.reachable([]string{c.g.Start}, func(n *Node) bool { return setsClock[n.Name] })[wait]
}

func (c *compiler) checkWaitPath(doc *xmlOption, w *Wait, p *ScheduledPath, nodes, canEnd map[string]bool) {
	seen := map[string]bool{}
	for _, e := range doc.Children {
		name := e.field("name")
		if !nodes[name] {
			continue
		}
		if !canEnd[name] {
			c.unsupported(e, "wait event "+p.Name+" cannot end from "+name)
		}
		if e.XMLName.Local == "waits" {
			if name != w.Name {
				c.unsupported(e, "wait event "+p.Name+" leading to another wait "+name)
			}
			continue
		}
		c.checkWaitReads(name, nodes, seen, p.Name, e)
	}
}

func (c *compiler) checkWaitReads(owner string, nodes, seen map[string]bool, event string, at *xmlOption) {
	for _, ref := range c.resourceRefs[owner] {
		if seen[ref] {
			continue
		}
		seen[ref] = true
		r := c.g.Resources[ref]
		switch {
		case ref == "$Record":
			continue
		case ref == "$Record__Prior" || r == nil:
		case r.Kind == Outcome:
			if nodes[r.Decision] {
				continue
			}
		case r.Kind == Variable:
			// Loop items and automatic lookup results are set by their own node.
			local := nodes[ref]
			for _, writer := range c.processWriters[ref] {
				local = nodes[writer]
				if !local {
					break
				}
			}
			if local {
				if resourceKind(c.names[ref]) {
					c.checkWaitReads(ref, nodes, seen, event, at)
				}
				continue
			}
		default:
			c.checkWaitReads(ref, nodes, seen, event, at)
			continue
		}
		c.reason(at, CodeUnsupportedOption, fmt.Sprintf("Wait event %s cannot read %s in %s", event, c.sourceRef(ref), owner))
	}
}

// Walk back from interview ends, including waits. An event cannot hand its
// actions to the scheduler if a branch leads into a cycle with no way out.
func (g *Graph) canEndPath() map[string]bool {
	parents := map[string][]string{}
	var targets []string
	for name, n := range g.Nodes {
		targets = n.appendTargets(targets[:0])
		for _, target := range targets {
			parents[target] = append(parents[target], name)
		}
	}
	pending := []string{""}
	seen := map[string]bool{}
	for len(pending) > 0 {
		name := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if !seen[name] {
			seen[name] = true
			pending = append(pending, parents[name]...)
		}
	}
	return seen
}
