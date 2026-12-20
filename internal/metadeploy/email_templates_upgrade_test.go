package metadeploy

import (
	"encoding/hex"
	"maps"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/mdapi"
)

// etShape is what a tenant's email templates look like through every surface
// of Task 8, without IDs and timestamps: template rows, folder rows, stored
// bytes, listMetadata and a retrieve of the sf-shaped package.
func (f fixture) etShape() map[string]string {
	f.t.Helper()
	shape := map[string]string{
		// FolderId reads as "folder" when it is the folder row's ID, and as
		// "organization" when it is the tenant's Organization ID (D79-09).
		"templates": f.etText(`select coalesce(string_agg(concat_ws('|',developer_name,name,folder_name,
 case when folder_id=email_folder_id then 'folder' when folder_id=(select o.id from sc_setup.organization o where o.tenant_id=t.tenant_id) then 'organization' else folder_id end,
 template_type,ui_type,is_active::text,coalesce(subject,''),coalesce(body,''),coalesce(html_value,''),coalesce(markup,''),encode(content,'hex'),
 coalesce(encoding,''),coalesce(description,''),coalesce(related_entity_type,''),coalesce(letterhead,''),coalesce(api_version::text,''),has_attachments::text,created_by,modified_by),
 E'\n' order by developer_name),'') from sc_setup.email_templates t where tenant_id=$1`),
		"folders": f.etText(`select coalesce(string_agg(concat_ws('|',developer_name,name,access_type,coalesce(public_folder_access,''),coalesce(modified_by,'')),E'\n' order by developer_name),'')
 from sc_setup.email_folders where tenant_id=$1`),
		"stored": f.etText(`select coalesce(string_agg(concat_ws('|',type,full_name,path,sha256,encode(content,'hex')),E'\n' order by type,full_name),'')
 from sc_setup.metadata_components where tenant_id=$1 and type in ('EmailTemplate','EmailFolder','EmailTemplateFolder')`),
		"list": strings.Join(f.etList(), "\n"),
	}
	a, r := f.retrieve(mdapi.PackageType{Name: "EmailTemplate", Members: etRoundTripMembers})
	var files []string
	for _, name := range slices.Sorted(maps.Keys(a.Files)) {
		files = append(files, name+"="+hex.EncodeToString(a.Files[name]))
	}
	var problems []string
	for _, m := range r.Messages {
		problems = append(problems, m.Problem)
	}
	shape["retrieve"] = strings.Join(files, "\n")
	shape["retrieve messages"] = strings.Join(problems, "\n")
	shape["retrieve properties"] = strings.Join(etFileProps(r), "\n")
	return shape
}

func TestEmailTemplatesUpgradeEqualsFresh(t *testing.T) {
	u, n := setup(t), setup(t)
	// Tenant U carries what a deploy before Plan 79 left (D79-19): the HTML
	// template's content file stored under the template's name at the content
	// path, no template row and no -meta.xml row; the plain-text template
	// failed to deploy and left nothing.
	if _, err := u.Pool.Exec(u.ctx, `insert into sc_setup.metadata_components(tenant_id,type,full_name,path,content,sha256,modified_by)
 values($1,'EmailTemplate','P79Notes/P79Styled','email/P79Notes/P79Styled.email',$2,'sha-legacy','actor')`, u.tenant, []byte(etStyledBody)); err != nil {
		t.Fatal(err)
	}
	// Before the redeploy, list and retrieve skip the legacy row.
	if got := u.etList(); len(got) != 0 {
		t.Fatalf("legacy row listed: %q", got)
	}
	if a, r := u.retrieve(member("EmailTemplate", "P79Notes/P79Styled")); len(a.Files) != 1 || len(r.Messages) != 1 {
		t.Fatalf("legacy row retrieved: %d files, %+v", len(a.Files), r.Messages)
	}
	// Both tenants deploy the same fixture once.
	for _, f := range []fixture{u, n} {
		if r := f.files(etRoundTrip(t)); !r.Success {
			t.Fatal(f.tenant, r.ErrorMessage, r.Details.ComponentFailures)
		}
	}
	got, want := u.etShape(), n.etShape()
	if want["templates"] == "" || want["folders"] == "" || want["stored"] == "" || want["list"] == "" || want["retrieve"] == "" {
		t.Fatalf("fresh tenant is empty: %q", want)
	}
	for _, k := range slices.Sorted(maps.Keys(want)) {
		if got[k] != want[k] {
			t.Fatalf("%s differs after the redeploy:\nupgraded:\n%s\nfresh:\n%s", k, got[k], want[k])
		}
	}
	if len(got) != len(want) {
		t.Fatalf("%d parts, want %d", len(got), len(want))
	}
}
