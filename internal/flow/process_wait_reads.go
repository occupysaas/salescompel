package flow

import (
	"fmt"
	"slices"
)

// waitPath is one event's path, which runs alone in an interview of its own.
type waitPath struct {
	event, start string
	nodes        map[string]bool
	visits       map[string]int  // how many paths, the save's included, reach an element
	refused      map[string]bool // reported references
}

func (c *compiler) checkWaitPath(doc *xmlOption, w *Wait, p waitPath, canEnd map[string]bool) {
	for _, e := range doc.Children {
		name := e.field("name")
		if !p.nodes[name] {
			continue
		}
		if !canEnd[name] {
			c.unsupported(e, "wait event "+p.event+" cannot end from "+name)
		}
		if e.XMLName.Local == "waits" {
			if name != w.Name {
				c.unsupported(e, "wait event "+p.event+" leading to another wait "+name)
			}
			continue
		}
		c.checkWaitReads(name, name, p, map[string]bool{}, e)
	}
}

// checkWaitReads follows what owner reads: the element node itself, or a
// resource that it uses.
func (c *compiler) checkWaitReads(node, owner string, p waitPath, seen map[string]bool, at *xmlOption) {
	for _, ref := range c.resourceRefs[owner] {
		if seen[ref] || p.refused[ref] {
			continue
		}
		seen[ref] = true
		r := c.g.Resources[ref]
		readable, follow := false, false
		switch {
		case ref == "$Record":
			readable = true
		case c.autoSubflows[ref]:
			readable = c.setOnPath(node, ref, []string{ref}, p)
		case ref == "$Record__Prior" || r == nil:
		case r.Kind == Outcome:
			readable = c.setOnPath(node, ref, []string{r.Decision}, p)
		case r.Kind == Variable:
			writers := c.processWriters[ref]
			if c.g.Nodes[ref] != nil { // A loop item or an automatic lookup result.
				writers = append([]string{ref}, writers...)
			}
			readable = c.setOnPath(node, ref, writers, p)
			follow = resourceKind(c.names[ref])
		default:
			readable, follow = true, true
		}
		if !readable {
			p.refused[ref] = true
			c.reason(at, CodeUnsupportedOption, fmt.Sprintf("Wait event %s cannot read %s in %s", p.event, c.sourceRef(ref), owner))
		} else if follow {
			c.checkWaitReads(node, ref, p, seen, at)
		}
	}
}

// setOnPath reports whether node reads the same value of ref as it would in
// the interview of the save. Only the event's own elements may set it. If one
// of them also runs in the save or for another event, it may have left a value
// behind, so every way to node must set ref again.
func (c *compiler) setOnPath(node, ref string, writers []string, p waitPath) bool {
	shared := false
	for _, w := range writers {
		if !p.nodes[w] {
			return false
		}
		shared = shared || p.visits[w] > 1
	}
	if len(writers) == 0 || !shared {
		return len(writers) > 0
	}
	sets := map[string]bool{}
	for _, w := range writers {
		sets[w] = c.g.Nodes[w].sets(ref)
	}
	pending := []string{p.start}
	seen := map[string]bool{}
	for len(pending) > 0 {
		name := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		n := c.g.Nodes[name]
		if n == nil || seen[name] {
			continue
		}
		seen[name] = true
		switch {
		case name == node:
			return false
		case !sets[name]:
			pending = n.appendTargets(pending)
		case n.Loop != nil:
			// An empty collection sets no item.
			pending = append(pending, n.Loop.NoMoreValues)
		default:
			pending = append(pending, n.Fault)
		}
	}
	return true
}

// sets reports whether n, unless it fails, always gives all of ref a value.
func (n *Node) sets(ref string) bool {
	if op := n.Record; op != nil && op.Op == "lookup" && ref != n.Name && !op.NullIfNone && (op.First || ref != op.Output) {
		return false // Without a match the old value stays.
	}
	for _, a := range n.Assign {
		if a.Target == ref {
			return true
		}
	}
	// What is left is an output. Setting one field leaves the others.
	switch {
	case n.Kind == "assignments":
		return false
	case n.Loop != nil:
		return ref == n.Name || ref == n.Loop.AssignNextValueToReference
	case n.Record != nil:
		op := n.Record
		return ref == n.Name || ref == op.Output || ref == op.IDTo || slices.ContainsFunc(op.OutputAssignments, func(a FieldAssign) bool { return a.Target == ref })
	case n.Subflow != nil:
		return ref == n.Name || slices.ContainsFunc(n.Subflow.Outputs, func(o CallOutput) bool { return o.Target == ref })
	}
	return n.Kind == "decisions"
}
