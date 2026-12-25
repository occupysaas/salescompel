package mdapi

import (
	"fmt"
	"path"
	"strings"
)

// emailDir is the folder of email templates and their folders (Plan 79).
const emailDir = "email"

const (
	nestedEmailFolders = "Nested email folders aren't supported."
	emailNoFolder      = "An email template must be inside a folder."
	emailFolderRoot    = "Expected an EmailFolder or EmailTemplateFolder file."
)

// splitEmail turns the files below email/ into components, before Split parses
// the other folders as XML (D79-10):
//   - email/<F>/<T>.<ext> with email/<F>/<T>.<ext>-meta.xml is one EmailTemplate
//     F/T. FileName is the content file; Node is the parsed -meta.xml file.
//     The content file is never parsed: a text template is not XML.
//   - email/<F>-meta.xml, email/<F>.emailFolder-meta.xml and
//     email/<F>.emailTemplateFolder-meta.xml are the folder F. The type is
//     the root element (EmailFolder or EmailTemplateFolder) and FileName the
//     path as deployed; a failure on the file takes the type its name gives.
//
// Half a pair, a template outside a folder and a nested folder are a failure
// message on the file present. names is the sorted list of every file in a;
// the parses share the element budgets of split. fatal is the package-level
// failure for too many elements.
func splitEmail(a *Archive, names []string, perFile int, remaining *int) (out []Component, msgs []DeployMessage, fatal []DeployMessage) {
	var files []string
	for _, name := range names {
		if strings.HasPrefix(name, emailDir+"/") {
			files = append(files, name)
		}
	}
	pairs, used := ContentPairs(files, a.Files, map[string]string{emailDir: "EmailTemplate"})
	for _, p := range pairs {
		switch strings.Count(p.FullName, "/") {
		case 0:
			msgs = append(msgs, emailProblem(p.Content, p.FullName, "EmailTemplate", emailNoFolder))
			continue
		case 1:
		default:
			msgs = append(msgs, emailProblem(p.Content, p.FullName, "EmailTemplate", nestedEmailFolders))
			continue
		}
		n, msg, stop := emailParse(p.Meta, p.FullName, "EmailTemplate", a.Files[p.Meta], perFile, remaining)
		if stop != nil {
			return nil, nil, stop
		}
		if msg != nil {
			msgs = append(msgs, *msg)
			continue
		}
		out = append(out, Component{Type: "EmailTemplate", FullName: p.FullName, FileName: p.Content, Node: n})
	}
	for _, file := range files {
		if used[file] {
			continue
		}
		rel := strings.TrimPrefix(file, emailDir+"/")
		if !strings.Contains(rel, "/") && strings.HasSuffix(rel, "-meta.xml") {
			full := strings.TrimSuffix(rel, "-meta.xml")
			// A failure names the type the file name gives, so a manifest
			// that lists the folder under that type reports it.
			kind := "EmailFolder"
			if strings.HasSuffix(full, ".emailTemplateFolder") {
				kind = "EmailTemplateFolder"
			}
			full = strings.TrimSuffix(full, ".emailFolder")
			full = strings.TrimSuffix(full, ".emailTemplateFolder")
			n, msg, stop := emailParse(file, full, kind, a.Files[file], perFile, remaining)
			if stop != nil {
				return nil, nil, stop
			}
			switch {
			case msg != nil:
				msgs = append(msgs, *msg)
			case n.Name != "EmailFolder" && n.Name != "EmailTemplateFolder":
				msgs = append(msgs, emailProblem(file, full, kind, emailFolderRoot))
			default:
				out = append(out, Component{Type: n.Name, FullName: full, FileName: file, Node: n})
			}
			continue
		}
		full := strings.TrimSuffix(rel, "-meta.xml")
		full = strings.TrimSuffix(full, path.Ext(full))
		problem := nestedEmailFolders
		switch strings.Count(full, "/") {
		case 0:
			problem = emailNoFolder
		case 1:
			other := file + "-meta.xml"
			if strings.HasSuffix(file, "-meta.xml") {
				other = strings.TrimSuffix(file, "-meta.xml")
			}
			problem = fmt.Sprintf("Missing %s: an email template needs its content file and its -meta.xml file.", other)
		}
		msgs = append(msgs, emailProblem(file, full, "EmailTemplate", problem))
	}
	return out, msgs, nil
}

func emailProblem(file, full, kind, problem string) DeployMessage {
	return DeployMessage{FileName: file, FullName: full, ComponentType: kind, ProblemType: "Error", Problem: problem}
}

// emailParse parses one -meta.xml file within split's element budgets. A
// parse error is a failure message on the file; too many elements make the
// whole package invalid (stop).
func emailParse(file, full, kind string, data []byte, perFile int, remaining *int) (n *Node, msg *DeployMessage, stop []DeployMessage) {
	budget := min(perFile, *remaining)
	left := budget
	n, e := parseXML(data, 5<<20, &left, nil)
	*remaining -= budget - left
	if e == nil {
		return n, nil, nil
	}
	p, ok := e.(*ParseError)
	if !ok {
		p = &ParseError{Line: 1, Column: 1, Msg: e.Error()}
	}
	if p.Msg == tooManyElements {
		return nil, nil, []DeployMessage{{FileName: file, FullName: full, ComponentType: kind, LineNumber: p.Line, ColumnNumber: p.Column, ProblemType: "Error", Problem: (&InvalidPackageError{Reason: tooManyElements}).Error()}}
	}
	m := emailProblem(file, full, kind, "Error parsing file: "+ParseProblem(file, kind, data, p.Msg))
	m.LineNumber, m.ColumnNumber = p.Line, p.Column
	return nil, &m, nil
}
