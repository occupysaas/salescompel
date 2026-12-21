package emailtemplate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const metadataNS = ` xmlns="http://soap.sforce.com/2006/04/metadata"`

func readTestdata(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseEmailTemplateMeta(t *testing.T) {
	files := []struct {
		file string
		want Meta
	}{
		{"Text.email-meta.xml", Meta{
			Name: "Call follow-up", Subject: "Our call today, {!Contact.FirstName}", Type: "text", UIType: "Aloha",
			Encoding: "UTF-8", Description: "Short plain note after a first phone call.", Available: true,
		}},
		{"Html.email-meta.xml", Meta{
			Name: "Order note", Subject: "About your order", Type: "html", UIType: "Aloha",
			TextOnly: "Dear {!Contact.FirstName, customer}, your order note reads: {!Contact.Description}",
			Encoding: "ISO-8859-1", Description: "Order confirmation with a styled body.", Letterhead: "PlainBlue",
			HasAttachments: true,
		}},
	}
	for _, tc := range files {
		t.Run(tc.file, func(t *testing.T) {
			b := readTestdata(t, tc.file)
			if !strings.Contains(string(b), metadataNS) {
				t.Fatalf("%s has no metadata namespace", tc.file)
			}
			got, err := ParseMeta(b)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("ParseMeta = %+v, want %+v", got, tc.want)
			}
			bare, err := ParseMeta([]byte(strings.Replace(string(b), metadataNS, "", 1)))
			if err != nil {
				t.Fatal(err)
			}
			if bare != got {
				t.Fatalf("without namespace = %+v, want %+v", bare, got)
			}
		})
	}

	inline := []struct {
		name, body string
		want       Meta
	}{
		{"lightning with documents", `<name>L</name><type>custom</type><uiType>SFX</uiType>` +
			`<relatedEntityType>Contact</relatedEntityType><attachedDocuments>Docs/a.txt</attachedDocuments>` +
			`<unknownThing><deep>x</deep></unknownThing>`,
			Meta{Name: "L", Type: "custom", UIType: "SFX", RelatedEntityType: "Contact", HasAttachments: true}},
		{"visualforce", `<apiVersion> 61.0 </apiVersion><name>V</name><type> visualforce </type><available> true </available>`,
			Meta{Name: "V", Type: "visualforce", UIType: "Aloha", APIVersion: "61.0", Available: true}},
		{"sample ui type", `<name>S</name><type>custom</type><uiType>SFX_Sample</uiType>`,
			Meta{Name: "S", Type: "custom", UIType: "SFX_Sample"}},
		{"first element wins", `<name>One</name><name>Two</name><type>text</type>`,
			Meta{Name: "One", Type: "text", UIType: "Aloha"}},
	}
	for _, tc := range inline {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseMeta([]byte(`<EmailTemplate` + metadataNS + `>` + tc.body + `</EmailTemplate>`))
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("ParseMeta = %+v, want %+v", got, tc.want)
			}
		})
	}

	bad := []struct{ name, doc string }{
		{"missing type", `<EmailTemplate><name>N</name></EmailTemplate>`},
		{"empty type", `<EmailTemplate><name>N</name><type> </type></EmailTemplate>`},
		{"unknown type", `<EmailTemplate><name>N</name><type>markdown</type></EmailTemplate>`},
		{"type in wrong case", `<EmailTemplate><name>N</name><type>HTML</type></EmailTemplate>`},
		{"unknown ui type", `<EmailTemplate><name>N</name><type>text</type><uiType>Other</uiType></EmailTemplate>`},
		{"wrong root", `<EmailFolder><name>N</name><type>text</type></EmailFolder>`},
		{"not closed", `<EmailTemplate><type>text</type>`},
		{"second root", `<EmailTemplate><type>text</type></EmailTemplate><EmailTemplate/>`},
		{"empty", ``},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			if m, err := ParseMeta([]byte(tc.doc)); err == nil {
				t.Fatalf("ParseMeta(%q) = %+v, want an error", tc.doc, m)
			}
		})
	}
}

func TestParseEmailFolder(t *testing.T) {
	sharedTo := `<sharedTo><group>SalesTeam</group><role>Manager</role></sharedTo>`
	cases := []struct {
		name     string
		doc      []byte
		want     Folder
		wantRoot string
	}{
		{"public from testdata", readTestdata(t, "Folder-meta.xml"),
			Folder{Name: "Sales notes", AccessType: "Public", PublicFolderAccess: "ReadOnly"}, "EmailFolder"},
		{"shared", []byte(`<EmailFolder` + metadataNS + `><accessType>Shared</accessType><name>Team</name>` +
			sharedTo + `</EmailFolder>`),
			Folder{Name: "Team", AccessType: "Shared"}, "EmailFolder"},
		{"shared without namespace", []byte(`<EmailFolder><accessType>Shared</accessType><name>Team</name>` +
			sharedTo + `</EmailFolder>`),
			Folder{Name: "Team", AccessType: "Shared"}, "EmailFolder"},
		{"lightning folder", []byte(`<EmailTemplateFolder` + metadataNS + `><accessType>Public</accessType>` +
			`<name>Light</name><publicFolderAccess>ReadWrite</publicFolderAccess></EmailTemplateFolder>`),
			Folder{Name: "Light", AccessType: "Public", PublicFolderAccess: "ReadWrite"}, "EmailTemplateFolder"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, root, err := ParseFolder(tc.doc)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want || root != tc.wantRoot {
				t.Fatalf("ParseFolder = %+v, %q; want %+v, %q", got, root, tc.want, tc.wantRoot)
			}
		})
	}

	for _, doc := range []string{
		`<DocumentFolder><name>D</name><accessType>Public</accessType></DocumentFolder>`,
		`<EmailTemplate><name>T</name><type>text</type></EmailTemplate>`,
		`<EmailFolder><name>N</name>`,
		``,
	} {
		if f, root, err := ParseFolder([]byte(doc)); err == nil {
			t.Fatalf("ParseFolder(%q) = %+v, %q, want an error", doc, f, root)
		}
	}
}
