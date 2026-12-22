package metadeploy

import (
	"strings"
	"testing"

	"salescompel/internal/mdapi"
)

// Review of #167: what destructiveChangesPre.xml deletes is gone when the
// deploy's components are validated.

func TestPreDeletedTemplateFreesItsName(t *testing.T) {
	f := setup(t)
	if r := f.files(etFiles(t)); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	files := map[string]string{
		"package.xml":                                  etTemplates("unfiled$public/P79Plain"),
		"email/unfiled$public/P79Plain.email":          etPlainBody,
		"email/unfiled$public/P79Plain.email-meta.xml": etMeta("Plain note", "text", ""),
	}
	if r := f.files(files); r.Success || etFailure(r, "unfiled$public/P79Plain") != "An email template named P79Plain already exists." {
		t.Fatalf("without the pre-deploy delete: %+v", r.Details.ComponentFailures)
	}
	files["destructiveChangesPre.xml"] = etSfPackage("P79Notes/P79Plain")
	if r := f.files(files); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	if row, ok := f.etRows()["P79Plain"]; !ok || row.folderName != "unfiled$public" {
		t.Fatalf("P79Plain: %+v", row)
	}
}

func TestPreDeletedFolderIsAbsent(t *testing.T) {
	f := setup(t)
	if r := f.files(etFiles(t)); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	pre := etSfPackage("P79Notes", "P79Notes/P79Plain", "P79Notes/P79Styled")
	// A template into the folder the pre-deploy list deletes finds no folder.
	r := f.files(map[string]string{
		"package.xml":                            etTemplates("P79Notes/P79Plain"),
		"email/P79Notes/P79Plain.email":          etPlainBody,
		"email/P79Notes/P79Plain.email-meta.xml": etMeta("Plain note", "text", ""),
		"destructiveChangesPre.xml":              pre,
	})
	if r.Success || etFailure(r, "P79Notes/P79Plain") != "Cannot find folder: P79Notes" {
		t.Fatalf("template into a pre-deleted folder: %+v", r.Details.ComponentFailures)
	}
	// The name is free for a folder of the other type.
	r = f.files(map[string]string{
		"package.xml": etManifest(mdapi.PackageType{Name: "EmailTemplateFolder", Members: []string{"P79Notes"}}),
		"email/P79Notes.emailTemplateFolder-meta.xml": etOpenMeta,
		"destructiveChangesPre.xml":                   pre,
	})
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	if got := f.etText("select type from sc_setup.metadata_components where tenant_id=$1 and full_name='P79Notes'"); got != "EmailTemplateFolder" {
		t.Fatalf("P79Notes stored as %q", got)
	}
}

func TestListMetadataEmailTemplateDateFollowsContent(t *testing.T) {
	f := setup(t)
	if r := f.files(etFiles(t)); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	for _, table := range []string{"metadata_components", "email_templates"} {
		if _, err := f.Pool.Exec(f.ctx, "update sc_setup."+table+" set modified_at='2020-01-02T03:04:05Z' where tenant_id=$1", f.tenant); err != nil {
			t.Fatal(err)
		}
	}
	files := etFiles(t)
	files["email/P79Notes/P79Plain.email"] = etPlainBody + "\nA changed line."
	if r := f.files(files); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	p, err := ListMetadata(f.ctx, f.Pool, f.tenant, []mdapi.ListQuery{{Type: "EmailTemplate", Folder: "P79Notes"}})
	if err != nil {
		t.Fatal(err)
	}
	dates := map[string]string{}
	for _, v := range p {
		dates[v.FullName] = v.LastModifiedDate
	}
	if !strings.HasPrefix(dates["P79Notes/P79Styled"], "2020-01-02") {
		t.Fatalf("unchanged template moved: %v", dates)
	}
	if d := dates["P79Notes/P79Plain"]; d == "" || strings.HasPrefix(d, "2020-") {
		t.Fatalf("a content-only change kept the old date: %v", dates)
	}
}

func TestDeployEmailTemplateBodyLength(t *testing.T) {
	f := setup(t)
	for _, tc := range []struct{ name, body, textOnly, want string }{
		{"longest", strings.Repeat("é", 384000), "", ""},
		{"content", strings.Repeat("a", 384001), "", "The content file of an email template holds at most 384000 characters."},
		{"textOnly", "<p>Hi</p>", strings.Repeat("a", 384001), "In field: textOnly - at most 384000 characters."},
	} {
		meta := etMeta("Long note", "text", "")
		if tc.textOnly != "" {
			meta = etMeta("Long note", "custom", "<textOnly>"+tc.textOnly+"</textOnly>")
		}
		r := f.files(map[string]string{
			"package.xml":                                 etTemplates("unfiled$public/P79Long"),
			"email/unfiled$public/P79Long.email":          tc.body,
			"email/unfiled$public/P79Long.email-meta.xml": meta,
		})
		if r.Success != (tc.want == "") || tc.want != "" && etFailure(r, "unfiled$public/P79Long") != tc.want {
			t.Errorf("%s: %v %+v", tc.name, r.Success, r.Details.ComponentFailures)
		}
	}
}
