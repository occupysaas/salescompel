package dryrun

import (
	"fmt"
	"strings"
	"testing"

	"salescompel/internal/metadeploy"
)

// emailTemplateItem runs SplitCode on files plus a Public folder Docs and
// returns the item of the EmailTemplate full.
func emailTemplateItem(t *testing.T, files map[string]string, full string) Item {
	t.Helper()
	all := map[string]string{
		"package.xml":         pkgXML,
		"email/Docs-meta.xml": "<EmailFolder><accessType>Public</accessType><name>Docs</name></EmailFolder>",
	}
	for name, body := range files {
		all[name] = body
	}
	_, code, err := SplitCode(zipOf(t, all))
	if err != nil {
		t.Fatal(err)
	}
	v := ClassifyMetadata(metadeploy.CheckResult{Components: []metadeploy.Checked{}}, code, "", nil)
	for _, it := range v.Items {
		if it.Type == "EmailTemplate" && it.Name == full {
			return it
		}
	}
	t.Fatalf("no EmailTemplate %s in %+v", full, v.Items)
	return Item{}
}

// textTemplate is a valid text template's -meta.xml file with extra elements.
func textTemplate(extra string) string {
	return "<EmailTemplate><name>T</name><type>text</type>" + extra + "</EmailTemplate>"
}

// Each template here is one the Metadata API deploy refuses: the dry run
// reports it as metadata-invalid with the deploy's message.
func TestDryRunEmailTemplateRefused(t *testing.T) {
	long := strings.Repeat("n", 81)
	tests := []struct {
		name, full, want string
		files            map[string]string
	}{
		{"no type", "Docs/T", "Invalid EmailTemplate: email template type is required",
			map[string]string{"email/Docs/T.email": "x", "email/Docs/T.email-meta.xml": "<EmailTemplate><available>true</available><name>T</name></EmailTemplate>"}},
		{"unknown type", "Docs/T", `Invalid EmailTemplate: unknown email template type "rich"`,
			map[string]string{"email/Docs/T.email": "x", "email/Docs/T.email-meta.xml": "<EmailTemplate><name>T</name><type>rich</type></EmailTemplate>"}},
		{"unknown uiType", "Docs/T", `Invalid EmailTemplate: unknown email template uiType "Other"`,
			map[string]string{"email/Docs/T.email": "x", "email/Docs/T.email-meta.xml": textTemplate("<uiType>Other</uiType>")}},
		{"root not EmailTemplate", "Docs/T", "Invalid EmailTemplate: root element is Document, not EmailTemplate",
			map[string]string{"email/Docs/T.email": "x", "email/Docs/T.email-meta.xml": "<Document><name>T</name><type>text</type></Document>"}},
		{"folder in neither bundle nor unfiled", "Other/T", "Cannot find folder: Other",
			map[string]string{"email/Other/T.email": "x", "email/Other/T.email-meta.xml": textTemplate("")}},
		{"folder file the deploy refuses", "Bad/T", "Cannot find folder: Bad",
			map[string]string{"email/Bad-meta.xml": "<EmailFolder><accessType>Everyone</accessType><name>Bad</name></EmailFolder>", "email/Bad/T.email": "x", "email/Bad/T.email-meta.xml": textTemplate("")}},
		{"folder file without name", "Bad/T", "Cannot find folder: Bad",
			map[string]string{"email/Bad-meta.xml": "<EmailFolder><accessType>Public</accessType></EmailFolder>", "email/Bad/T.email": "x", "email/Bad/T.email-meta.xml": textTemplate("")}},
		{"name used in another folder", "Other/same", "An email template named same already exists.",
			map[string]string{"email/Other-meta.xml": "<EmailFolder><accessType>Public</accessType><name>Other</name></EmailFolder>",
				"email/Docs/Same.email": "x", "email/Docs/Same.email-meta.xml": textTemplate(""),
				"email/Other/same.email": "x", "email/Other/same.email-meta.xml": textTemplate("")}},
		{"name used in unfiled", "unfiled$public/T", "An email template named T already exists.",
			map[string]string{"email/Docs/T.email": "x", "email/Docs/T.email-meta.xml": textTemplate(""),
				"email/unfiled$public/T.email": "x", "email/unfiled$public/T.email-meta.xml": textTemplate("")}},
		{"blank name", "Docs/T", "In field: name - an email template needs a name of at most 80 characters.",
			map[string]string{"email/Docs/T.email": "x", "email/Docs/T.email-meta.xml": "<EmailTemplate><name> </name><type>text</type></EmailTemplate>"}},
		{"long developer name", "Docs/" + long, "The email template name " + long + " is longer than 80 characters.",
			map[string]string{"email/Docs/" + long + ".email": "x", "email/Docs/" + long + ".email-meta.xml": textTemplate("")}},
		{"long subject", "Docs/T", "In field: subject - at most 1000 characters.",
			map[string]string{"email/Docs/T.email": "x", "email/Docs/T.email-meta.xml": textTemplate("<subject>" + strings.Repeat("s", 1001) + "</subject>")}},
		{"long description", "Docs/T", "In field: description - at most 4000 characters.",
			map[string]string{"email/Docs/T.email": "x", "email/Docs/T.email-meta.xml": textTemplate("<description>" + strings.Repeat("d", 4001) + "</description>")}},
		{"apiVersion not a number", "Docs/T", "In field: apiVersion - not a version number: latest",
			map[string]string{"email/Docs/T.email": "x", "email/Docs/T.email-meta.xml": textTemplate("<apiVersion>latest</apiVersion>")}},
		{"content with NUL", "Docs/T", "The content file of an email template must be UTF-8 text.",
			map[string]string{"email/Docs/T.email": "a\x00b", "email/Docs/T.email-meta.xml": textTemplate("")}},
		{"content not UTF-8", "Docs/T", "The content file of an email template must be UTF-8 text.",
			map[string]string{"email/Docs/T.email": "a\xffb", "email/Docs/T.email-meta.xml": textTemplate("")}},
		{"outside a folder", "T", "An email template must be inside a folder.",
			map[string]string{"email/T.email": "x", "email/T.email-meta.xml": textTemplate("")}},
		{"nested folder", "Docs/Sub/T", "Nested email folders aren't supported.",
			map[string]string{"email/Docs/Sub/T.email": "x", "email/Docs/Sub/T.email-meta.xml": textTemplate("")}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			it := emailTemplateItem(t, tc.files, tc.full)
			if it.Classification != Unsupported || it.Severity != Blocker || it.Code != "metadata-refused" || it.Message != tc.want || it.Area != "metadata" || !strings.HasPrefix(it.Path, "email/") {
				t.Fatalf("item = %+v, want message %q", it, tc.want)
			}
		})
	}
}

// The deploy checks a Lightning folder file as it checks a Classic one, so a
// template inside a folder file the deploy refuses is refused alike, whichever
// type the folder file is.
func TestDryRunEmailTemplateFolderFaults(t *testing.T) {
	faults := []struct{ name, folder, body string }{
		{"accessType Everyone", "Bad", "<accessType>Everyone</accessType><name>Bad</name>"},
		{"no name", "Bad", "<accessType>Public</accessType>"},
		{"publicFolderAccess unknown", "Bad", "<accessType>Public</accessType><name>Bad</name><publicFolderAccess>All</publicFolderAccess>"},
	}
	kinds := []struct{ root, file string }{
		{"EmailFolder", "email/%s-meta.xml"},
		{"EmailTemplateFolder", "email/%s.emailTemplateFolder-meta.xml"},
	}
	for _, fault := range faults {
		for _, kind := range kinds {
			t.Run(fault.name+" "+kind.root, func(t *testing.T) {
				files := map[string]string{fmt.Sprintf(kind.file, fault.folder): "<" + kind.root + ">" + fault.body + "</" + kind.root + ">"}
				files["email/"+fault.folder+"/T.email"] = "x"
				files["email/"+fault.folder+"/T.email-meta.xml"] = textTemplate("")
				it := emailTemplateItem(t, files, fault.folder+"/T")
				if want := "Cannot find folder: " + fault.folder; it.Code != "metadata-refused" || it.Severity != Blocker || it.Message != want {
					t.Fatalf("item = %+v, want message %q", it, want)
				}
			})
		}
	}
}

// A -meta.xml file that is no XML is refused with the parse error and its
// position.
func TestDryRunEmailTemplateMetaUnreadable(t *testing.T) {
	it := emailTemplateItem(t, map[string]string{"email/Docs/T.email": "x", "email/Docs/T.email-meta.xml": "<EmailTemplate>\n<name>T</name>"}, "Docs/T")
	if it.Code != "metadata-invalid" || it.Severity != Blocker || !strings.HasPrefix(it.Message, "Error parsing file: ") || it.Line == nil || *it.Line < 1 {
		t.Fatalf("item = %+v", it)
	}
}

// A meta file whose bytes name a credential gets the deploy's fixed text:
// the decoder's would quote the text after a raw "&" (Plan 104).
func TestDryRunEmailTemplateMetaCredentialHidden(t *testing.T) {
	const marker = "Plan104DryRunMarker"
	it := emailTemplateItem(t, map[string]string{"email/Docs/T.email": "x", "email/Docs/T.email-meta.xml": "<NamedCredential>\n<password>Pa&ss" + marker + "</password>\n</NamedCredential>"}, "Docs/T")
	if it.Message != "Error parsing file: the file is not well-formed XML" || strings.Contains(it.Message, marker) || it.Line == nil || *it.Line != 2 {
		t.Fatalf("item = %+v", it)
	}
}

// Templates the deploy accepts keep their row.
func TestDryRunEmailTemplateAccepted(t *testing.T) {
	tests := []struct {
		name, full string
		files      map[string]string
	}{
		{"folder in the bundle", "Docs/T", map[string]string{"email/Docs/T.email": "Hello {!Contact.FirstName}", "email/Docs/T.email-meta.xml": textTemplate("")}},
		{"folder in another case", "DOCS/T", map[string]string{"email/DOCS/T.email": "x", "email/DOCS/T.email-meta.xml": textTemplate("")}},
		{"unfiled", "unfiled$public/T", map[string]string{"email/unfiled$public/T.email": "x", "email/unfiled$public/T.email-meta.xml": textTemplate("")}},
		{"Lightning folder", "Light/T", map[string]string{"email/Light.emailTemplateFolder-meta.xml": "<EmailTemplateFolder><name>Light</name></EmailTemplateFolder>",
			"email/Light/T.email": "x", "email/Light/T.email-meta.xml": textTemplate("")}},
		{"emailFolder file name, no accessType", "Plain/T", map[string]string{"email/Plain.emailFolder-meta.xml": "<EmailFolder><name>Plain</name></EmailFolder>",
			"email/Plain/T.email": "x", "email/Plain/T.email-meta.xml": textTemplate("")}},
		// A refused template does not claim its name.
		{"name of a refused template", "Other/T", map[string]string{"email/Other-meta.xml": "<EmailFolder><accessType>Public</accessType><name>Other</name></EmailFolder>",
			"email/Docs/T.email": "x", "email/Docs/T.email-meta.xml": "<EmailTemplate><name>T</name></EmailTemplate>",
			"email/Other/T.email": "x", "email/Other/T.email-meta.xml": textTemplate("")}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			it := emailTemplateItem(t, tc.files, tc.full)
			if it.Code != "email-template-supported" || it.Classification != Supported || it.Severity != Info || it.Message != Codes["email-template-supported"] {
				t.Fatalf("item = %+v", it)
			}
		})
	}
}

// A folder file without accessType is stored as Hidden, so the dry run says
// admins only, like a Hidden folder.
func TestDryRunEmailFolderNoAccessType(t *testing.T) {
	for _, xml := range []string{"<EmailFolder><name>F</name></EmailFolder>", "<EmailFolder><accessType> </accessType><name>F</name></EmailFolder>"} {
		v := ClassifyMetadata(metadeploy.CheckResult{Components: []metadeploy.Checked{stored(t, "EmailFolder", "F", xml)}}, nil, "", nil)
		if len(v.Items) != 1 || v.Items[0].Code != "email-folder-admins-only" || v.Items[0].Severity != Warning || v.Items[0].Classification != Supported {
			t.Fatalf("%s: %+v", xml, v.Items)
		}
	}
}
