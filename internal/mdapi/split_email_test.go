package mdapi

import (
	"strings"
	"testing"
)

// TestSplitEmailPairs: email/ files pair by content and -meta.xml file, a
// folder file is read under both names, and half pairs, templates outside a
// folder and nested folders fail on the file present. Other folders split as
// before.
func TestSplitEmailPairs(t *testing.T) {
	meta := []byte(`<EmailTemplate xmlns="http://soap.sforce.com/2006/04/metadata"><name>Note</name><type>text</type></EmailTemplate>`)
	folder := []byte(`<EmailFolder xmlns="http://soap.sforce.com/2006/04/metadata"><accessType>Public</accessType><name>Notes</name></EmailFolder>`)
	cards := []byte(`<EmailTemplateFolder><accessType>Public</accessType><name>Cards</name></EmailTemplateFolder>`)
	a := &Archive{Files: map[string][]byte{
		"email/Notes-meta.xml":                      folder,
		"email/Other.emailFolder-meta.xml":          folder,
		"email/Cards-meta.xml":                      cards,
		"email/Notes/Plain.email":                   []byte("Plain words & a <bracket, not XML."),
		"email/Notes/Plain.email-meta.xml":          meta,
		"email/unfiled$public/Loose.email":          []byte("A loose note."),
		"email/unfiled$public/Loose.email-meta.xml": meta,
		"email/Notes/NoMeta.email":                  []byte("No meta file."),
		"email/Notes/NoContent.email-meta.xml":      meta,
		"email/Notes/Deep/Nested.email":             []byte("Too deep."),
		"email/Notes/Deep/Nested.email-meta.xml":    meta,
		"email/Notes/Broken.email":                  []byte("Broken meta."),
		"email/Notes/Broken.email-meta.xml":         []byte("<EmailTemplate><name>x</EmailTemplate>"),
		"email/Top.email":                           []byte("No folder."),
		"email/Bad-meta.xml":                        meta,
		"layouts/Account-Account Layout.layout":     []byte("<Layout/>"),
	}}
	cs, ms := Split(a)
	wantComponents := map[string]string{
		"EmailFolder/Notes":                  "email/Notes-meta.xml",
		"EmailFolder/Other":                  "email/Other.emailFolder-meta.xml",
		"EmailTemplateFolder/Cards":          "email/Cards-meta.xml",
		"EmailTemplate/Notes/Plain":          "email/Notes/Plain.email",
		"EmailTemplate/unfiled$public/Loose": "email/unfiled$public/Loose.email",
		"Layout/Account-Account Layout":      "layouts/Account-Account Layout.layout",
	}
	if len(cs) != len(wantComponents) {
		t.Fatalf("components %+v, messages %+v", cs, ms)
	}
	for _, c := range cs {
		key := c.Type + "/" + c.FullName
		if wantComponents[key] != c.FileName || c.Parent != "" || c.Node == nil {
			t.Fatalf("component %s: %+v", key, c)
		}
		if c.Type == "EmailTemplate" && c.Node.Name != "EmailTemplate" {
			t.Fatalf("%s: node %s, want the parsed -meta.xml file", key, c.Node.Name)
		}
	}
	type want struct{ kind, full, problem string }
	wantMessages := map[string]want{
		"email/Notes/NoMeta.email":             {"EmailTemplate", "Notes/NoMeta", "Missing email/Notes/NoMeta.email-meta.xml:"},
		"email/Notes/NoContent.email-meta.xml": {"EmailTemplate", "Notes/NoContent", "Missing email/Notes/NoContent.email:"},
		"email/Notes/Deep/Nested.email":        {"EmailTemplate", "Notes/Deep/Nested", nestedEmailFolders},
		"email/Notes/Broken.email-meta.xml":    {"EmailTemplate", "Notes/Broken", "Error parsing file: "},
		"email/Top.email":                      {"EmailTemplate", "Top", emailNoFolder},
		"email/Bad-meta.xml":                   {"EmailFolder", "Bad", emailFolderRoot},
	}
	if len(ms) != len(wantMessages) {
		t.Fatalf("messages %+v", ms)
	}
	for _, m := range ms {
		w, ok := wantMessages[m.FileName]
		if !ok || m.ComponentType != w.kind || m.FullName != w.full || m.ProblemType != "Error" || !strings.HasPrefix(m.Problem, w.problem) {
			t.Fatalf("message %+v, want %+v", m, w)
		}
	}
}

// TestSplitEmailTemplateFolderFailureType: a folder file named
// <F>.emailTemplateFolder-meta.xml splits as an EmailTemplateFolder, and a
// failure on it carries that type, so a manifest that lists the folder under
// EmailTemplateFolder reports the failure.
func TestSplitEmailTemplateFolderFailureType(t *testing.T) {
	a := &Archive{Files: map[string][]byte{
		"email/Promo.emailTemplateFolder-meta.xml":  []byte(`<EmailTemplateFolder xmlns="http://soap.sforce.com/2006/04/metadata"><name>Promo</name></EmailTemplateFolder>`),
		"email/Broken.emailTemplateFolder-meta.xml": []byte(`<EmailTemplateFolder><name>x</EmailTemplateFolder>`),
		"email/Wrong.emailTemplateFolder-meta.xml":  []byte(`<EmailTemplate><name>x</name></EmailTemplate>`),
		"email/Classic.emailFolder-meta.xml":        []byte(`<EmailTemplate><name>x</name></EmailTemplate>`),
	}}
	cs, ms := Split(a)
	if len(cs) != 1 || cs[0].Type != "EmailTemplateFolder" || cs[0].FullName != "Promo" || cs[0].FileName != "email/Promo.emailTemplateFolder-meta.xml" {
		t.Fatalf("components %+v", cs)
	}
	type want struct{ kind, full, problem string }
	wantMessages := map[string]want{
		"email/Broken.emailTemplateFolder-meta.xml": {"EmailTemplateFolder", "Broken", "Error parsing file: "},
		"email/Wrong.emailTemplateFolder-meta.xml":  {"EmailTemplateFolder", "Wrong", emailFolderRoot},
		"email/Classic.emailFolder-meta.xml":        {"EmailFolder", "Classic", emailFolderRoot},
	}
	if len(ms) != len(wantMessages) {
		t.Fatalf("messages %+v", ms)
	}
	for _, m := range ms {
		w, ok := wantMessages[m.FileName]
		if !ok || m.ComponentType != w.kind || m.FullName != w.full || m.ProblemType != "Error" || !strings.HasPrefix(m.Problem, w.problem) {
			t.Fatalf("message %+v, want %+v", m, w)
		}
	}
}
