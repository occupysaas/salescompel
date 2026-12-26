package mdapi

import (
	"bytes"
	"fmt"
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
	"workflows":          {"workflow", "Workflow"},
	"approvalProcesses":  {"approvalProcess", "ApprovalProcess"},
	"objects":            {"object", "CustomObject"},
	"labels":             {"labels", "CustomLabels"},
	"layouts":            {"layout", "Layout"},
	"profiles":           {"profile", "Profile"},
	"permissionsets":     {"permissionset", "PermissionSet"},
	"objectTranslations": {"objectTranslation", "CustomObjectTranslation"},
	"translations":       {"translation", "Translations"},
	"territory2Types":    {"territory2Type", "Territory2Type"},
}

// territorySuffixes are the files under territory2Models/<Model>/ (Plan 82).
var territorySuffixes = map[string]string{".territory2Model": "Territory2Model", ".territory2": "Territory2", ".territory2Rule": "Territory2Rule"}

// territoryComponent names a file under territory2Models as the Metadata API
// does: the model by its folder, a territory or a rule as Model.Name. ok is
// false for a file that is not in its documented place.
func territoryComponent(rest string) (kind, fullName string, ok bool) {
	parts := strings.Split(rest, "/")
	ext := path.Ext(parts[len(parts)-1])
	name := strings.TrimSuffix(parts[len(parts)-1], ext)
	kind = territorySuffixes[ext]
	switch {
	case kind == "Territory2Model" && len(parts) == 2 && name == parts[0]:
		return kind, name, true
	case kind == "Territory2" && len(parts) == 3 && parts[1] == "territories", kind == "Territory2Rule" && len(parts) == 3 && parts[1] == "rules":
		return kind, parts[0] + "." + name, true
	}
	return "", "", false
}

func Split(a *Archive) ([]Component, []DeployMessage) {
	return split(a, maxMetadataElements, 2_000_000)
}

func split(a *Archive, perFile, remaining int) ([]Component, []DeployMessage) {
	names := slices.Sorted(maps.Keys(a.Files))
	// email/ holds content files that are not XML (D79-10).
	out, msgs, fatal := splitEmail(a, names, perFile, &remaining)
	if fatal != nil {
		return nil, fatal
	}
	for _, file := range names {
		dir, base, ok := strings.Cut(file, "/")
		if !ok || dir == emailDir {
			continue
		}
		ext := path.Ext(base)
		name := strings.TrimSuffix(base, ext)
		d, known := directories[dir]
		kind := d.kind
		if dir == "territory2Models" {
			if k, full, ok := territoryComponent(base); ok {
				kind, name, known = k, full, true
				d.suffix = strings.TrimPrefix(ext, ".")
			}
		}
		if known && ext != "."+d.suffix {
			msgs = append(msgs, DeployMessage{FileName: file, FullName: name, ComponentType: kind, ProblemType: "Error", Problem: fmt.Sprintf("Expected suffix .%s for files in %s", d.suffix, dir)})
			continue
		}
		budget := min(perFile, remaining)
		left := budget
		n, e := parseXML(a.Files[file], 5<<20, &left, nil)
		remaining -= budget - left
		if p, ok := e.(*ParseError); ok && p.Msg == tooManyElements {
			return nil, []DeployMessage{{FileName: file, FullName: name, ComponentType: kind, LineNumber: p.Line, ColumnNumber: p.Column, ProblemType: "Error", Problem: (&InvalidPackageError{Reason: tooManyElements}).Error()}}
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
			msgs = append(msgs, DeployMessage{FileName: file, FullName: name, ComponentType: kind, LineNumber: p.Line, ColumnNumber: p.Column, Problem: "Error parsing file: " + ParseProblem(file, kind, a.Files[file], p.Msg), ProblemType: "Error"})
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
			case c.Name == "validationRules":
				childType = "ValidationRule"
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

// credentialParseProblem replaces the decoder's text for a credential file,
// which may quote a secret (Plan 104).
const credentialParseProblem = "the file is not well-formed XML"

// ParseProblem is the problem text for a file of type kind that the XML
// decoder refused with msg. The decoder's text can quote the file's content
// (a raw "&" in a password reads "invalid character entity &..."), so a file
// that is or may be a credential (credentialFile) gets a fixed text.
func ParseProblem(file, kind string, data []byte, msg string) string {
	if credentialFile(file, kind, data) {
		return credentialParseProblem
	}
	return msg
}

// credentialFile reports a file that is or may be a Named or External
// Credential: by its type, its path (CredentialPath) or its bytes naming
// either type in any case, as a credential may be sent at any path.
func credentialFile(file, kind string, data []byte) bool {
	if kind == "NamedCredential" || kind == "ExternalCredential" || CredentialPath(file) {
		return true
	}
	lower := bytes.ToLower(data)
	return bytes.Contains(lower, []byte("namedcredential")) || bytes.Contains(lower, []byte("externalcredential"))
}

// CredentialPath reports a zip path with a namedCredentials or
// externalCredentials folder at any depth, or a .namedCredential or
// .externalCredential suffix, in any case.
func CredentialPath(name string) bool {
	parts := strings.Split(strings.ToLower(strings.ReplaceAll(name, "\\", "/")), "/")
	if slices.ContainsFunc(parts[:len(parts)-1], func(dir string) bool { return dir == "namedcredentials" || dir == "externalcredentials" }) {
		return true
	}
	last := parts[len(parts)-1]
	return strings.HasSuffix(last, ".namedcredential") || strings.HasSuffix(last, ".externalcredential")
}

// DirectoryType returns the metadata type of a folder Split resolves without
// the manifest.
func DirectoryType(dir string) (string, bool) {
	d, ok := directories[dir]
	return d.kind, ok
}
