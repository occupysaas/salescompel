package metadeploy

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"salescompel/internal/mdapi"
	"salescompel/internal/policy"
	"salescompel/internal/policy/policytest"
	"salescompel/internal/soql"
)

// Fixture templates in our own words (Plan 79, Task 7).
const etFolderMeta = `<?xml version="1.0" encoding="UTF-8"?>
<EmailFolder xmlns="http://soap.sforce.com/2006/04/metadata">
    <accessType>Public</accessType>
    <name>P79 notes</name>
    <publicFolderAccess>ReadOnly</publicFolderAccess>
</EmailFolder>
`

const (
	etSubject    = "Hello {!Contact.FirstName}"
	etPlainBody  = "Hi {!Contact.FirstName}, thanks for the call today."
	etStyledBody = "<p>Hi <b>{!Contact.FirstName}</b>, here is the summary.</p>"
	etStyledText = "Hi {!Contact.FirstName}, here is the summary."
	etLooseBody  = "A short note for {!Contact.Name}."
)

func etMeta(name, kind, extra string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<EmailTemplate xmlns="http://soap.sforce.com/2006/04/metadata">
    <available>true</available>
    <encodingKey>UTF-8</encodingKey>
    <name>` + name + `</name>
    <subject>` + etSubject + `</subject>
    <type>` + kind + `</type>` + extra + `
</EmailTemplate>
`
}

// etFiles is a folder with a text and an HTML template, and an unfiled text
// template, listed as the sf client lists them (testdata/email_sf_package.xml).
func etFiles(t *testing.T) map[string]string {
	t.Helper()
	b, err := os.ReadFile("testdata/email_sf_package.xml")
	if err != nil {
		t.Fatal(err)
	}
	return map[string]string{
		"package.xml":                                  string(b),
		"email/P79Notes-meta.xml":                      etFolderMeta,
		"email/P79Notes/P79Plain.email":                etPlainBody,
		"email/P79Notes/P79Plain.email-meta.xml":       etMeta("Plain note", "text", ""),
		"email/P79Notes/P79Styled.email":               etStyledBody,
		"email/P79Notes/P79Styled.email-meta.xml":      etMeta("Styled note", "html", "\n    <style>none</style>\n    <textOnly>"+etStyledText+"</textOnly>"),
		"email/unfiled$public/P79Loose.email":          etLooseBody,
		"email/unfiled$public/P79Loose.email-meta.xml": etMeta("Loose note", "text", ""),
	}
}

func etManifest(types ...mdapi.PackageType) string {
	return string(mdapi.Package{Version: "62.0", Types: types}.Marshal())
}

func etTemplates(members ...string) string {
	return etManifest(mdapi.PackageType{Name: "EmailTemplate", Members: members})
}

type etRow struct {
	id, folderName, folderID, emailFolderID, name, kind, uiType string

	subject, body, html, markup string

	active  bool
	content []byte
}

// etRows reads the tenant's template rows by developer name.
func (f fixture) etRows() map[string]etRow {
	f.t.Helper()
	rows, err := f.Pool.Query(f.ctx, `select developer_name,id,folder_name,folder_id,coalesce(email_folder_id,''),name,template_type,ui_type,coalesce(subject,''),
 coalesce(body,''),coalesce(html_value,''),coalesce(markup,''),is_active,content from sc_setup.email_templates where tenant_id=$1`, f.tenant)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]etRow{}
	for rows.Next() {
		var key string
		var r etRow
		if err := rows.Scan(&key, &r.id, &r.folderName, &r.folderID, &r.emailFolderID, &r.name, &r.kind, &r.uiType, &r.subject, &r.body, &r.html, &r.markup, &r.active, &r.content); err != nil {
			f.t.Fatal(err)
		}
		out[key] = r
	}
	if err := rows.Err(); err != nil {
		f.t.Fatal(err)
	}
	return out
}

func (f fixture) etText(query string, args ...any) string {
	f.t.Helper()
	var s string
	if err := f.Pool.QueryRow(f.ctx, query, append([]any{f.tenant}, args...)...).Scan(&s); err != nil {
		f.t.Fatal(query, err)
	}
	return s
}

func (f fixture) etOrgID() string {
	return f.etText("select id from sc_setup.organization where tenant_id=$1")
}

// etQuery runs SOQL as a System Administrator of the fixture's tenant.
func (f fixture) etQuery(text string) []map[string]any {
	f.t.Helper()
	snap := f.catalog()
	user := f.addUser("System Administrator")
	tx, err := f.Pool.Begin(f.ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	defer tx.Rollback(f.ctx)
	if _, err := tx.Exec(f.ctx, "select set_config('salescompel.tenant_id',$1,true)", f.tenant); err != nil {
		f.t.Fatal(err)
	}
	p := policy.Principal{Tenant: f.tenant, User: user, Perms: policytest.Admin(), Catalog: &snap}
	e := policy.ExecutionContext{Principal: p, APIVersion: "65.0", PrivilegeMode: "user", SharingMode: "tenant"}
	res, err := soql.Run(f.ctx, tx, e, snap, text, soql.Options{})
	if err != nil {
		f.t.Fatal(text, err)
	}
	return res.Records
}

func etFailure(r mdapi.DeployResult, name string) string {
	for _, m := range r.Details.ComponentFailures {
		if m.FullName == name {
			return m.Problem
		}
	}
	return ""
}

func TestDeployEmailTemplates(t *testing.T) {
	f := setup(t)
	files := etFiles(t)
	r := f.files(files)
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	names := []string{"P79Notes/P79Plain", "P79Notes/P79Styled", "unfiled$public/P79Loose"}
	for _, name := range names {
		ms := messages(r, "EmailTemplate", name)
		if len(ms) != 1 || ms[0].ProblemType != "Info" || ms[0].Problem != emailAppliedText || !ms[0].Created || !ms[0].Changed || ms[0].FileName != "email/"+name+".email" {
			t.Fatalf("%s: %+v", name, ms)
		}
	}
	if ms := messages(r, "EmailFolder", "P79Notes"); len(ms) != 1 || !ms[0].Created || ms[0].FileName != "email/P79Notes-meta.xml" {
		t.Fatalf("folder: %+v", ms)
	}
	folderID := f.etText("select id from sc_setup.email_folders where tenant_id=$1 and developer_name='P79Notes'")
	if got := f.etText("select name||','||access_type||','||coalesce(public_folder_access,'') from sc_setup.email_folders where tenant_id=$1 and id=$2", folderID); got != "P79 notes,Public,ReadOnly" || !strings.HasPrefix(folderID, "00l") {
		t.Fatalf("folder %s: %q", folderID, got)
	}
	rows := f.etRows()
	plain, styled, loose := rows["P79Plain"], rows["P79Styled"], rows["P79Loose"]
	if len(rows) != 3 || !strings.HasPrefix(plain.id, "00X") || plain.folderName != "P79Notes" || plain.folderID != folderID || plain.emailFolderID != folderID ||
		plain.name != "Plain note" || plain.kind != "text" || plain.uiType != "Aloha" || !plain.active || plain.subject != etSubject ||
		plain.body != etPlainBody || plain.html != "" || plain.markup != "" || string(plain.content) != etPlainBody {
		t.Fatalf("rows %+v", rows)
	}
	if styled.kind != "html" || styled.html != etStyledBody || styled.body != etStyledText || styled.markup != "" || string(styled.content) != etStyledBody {
		t.Fatalf("styled %+v", styled)
	}
	org := f.etOrgID()
	if loose.folderName != "unfiled$public" || loose.folderID != org || !strings.HasPrefix(org, "00D") || loose.emailFolderID != "" || loose.body != etLooseBody {
		t.Fatalf("unfiled %+v, organization %s", loose, org)
	}
	// The -meta.xml bytes are stored under F/T with the content file's path,
	// and nothing goes to the remainders.
	for _, name := range names {
		want := files["email/"+name+".email-meta.xml"] + "|email/" + name + ".email"
		if got := f.etText("select convert_from(content,'UTF8')||'|'||path from sc_setup.metadata_components where tenant_id=$1 and type='EmailTemplate' and full_name=$2", name); got != want {
			t.Fatalf("%s stored %q", name, got)
		}
	}
	if n := f.count("select count(*) from sc_setup.metadata_remainders where tenant_id=$1 and type in ('EmailTemplate','EmailFolder')"); n != 0 {
		t.Fatalf("%d remainders", n)
	}
	var got []string
	for _, rec := range f.etQuery("SELECT DeveloperName, Name, FolderName, FolderId, TemplateType, UiType, IsActive, Subject FROM EmailTemplate ORDER BY DeveloperName") {
		got = append(got, fmt.Sprintf("%v|%v|%v|%v|%v|%v|%v|%v", rec["DeveloperName"], rec["Name"], rec["FolderName"], rec["FolderId"], rec["TemplateType"], rec["UiType"], rec["IsActive"], rec["Subject"]))
	}
	want := []string{
		"P79Loose|Loose note|unfiled$public|" + org + "|text|Aloha|true|" + etSubject,
		"P79Plain|Plain note|P79Notes|" + folderID + "|text|Aloha|true|" + etSubject,
		"P79Styled|Styled note|P79Notes|" + folderID + "|html|Aloha|true|" + etSubject,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("SOQL:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// A redeploy keeps every ID and changes nothing.
	r = f.files(etFiles(t))
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	for k, v := range f.etRows() {
		if v.id != rows[k].id || v.folderID != rows[k].folderID {
			t.Fatalf("%s: %s in %s, was %s in %s", k, v.id, v.folderID, rows[k].id, rows[k].folderID)
		}
	}
	if ms := messages(r, "EmailTemplate", "P79Notes/P79Plain"); len(ms) != 1 || ms[0].Changed || ms[0].Created {
		t.Fatalf("redeploy: %+v", ms)
	}
}

func TestDeployEmailFolderOwnType(t *testing.T) {
	f := setup(t)
	files := etFiles(t)
	delete(files, "email/P79Notes-meta.xml")
	files["email/P79Notes.emailFolder-meta.xml"] = etFolderMeta
	files["package.xml"] = etManifest(mdapi.PackageType{Name: "EmailFolder", Members: []string{"P79Notes"}},
		mdapi.PackageType{Name: "EmailTemplate", Members: []string{"P79Notes/P79Plain", "P79Notes/P79Styled", "unfiled$public/P79Loose"}})
	r := f.files(files)
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	if ms := messages(r, "EmailFolder", "P79Notes"); len(ms) != 1 || !ms[0].Created {
		t.Fatalf("folder: %+v", ms)
	}
	folderID := f.etText("select id from sc_setup.email_folders where tenant_id=$1 and developer_name='P79Notes'")
	rows := f.etRows()
	if len(rows) != 3 || rows["P79Plain"].emailFolderID != folderID || rows["P79Styled"].emailFolderID != folderID {
		t.Fatalf("rows %+v", rows)
	}
	if got := f.etText("select path from sc_setup.metadata_components where tenant_id=$1 and type='EmailFolder' and full_name='P79Notes'"); got != "email/P79Notes.emailFolder-meta.xml" {
		t.Fatalf("stored path %q", got)
	}
}

func TestDeployEmailTemplateWarnings(t *testing.T) {
	f := setup(t)
	const page = "<p>Page markup kept as written.</p>"
	const modern = "<p>{{{Recipient.FirstName}}}, a modern note.</p>"
	files := map[string]string{
		"package.xml":                              etTemplates("P79Notes", "P79Notes/P79Page", "P79Notes/P79Modern", "P79Notes/P79Branded", "P79Notes/P79Packed"),
		"email/P79Notes-meta.xml":                  etFolderMeta,
		"email/P79Notes/P79Page.email":             page,
		"email/P79Notes/P79Page.email-meta.xml":    etMeta("Page note", "visualforce", "\n    <apiVersion>62.0</apiVersion>"),
		"email/P79Notes/P79Modern.email":           modern,
		"email/P79Notes/P79Modern.email-meta.xml":  etMeta("Modern note", "custom", "\n    <uiType>SFX</uiType>"),
		"email/P79Notes/P79Branded.email":          etStyledBody,
		"email/P79Notes/P79Branded.email-meta.xml": etMeta("Branded note", "html", "\n    <letterhead>P79Paper</letterhead>"),
		"email/P79Notes/P79Packed.email":           etPlainBody,
		"email/P79Notes/P79Packed.email-meta.xml":  etMeta("Packed note", "text", "\n    <attachments>\n        <content>bm90ZXM=</content>\n        <name>notes.txt</name>\n    </attachments>"),
	}
	r := f.files(files)
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	for name, want := range map[string]struct {
		info    bool
		warning string
	}{
		"P79Notes/P79Page":    {false, "Visualforce email templates are stored and returned on retrieve, but not sent."},
		"P79Notes/P79Modern":  {false, "Lightning email templates are stored and returned on retrieve, but not sent yet."},
		"P79Notes/P79Branded": {true, "The letterhead P79Paper is stored but not applied to sent emails."},
		"P79Notes/P79Packed":  {true, "Template attachments are stored but not sent."},
	} {
		ms := messages(r, "EmailTemplate", name)
		w, info := problems(ms, "Warning"), problems(ms, "Info")
		if len(w) != 1 || w[0] != want.warning || (len(info) == 1) != want.info || len(ms) != len(w)+len(info) {
			t.Fatalf("%s: %+v", name, ms)
		}
	}
	rows := f.etRows()
	if p := rows["P79Page"]; p.kind != "visualforce" || p.markup != page || p.html != "" || p.body != "" {
		t.Fatalf("page %+v", p)
	}
	if m := rows["P79Modern"]; m.uiType != "SFX" || m.html != modern || m.markup != "" {
		t.Fatalf("modern %+v", m)
	}
	if n := f.count("select count(*) from sc_setup.email_templates where tenant_id=$1 and ((developer_name='P79Branded' and letterhead='P79Paper') or (developer_name='P79Packed' and has_attachments) or (developer_name='P79Page' and api_version=62))"); n != 3 {
		t.Fatalf("stored settings: %d of 3", n)
	}
}

func TestDeployEmailTemplateMissingFolder(t *testing.T) {
	f := setup(t)
	r := f.files(map[string]string{
		"package.xml":                           etTemplates("P79Gone/P79Plain"),
		"email/P79Gone/P79Plain.email":          etPlainBody,
		"email/P79Gone/P79Plain.email-meta.xml": etMeta("Plain note", "text", ""),
	})
	if r.Success || len(r.Details.ComponentFailures) != 1 || etFailure(r, "P79Gone/P79Plain") != "Cannot find folder: P79Gone" {
		t.Fatalf("%+v", r.Details.ComponentFailures)
	}
	if len(f.etRows()) != 0 {
		t.Fatal("a template was stored")
	}
}

func TestDeployEmailTemplateHalfPair(t *testing.T) {
	f := setup(t)
	r := f.files(map[string]string{
		"package.xml":                                etTemplates("P79Notes", "P79Notes/P79Plain", "P79Notes/P79Lone", "P79Notes/Deep/P79Deep"),
		"email/P79Notes-meta.xml":                    etFolderMeta,
		"email/P79Notes/P79Plain.email":              etPlainBody,
		"email/P79Notes/P79Lone.email-meta.xml":      etMeta("Lone note", "text", ""),
		"email/P79Notes/Deep/P79Deep.email":          etPlainBody,
		"email/P79Notes/Deep/P79Deep.email-meta.xml": etMeta("Deep note", "text", ""),
	})
	want := map[string]string{
		"P79Notes/P79Plain":     "email/P79Notes/P79Plain.email",
		"P79Notes/P79Lone":      "email/P79Notes/P79Lone.email-meta.xml",
		"P79Notes/Deep/P79Deep": "email/P79Notes/Deep/P79Deep.email",
	}
	if r.Success || len(r.Details.ComponentFailures) != len(want) {
		t.Fatalf("%+v", r.Details.ComponentFailures)
	}
	for _, m := range r.Details.ComponentFailures {
		if want[m.FullName] != m.FileName || m.ComponentType != "EmailTemplate" {
			t.Fatalf("%+v", m)
		}
	}
	if got := etFailure(r, "P79Notes/Deep/P79Deep"); got != "Nested email folders aren't supported." {
		t.Fatalf("nested: %q", got)
	}
	if len(f.etRows()) != 0 || f.count("select count(*) from sc_setup.email_folders where tenant_id=$1") != 0 {
		t.Fatal("rolled back deploy stored rows")
	}
}

func TestDeployEmailTemplateNameTaken(t *testing.T) {
	f := setup(t)
	if r := f.files(etFiles(t)); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	// DeveloperName is unique in the org: a stored template in another folder,
	// or an earlier one of the same deploy (in any case), refuses the name.
	r := f.files(map[string]string{
		"package.xml":                                etTemplates("P79Other", "P79Other/P79Plain", "P79Other/P79Dup", "unfiled$public/p79dup"),
		"email/P79Other-meta.xml":                    etFolderMeta,
		"email/P79Other/P79Plain.email":              etPlainBody,
		"email/P79Other/P79Plain.email-meta.xml":     etMeta("Plain again", "text", ""),
		"email/P79Other/P79Dup.email":                etPlainBody,
		"email/P79Other/P79Dup.email-meta.xml":       etMeta("Dup note", "text", ""),
		"email/unfiled$public/p79dup.email":          etPlainBody,
		"email/unfiled$public/p79dup.email-meta.xml": etMeta("Dup note", "text", ""),
	})
	if r.Success || len(r.Details.ComponentFailures) != 2 ||
		etFailure(r, "P79Other/P79Plain") != "An email template named P79Plain already exists." ||
		etFailure(r, "unfiled$public/p79dup") != "An email template named p79dup already exists." {
		t.Fatalf("%+v", r.Details.ComponentFailures)
	}
	if rows := f.etRows(); len(rows) != 3 || rows["P79Plain"].folderName != "P79Notes" {
		t.Fatalf("rows %+v", rows)
	}
}

func TestDeployEmailTemplateTextOnly(t *testing.T) {
	f := setup(t)
	if r := f.files(etFiles(t)); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	recs := f.etQuery("SELECT DeveloperName, Body, HtmlValue, FolderId FROM EmailTemplate ORDER BY DeveloperName")
	if len(recs) != 3 {
		t.Fatalf("%+v", recs)
	}
	loose, styled := recs[0], recs[2]
	if styled["DeveloperName"] != "P79Styled" || styled["Body"] != etStyledText || styled["HtmlValue"] != etStyledBody {
		t.Fatalf("styled %+v", styled)
	}
	if org := f.etOrgID(); loose["DeveloperName"] != "P79Loose" || loose["FolderId"] != org {
		t.Fatalf("unfiled %+v, organization %s", loose, org)
	}
}

func TestDeployEmailTemplateReplacesLegacyRow(t *testing.T) {
	f := setup(t)
	// What a deploy before Plan 79 left (D79-19): the HTML content file under
	// the template's name.
	if _, err := f.Pool.Exec(f.ctx, `insert into sc_setup.metadata_components(tenant_id,type,full_name,path,content,sha256,modified_by)
 values($1,'EmailTemplate','P79Notes/P79Styled','email/P79Notes/P79Styled.email',$2,'sha-legacy','actor')`, f.tenant, []byte(etStyledBody)); err != nil {
		t.Fatal(err)
	}
	files := etFiles(t)
	r := f.files(files)
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	if ms := messages(r, "EmailTemplate", "P79Notes/P79Styled"); len(ms) != 1 || !ms[0].Changed || !ms[0].Created {
		t.Fatalf("%+v", ms)
	}
	if n := f.count("select count(*) from sc_setup.metadata_components where tenant_id=$1 and type='EmailTemplate' and full_name='P79Notes/P79Styled'"); n != 1 {
		t.Fatalf("%d rows", n)
	}
	if got := f.etText("select convert_from(content,'UTF8') from sc_setup.metadata_components where tenant_id=$1 and type='EmailTemplate' and full_name='P79Notes/P79Styled'"); got != files["email/P79Notes/P79Styled.email-meta.xml"] {
		t.Fatalf("stored %q", got)
	}
	if s := f.etRows()["P79Styled"]; s.html != etStyledBody {
		t.Fatalf("template %+v", s)
	}
}

func TestDeployEmailTemplateTenantIsolation(t *testing.T) {
	f1, f2 := setup(t), setup(t)
	if r := f1.files(etFiles(t)); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	if f2.count("select count(*) from sc_setup.email_templates where tenant_id=$1") != 0 || f2.count("select count(*) from sc_setup.email_folders where tenant_id=$1") != 0 {
		t.Fatal("another tenant's deploy reached this one")
	}
	if len(f2.etQuery("SELECT Id FROM EmailTemplate")) != 0 {
		t.Fatal("SOQL shows another tenant's templates")
	}
	// The same names deploy in another tenant, with their own IDs.
	if r := f2.files(etFiles(t)); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	rows1, rows2 := f1.etRows(), f2.etRows()
	if len(rows1) != 3 || len(rows2) != 3 {
		t.Fatalf("%+v %+v", rows1, rows2)
	}
	for k := range rows1 {
		if rows1[k].id == rows2[k].id || rows1[k].folderID == rows2[k].folderID {
			t.Fatalf("%s shared between tenants: %+v %+v", k, rows1[k], rows2[k])
		}
	}
	if rows2["P79Loose"].folderID != f2.etOrgID() {
		t.Fatalf("unfiled FolderId %s", rows2["P79Loose"].folderID)
	}
	for _, f := range []fixture{f1, f2} {
		own := f.etRows()
		recs := f.etQuery("SELECT Id, DeveloperName FROM EmailTemplate")
		if len(recs) != 3 {
			t.Fatalf("%s: %+v", f.tenant, recs)
		}
		for _, rec := range recs {
			if name := fmt.Sprint(rec["DeveloperName"]); own[name].id != rec["Id"] {
				t.Fatalf("%s: %+v is not its own", f.tenant, rec)
			}
		}
	}
}
