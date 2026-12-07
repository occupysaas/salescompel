package mdapi

import (
	"maps"
	"path"
	"slices"
	"strings"
)

type Component struct {
	Type, FullName, FileName, Parent string
	Node                             *Node
}

var directories = map[string]struct{ suffix, kind string }{
	"objects":            {"object", "CustomObject"},
	"layouts":            {"layout", "Layout"},
	"profiles":           {"profile", "Profile"},
	"permissionsets":     {"permissionset", "PermissionSet"},
	"objectTranslations": {"objectTranslation", "CustomObjectTranslation"},
	"translations":       {"translation", "Translations"},
}

func Split(a *Archive) ([]Component, []DeployMessage) {
	var out []Component
	var msgs []DeployMessage
	for _, file := range slices.Sorted(maps.Keys(a.Files)) {
		dir, base, ok := strings.Cut(file, "/")
		if !ok {
			continue
		}
		ext := path.Ext(base)
		name := strings.TrimSuffix(base, ext)
		d, known := directories[dir]
		kind := d.kind
		n, e := ParseTree(file, a.Files[file])
		if known && ext != "."+d.suffix {
			continue
		}
		if !known {
			for _, t := range a.Manifest.Types {
				if (n != nil && t.Name == n.Name) || strings.EqualFold(t.Name, strings.TrimPrefix(ext, ".")) {
					kind = t.Name
					break
				}
			}
			if kind == "" {
				for _, t := range a.Manifest.Types {
					if slices.Contains(t.Members, name) {
						kind = t.Name
						break
					}
				}
			}
		}
		if e != nil {
			p := e.(*ParseError)
			msgs = append(msgs, DeployMessage{FileName: file, FullName: name, ComponentType: kind, LineNumber: p.Line, ColumnNumber: p.Column, Problem: "Error parsing file: " + p.Msg, ProblemType: "Error"})
			continue
		}
		if kind == "" {
			continue
		}
		out = append(out, Component{Type: kind, FullName: name, FileName: file, Node: n})
		if kind != "CustomObject" {
			continue
		}
		children := n.Children
		n.Children = nil
		for _, c := range children {
			childName := c.Value("fullName")
			childType := ""
			switch {
			case c.Name == "fields" && strings.HasSuffix(childName, "__c"):
				childType = "CustomField"
			case c.Name == "recordTypes":
				childType = "RecordType"
			default:
				n.Children = append(n.Children, c)
				continue
			}
			out = append(out, Component{childType, name + "." + childName, file, name, c})
		}
	}
	return out, msgs
}
