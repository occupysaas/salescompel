package metadeploy

import (
	"fmt"
	"salescompel/internal/mdapi"
	"strings"
)

type members map[string]map[string]bool

func manifestMembers(p mdapi.Package) members {
	set := members{}
	for _, t := range p.Types {
		if set[t.Name] == nil {
			set[t.Name] = map[string]bool{}
		}
		for _, name := range t.Members {
			set[t.Name][name] = true
		}
	}
	return set
}
func (m members) includes(c mdapi.Component) bool {
	names := m[c.Type]
	if names["*"] || names[c.FullName] {
		return true
	}
	if c.Type == "Workflow" {
		for kind := range workflowTags {
			for name := range m[kind] {
				if name == "*" || strings.HasPrefix(name, c.FullName+".") {
					return true
				}
			}
		}
	}
	if c.Type == "CustomLabels" && len(m["CustomLabel"]) > 0 {
		return true
	}
	if c.Type == "Territory2" || c.Type == "Territory2Rule" {
		// Model.* names every territory or rule of the model.
		model, _, _ := strings.Cut(c.FullName, ".")
		return names[model+".*"]
	}
	// A folder may be listed beside its templates (D79-10).
	if (c.Type == "EmailFolder" || c.Type == "EmailTemplateFolder") && m["EmailTemplate"][c.FullName] {
		return true
	}
	if c.Type == "MatchingRule" || c.Type == "MatchingRules" {
		for _, kind := range []string{"MatchingRule", "MatchingRules"} {
			for name := range m[kind] {
				if object, _, _ := strings.Cut(name, "."); name == "*" || object == c.FullName {
					return true
				}
			}
		}
	}
	if c.Parent != "" {
		objects := m["CustomObject"]
		return objects["*"] || objects[c.Parent] || names[c.Parent+".*"]
	}
	return false
}
func (m members) includesFile(msg mdapi.DeployMessage) bool {
	parent := ""
	if msg.ComponentType == "ValidationRule" {
		parent, _, _ = strings.Cut(msg.FullName, ".")
	}
	if m.includes(mdapi.Component{Type: msg.ComponentType, FullName: msg.FullName, Parent: parent}) {
		return true
	}
	if msg.ComponentType == "CustomObject" {
		for _, typ := range []string{"CustomField", "RecordType", "ValidationRule"} {
			for name := range m[typ] {
				if name == "*" || strings.HasPrefix(name, msg.FullName+".") {
					return true
				}
			}
		}
	}
	return false
}

// These Workflow elements travel with the object but have no independently
// addressable Metadata API child type.
func unavailableWorkflowChild(kind string) bool {
	switch kind {
	case "WorkflowFlowAction", "WorkflowFlowAutomation", "WorkflowKnowledgePublish", "WorkflowSend":
		return true
	}
	return false
}

func unavailableType(kind string) string {
	return fmt.Sprintf("Entity type '%s' is not available in this organization", kind)
}
