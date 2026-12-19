package metadeploy

import (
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
	if c.Type == "CustomLabels" && len(m["CustomLabel"]) > 0 {
		return true
	}
	if c.Type == "MatchingRule" || c.Type == "MatchingRules" {
		// A matching rule is named Object.Rule and lives in its object's file.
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
