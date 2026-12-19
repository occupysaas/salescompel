package dryrun

import (
	"testing"

	"salescompel/internal/mdapi"
	"salescompel/internal/metadeploy"
)

func TestEmailTemplateAndFolderRows(t *testing.T) {
	tests := []struct {
		name  string
		c     func(t *testing.T) metadeploy.Checked
		class Class
		sev   Severity
		code  string
	}{
		{name: "visualforce", c: s("EmailTemplate", "F/V", "<EmailTemplate><name>V</name><type>visualforce</type></EmailTemplate>"), class: StoredNotEnforced, sev: Warning, code: "email-template-not-sent"},
		{name: "uiType SFX", c: s("EmailTemplate", "F/L", "<EmailTemplate><name>L</name><type>custom</type><uiType>SFX</uiType></EmailTemplate>"), class: StoredNotEnforced, sev: Warning, code: "email-template-not-sent"},
		{name: "uiType SFX_Sample", c: s("EmailTemplate", "F/L", "<EmailTemplate><name>L</name><uiType> SFX_Sample </uiType></EmailTemplate>"), class: StoredNotEnforced, sev: Warning, code: "email-template-not-sent"},
		{name: "visualforce with letterhead", c: s("EmailTemplate", "F/V", "<EmailTemplate><type>visualforce</type><letterhead>Brand</letterhead></EmailTemplate>"), class: StoredNotEnforced, sev: Warning, code: "email-template-not-sent"},
		{name: "letterhead", c: s("EmailTemplate", "F/H", "<EmailTemplate><name>H</name><type>html</type><letterhead>Brand</letterhead></EmailTemplate>"), class: Supported, sev: Warning, code: "email-template-partial"},
		{name: "attachments", c: s("EmailTemplate", "F/T", "<EmailTemplate><name>T</name><type>text</type><attachments><name>a.txt</name><content>YQ==</content></attachments></EmailTemplate>"), class: Supported, sev: Warning, code: "email-template-partial"},
		{name: "attachedDocuments", c: s("EmailTemplate", "F/T", "<EmailTemplate><name>T</name><type>text</type><attachedDocuments>Docs/Price</attachedDocuments></EmailTemplate>"), class: Supported, sev: Warning, code: "email-template-partial"},
		{name: "empty letterhead", c: s("EmailTemplate", "F/T", "<EmailTemplate><name>T</name><type>text</type><letterhead> </letterhead></EmailTemplate>"), class: Supported, sev: Info, code: "email-template-supported"},
		{name: "text", c: s("EmailTemplate", "F/T", "<EmailTemplate><available>true</available><name>T</name><type>text</type></EmailTemplate>"), class: Supported, sev: Info, code: "email-template-supported"},
		{name: "html", c: s("EmailTemplate", "F/H", "<EmailTemplate><name>H</name><type>html</type><uiType>Aloha</uiType></EmailTemplate>"), class: Supported, sev: Info, code: "email-template-supported"},
		{name: "Visualforce in other case", c: s("EmailTemplate", "F/V", "<EmailTemplate><type>Visualforce</type></EmailTemplate>"), class: Supported, sev: Info, code: "email-template-supported"},
		{name: "folder Shared", c: s("EmailFolder", "F", "<EmailFolder><accessType>Shared</accessType><name>F</name></EmailFolder>"), class: Supported, sev: Warning, code: "email-folder-admins-only"},
		{name: "folder Hidden", c: s("EmailFolder", "F", "<EmailFolder><accessType> Hidden </accessType><name>F</name></EmailFolder>"), class: Supported, sev: Warning, code: "email-folder-admins-only"},
		{name: "folder Public", c: s("EmailFolder", "F", "<EmailFolder><accessType>Public</accessType><name>F</name></EmailFolder>"), class: Supported, sev: Info, code: "email-folder-supported"},
		{name: "folder PublicInternal", c: s("EmailFolder", "F", "<EmailFolder><accessType>PublicInternal</accessType><name>F</name></EmailFolder>"), class: Supported, sev: Info, code: "email-folder-supported"},
		// The deploy stores a folder without accessType as Hidden (D79-08).
		{name: "folder without accessType", c: s("EmailFolder", "F", "<EmailFolder><name>F</name></EmailFolder>"), class: Supported, sev: Warning, code: "email-folder-admins-only"},
		// A Lightning folder without accessType is stored as Hidden as well.
		{name: "Lightning folder without accessType", c: s("EmailTemplateFolder", "F", "<EmailTemplateFolder><name>F</name></EmailTemplateFolder>"), class: Supported, sev: Warning, code: "email-folder-admins-only"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := tc.c(t)
			v := ClassifyMetadata(metadeploy.CheckResult{Components: []metadeploy.Checked{c}}, nil, "", nil)
			if len(v.Items) != 1 {
				t.Fatalf("items = %+v", v.Items)
			}
			it := v.Items[0]
			if it.Classification != tc.class || it.Severity != tc.sev || it.Code != tc.code || it.Area != "metadata" || it.Type != c.Component.Type || it.Name != c.Component.FullName || it.Message != Codes[tc.code] {
				t.Fatalf("item = %+v", it)
			}
		})
	}
}

// A template or folder whose -meta.xml could not be read has a nil node and
// falls to the supported row.
func TestEmailRowsNilNode(t *testing.T) {
	for kind, want := range map[string]string{"EmailTemplate": "email-template-supported", "EmailFolder": "email-folder-supported", "EmailTemplateFolder": "email-folder-supported"} {
		if r := match(kind, "F/T", nil); r.Code != want || r.Class != Supported || r.Severity != Info {
			t.Errorf("%s: %+v", kind, r)
		}
	}
}

// EmailTemplate and EmailFolder are no longer presentation-stored, and an
// EmailTemplateFolder deploys as a folder; Letterhead is unchanged.
func TestEmailTypesLeftPresentationStored(t *testing.T) {
	for _, r := range rules {
		if r.Code == "presentation-stored" && (r.Type == "EmailTemplate" || r.Type == "EmailFolder") {
			t.Errorf("%s is still presentation-stored", r.Type)
		}
	}
	if r := match("Letterhead", "L", nil); r.Code != "presentation-stored" {
		t.Errorf("Letterhead: %+v", r)
	}
	public := &mdapi.Node{Name: "EmailTemplateFolder", Children: []*mdapi.Node{{Name: "accessType", Text: "Public"}}}
	if r := match("EmailTemplateFolder", "F", public); r.Code != "email-folder-supported" {
		t.Errorf("EmailTemplateFolder: %+v", r)
	}
}

// A folder or template that Check applies still reports its row, so a Shared
// folder warns rather than showing the generic applied item.
func TestEmailRowsWhenApplied(t *testing.T) {
	for _, tc := range []struct{ kind, name, xml, code string }{
		{"EmailFolder", "F", "<EmailFolder><accessType>Shared</accessType><name>F</name></EmailFolder>", "email-folder-admins-only"},
		{"EmailFolder", "F", "<EmailFolder><accessType>Public</accessType><name>F</name></EmailFolder>", "email-folder-supported"},
		{"EmailTemplate", "F/V", "<EmailTemplate><type>visualforce</type></EmailTemplate>", "email-template-not-sent"},
	} {
		c := s(tc.kind, tc.name, tc.xml)(t)
		c.Outcome = metadeploy.OutcomeApplied
		v := ClassifyMetadata(metadeploy.CheckResult{Components: []metadeploy.Checked{c}}, nil, "", nil)
		if len(v.Items) != 1 || v.Items[0].Code != tc.code {
			t.Errorf("%s %s applied: %+v", tc.kind, tc.xml, v.Items)
		}
	}
}
