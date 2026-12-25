package dryrun

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"salescompel/internal/emailtemplate"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadeploy"
)

// SplitCode takes email templates out of the ZIP before the deploy check
// runs, so the dry run refuses here what the Metadata API deploy refuses
// (Plan 79, D79-10), with the deploy's message. Only the bundle is read: a
// folder stored in the target but absent from the bundle is not seen, and
// neither is a template of the same name stored in another folder.

// emailUnfiled is the public folder, which has no folder file (D79-09).
const emailUnfiled = "unfiled$public"

// emailAPIVersion is the apiVersion the deploy accepts.
var emailAPIVersion = regexp.MustCompile(`^[0-9]{1,4}(\.[0-9]{1,4})?$`)

// refusedEmailTemplate is the Name of the Node that SplitCode gives an email
// template the deploy refuses. The Node's Text is the deploy's message, Line
// and Col its position. An XML element name holds no space, so no parsed
// file yields this Node.
const refusedEmailTemplate = "refused EmailTemplate"

// lowerASCII lower-cases ASCII letters only, as the deploy compares folder
// and template names.
func lowerASCII(s string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + ('a' - 'A')
		}
		return r
	}, s)
}

// emailFolders returns the bundle's folders that the deploy accepts, keyed
// by lowerASCII name: each email/<F>-meta.xml, email/<F>.emailFolder-meta.xml
// or email/<F>.emailTemplateFolder-meta.xml file that is no half of a
// template pair (used). The deploy checks a Lightning folder
// (EmailTemplateFolder) as it checks an EmailFolder (name, unfiled$public,
// accessType, publicFolderAccess), so either counts only when
// emailFolderAccepted accepts it.
func emailFolders(names []string, files map[string][]byte, used map[string]bool) map[string]bool {
	folders := map[string]bool{}
	for _, name := range names {
		rel, ok := strings.CutPrefix(name, "email/")
		if !ok || used[name] || strings.Contains(rel, "/") || !strings.HasSuffix(rel, "-meta.xml") {
			continue
		}
		full := strings.TrimSuffix(rel, "-meta.xml")
		full = strings.TrimSuffix(full, ".emailFolder")
		full = strings.TrimSuffix(full, ".emailTemplateFolder")
		if _, err := mdapi.ParseTree(name, files[name]); err != nil {
			continue
		}
		// ParseFolder fails on any root but EmailFolder and EmailTemplateFolder.
		f, _, err := emailtemplate.ParseFolder(files[name])
		if err == nil && emailFolderAccepted(full, f) {
			folders[lowerASCII(full)] = true
		}
	}
	return folders
}

// emailFolderAccepted reports whether the deploy accepts a folder file, an
// EmailFolder or an EmailTemplateFolder: the deploy checks both alike.
func emailFolderAccepted(full string, f emailtemplate.Folder) bool {
	if lowerASCII(full) == emailUnfiled || strings.TrimSpace(f.Name) == "" || utf8.RuneCountInString(f.Name) > 80 {
		return false
	}
	switch f.AccessType {
	case "", "Public", "PublicInternal", "Shared", "Hidden":
	default:
		return false
	}
	switch f.PublicFolderAccess {
	case "", "ReadOnly", "ReadWrite":
	default:
		return false
	}
	return true
}

// refuseEmailTemplate gives c the refused Node when the deploy refuses the
// pair p. taken maps the lowerASCII name of each template accepted so far, in
// the deploy's order, to its lowerASCII folder.
func refuseEmailTemplate(c mdapi.Component, p mdapi.ContentPair, files map[string][]byte, folders map[string]bool, taken map[string]string) mdapi.Component {
	problem, line, col := emailTemplateProblem(p, files, folders, taken)
	if problem == "" {
		return c
	}
	c.Type = "EmailTemplate"
	c.Node = &mdapi.Node{Name: refusedEmailTemplate, Text: problem, Line: line, Col: col}
	return c
}

// emailTemplateProblem is the deploy's message for a template pair it
// refuses, in the order the deploy checks, or "".
func emailTemplateProblem(p mdapi.ContentPair, files map[string][]byte, folders map[string]bool, taken map[string]string) (problem string, line, col int) {
	switch strings.Count(p.FullName, "/") {
	case 0:
		return "An email template must be inside a folder.", 0, 0
	case 1:
	default:
		return "Nested email folders aren't supported.", 0, 0
	}
	raw := files[p.Meta]
	if _, err := mdapi.ParseTree(p.Meta, raw); err != nil {
		pe := &mdapi.ParseError{Line: 1, Column: 1, Msg: err.Error()}
		errors.As(err, &pe)
		return "Error parsing file: " + mdapi.ParseProblem(p.Meta, "EmailTemplate", raw, pe.Msg), pe.Line, pe.Column
	}
	folder, name, _ := strings.Cut(p.FullName, "/")
	if folder == "" || name == "" {
		return "Invalid email template name: " + p.FullName, 0, 0
	}
	m, err := emailtemplate.ParseMeta(raw)
	if err != nil {
		return "Invalid EmailTemplate: " + err.Error(), 0, 0
	}
	if problem := emailTemplateFields(name, m, files[p.Content]); problem != "" {
		return problem, 0, 0
	}
	key := lowerASCII(folder)
	if key != emailUnfiled && !folders[key] {
		return "Cannot find folder: " + folder, 0, 0
	}
	if t, ok := taken[lowerASCII(name)]; ok && t != key {
		return fmt.Sprintf("An email template named %s already exists.", name), 0, 0
	}
	taken[lowerASCII(name)] = key
	return "", 0, 0
}

// emailTemplateFields refuses what the deploy's columns can't hold.
func emailTemplateFields(name string, m emailtemplate.Meta, content []byte) string {
	switch {
	case utf8.RuneCountInString(name) > 80:
		return "The email template name " + name + " is longer than 80 characters."
	case strings.TrimSpace(m.Name) == "" || utf8.RuneCountInString(m.Name) > 80:
		return "In field: name - an email template needs a name of at most 80 characters."
	case utf8.RuneCountInString(m.Subject) > 1000:
		return "In field: subject - at most 1000 characters."
	case utf8.RuneCountInString(m.Description) > 4000:
		return "In field: description - at most 4000 characters."
	case m.APIVersion != "" && !emailAPIVersion.MatchString(m.APIVersion):
		return "In field: apiVersion - not a version number: " + m.APIVersion
	case !utf8.Valid(content) || bytes.IndexByte(content, 0) >= 0:
		return "The content file of an email template must be UTF-8 text."
	}
	return ""
}

// codeChecked is the Checked of a code component: failed with the deploy's
// message for a refused email template, stored otherwise.
func codeChecked(c mdapi.Component) metadeploy.Checked {
	if c.Node == nil || c.Node.Name != refusedEmailTemplate {
		return metadeploy.Checked{Component: c, Outcome: metadeploy.OutcomeStored}
	}
	m := mdapi.DeployMessage{FileName: c.FileName, FullName: c.FullName, ComponentType: c.Type, ProblemType: "Error", Problem: c.Node.Text, LineNumber: c.Node.Line, ColumnNumber: c.Node.Col}
	c.Node = nil
	return metadeploy.Checked{Component: c, Outcome: metadeploy.OutcomeFailed, Messages: []mdapi.DeployMessage{m}}
}
