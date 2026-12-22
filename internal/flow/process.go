package flow

import (
	"encoding/xml"
	"iter"
	"maps"
	"slices"
	"strings"

	"salescompel/internal/formula"
)

// IsProcess reports whether the graph was compiled from a Process Builder file.
func (g *Graph) IsProcess() bool {
	return g.ProcessType == "Workflow" || g.ProcessType == "InvocableProcess"
}

// Keep the root settings before index discards Process Builder's editor metadata.
func processMetadata(doc *xmlOption) map[string]*xmlOption {
	meta := make(map[string]*xmlOption)
	for _, e := range doc.Children {
		if e.XMLName.Local == "processMetadataValues" {
			meta[e.field("name")] = e
		}
	}
	return meta
}

func (c *compiler) processSetting(name, kind string) string {
	if e := c.processMeta[name]; e != nil {
		if v := e.child("value"); v != nil {
			return v.field(kind)
		}
	}
	return ""
}

func (c *compiler) normalizeProcess(doc *xmlOption) {
	if !c.g.IsProcess() {
		return
	}
	c.processStart(doc)
	if c.g.ProcessType != "Workflow" {
		return
	}
	trigger := c.processSetting("TriggerType", "stringValue")
	if !listed("onAllChanges onCreateOnly", trigger) {
		c.element = doc
		if e := c.processMeta["TriggerType"]; e != nil {
			c.element = e
		}
		c.unsupported(c.element, "TriggerType "+trigger)
	}
	c.g.Trigger = &Trigger{Process: true, AfterSave: true, OnCreate: true, OnUpdate: trigger == "onAllChanges",
		Object: c.processSetting("ObjectType", "stringValue"), Repeat: c.processMeta["RecursiveCountVariable"] != nil, FilterLogic: "and"}
	c.recordVariable = c.takeProcessRecord(doc, "ObjectVariable")
	c.priorVariable = c.takeProcessRecord(doc, "OldObjectVariable")
	c.rewriteProcessReferences(doc)
}

func (c *compiler) takeProcessRecord(doc *xmlOption, setting string) string {
	name := c.processSetting(setting, "elementReference")
	c.element = doc
	if meta := c.processMeta[setting]; meta != nil {
		c.element = meta
	}
	if name == "" {
		c.invalid(c.element, setting)
		return ""
	}
	for i, e := range doc.Children {
		if e.XMLName.Local != "variables" || e.field("name") != name {
			continue
		}
		c.element = e
		c.schema(e, "name description dataType objectType isCollection isInput isOutput")
		object := c.g.Trigger.Object
		wrongObject := object != "" && !strings.EqualFold(e.field("objectType"), object)
		if e.field("dataType") != "SObject" || wrongObject || c.recordBool(e, "isCollection") {
			c.invalid(e, name)
		}
		c.recordBool(e, "isInput")
		c.recordBool(e, "isOutput")
		c.names[name] = "variables" // A second declaration is still a duplicate.
		doc.Children = slices.Delete(doc.Children, i, i+1)
		return name
	}
	c.invalid(c.element, name)
	return ""
}

func (c *compiler) processStart(doc *xmlOption) {
	start := doc.child("start")
	doc.Children = slices.DeleteFunc(doc.Children, func(ref *xmlOption) bool {
		if ref.XMLName.Local != "startElementReference" {
			return false
		}
		target := strings.TrimSpace(ref.Text)
		c.element = ref
		c.schema(ref, "")
		if start != nil {
			if next := start.child("connector"); next == nil || next.field("targetReference") != target {
				c.invalid(ref, "conflicting start "+target)
			}
			return true
		}
		// Preserve the source position of the reference for connector diagnostics.
		link := &xmlOption{XMLName: xml.Name{Local: "targetReference"}, Text: target, order: ref.order}
		ref.XMLName.Local, ref.Text = "start", ""
		ref.Children = []*xmlOption{{XMLName: xml.Name{Local: "connector"}, Children: []*xmlOption{link}, order: ref.order}}
		start = ref
		return false
	})
}

func (c *compiler) processRef(ref string, inFormula bool) string {
	base, _, _ := strings.Cut(ref, ".")
	current, prior := c.recordVariable, c.priorVariable
	key := base
	if inFormula {
		key, current, prior = strings.ToLower(base), strings.ToLower(current), strings.ToLower(prior)
	}
	switch {
	case key != "" && key == current:
		return "$Record" + ref[len(base):]
	case key != "" && key == prior:
		return "$Record__Prior" + ref[len(base):]
	}
	return ref
}

func (c *compiler) sourceRef(ref string) string {
	base, _, _ := strings.Cut(ref, ".")
	switch {
	case base == "$Record" && c.recordVariable != "":
		return c.recordVariable + ref[len(base):]
	case base == "$Record__Prior" && c.priorVariable != "":
		return c.priorVariable + ref[len(base):]
	}
	return ref
}

func (c *compiler) rewriteProcessReferences(e *xmlOption) {
	switch e.XMLName.Local {
	case "leftValueReference", "elementReference", "assignToReference", "inputReference", "outputReference", "collectionReference", "assignNextValueToReference", "assignRecordIdToReference":
		e.Text = c.processRef(strings.TrimSpace(e.Text), false)
	case "text", "stringValue", "interviewLabel":
		e.Text = c.processMergeFields(e.Text)
	}
	for _, ch := range e.Children {
		c.rewriteProcessReferences(ch)
	}
}

// String operands expand merge fields at run time, so keep the rewritten text.
func (c *compiler) processMergeFields(s string) string {
	if !strings.Contains(s, "{!") {
		return s
	}
	var b strings.Builder
	for {
		before, tail, found := strings.Cut(s, "{!")
		ref, after, closed := strings.Cut(tail, "}")
		if !found || !closed {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(before)
		b.WriteString("{!")
		name := strings.TrimSpace(ref)
		if mapped := c.processRef(name, false); mapped != name {
			ref = mapped
		}
		b.WriteString(ref)
		b.WriteByte('}')
		s = after
	}
}

// Bind formula merge tokens case-insensitively, as the formula checker does.
// The caller continues with catalog checks when a snapshot is available.
func (c *compiler) processFormula(e *xmlOption, f *FormulaRef) bool {
	source, usesPrior, problem := formula.RewriteFlowReferences(e.Text, func(ref string) string {
		ref = c.processRef(ref, true)
		if c.snap == nil {
			ref = c.formulaName(ref)
			f.Refs = append(f.Refs, ref)
			c.reference(e, ref, false)
		}
		return ref
	})
	if problem != nil {
		c.reason(e, CodeUnsupportedOption, problem.Message)
		return false
	}
	if c.snap == nil && usesPrior {
		c.reference(e, "$Record__Prior", false)
	}
	f.Source = source
	return c.snap != nil
}

// formulaName gives a formula reference the declared spelling of its resource.
func (c *compiler) formulaName(ref string) string {
	base, path, _ := strings.Cut(ref, ".")
	if strings.EqualFold(base, "$Flow") {
		for name := range globals {
			if strings.EqualFold(name, path) {
				return "$Flow." + name
			}
		}
		return ref
	}
	if c.names[base] != "" {
		return ref
	}
	for _, names := range []iter.Seq[string]{maps.Keys(c.names), maps.Keys(c.g.Resources)} {
		for name := range names {
			if strings.EqualFold(name, base) {
				return name + ref[len(base):]
			}
		}
	}
	return ref
}

func (c *compiler) checkProcessElement(e *xmlOption) bool {
	k := e.XMLName.Local
	switch k {
	case "start":
		c.schema(e, "connector")
		c.g.Start = c.connector(e, "connector")
		if e.child("connector") == nil {
			c.invalid(e, "start connector")
		}
		return true
	case "waits":
		if c.g.ProcessType != "Workflow" {
			c.unsupported(e, "waits in an InvocableProcess")
		} else if !Supports(k) {
			c.unsupported(e, k)
		}
		// Events depend on fully compiled resources and decisions.
		return true
	case "recordDeletes", "subflows", "customErrors":
		c.unsupported(e, k)
		return true
	case "actionCalls":
		if e.field("actionType") == "emailAlert" {
			c.reason(e, CodeUnsupportedOption, "Email alerts require email templates")
			return true
		}
	}
	if !Supports(k) {
		c.unsupported(e, k)
		return true
	}
	return false
}
