package metadeploy

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/mdapi"
)

// Redeploys whose names differ only in letter case (Plan 79, D79-10,
// D79-19): the tables compare names ignoring case, so the new case wins and
// one stored component and one row remain per template and per folder.

func (f fixture) etRevision() int {
	f.t.Helper()
	return f.count("select revision from sc_setup.revisions where tenant_id=$1")
}

// etStoredEmail lists the stored email components outside unfiled$public as
// "type full_name path".
func (f fixture) etStoredEmail() string {
	f.t.Helper()
	return f.etText(`select coalesce(string_agg(type||' '||full_name||' '||path,';' order by type,full_name collate "C"),'') from sc_setup.metadata_components
 where tenant_id=$1 and type in ('EmailTemplate','EmailFolder','EmailTemplateFolder') and full_name not like 'unfiled$public/%'`)
}

func (f fixture) etListed(qs ...mdapi.ListQuery) []string {
	f.t.Helper()
	props, err := ListMetadata(f.ctx, f.Pool, f.tenant, qs)
	if err != nil {
		f.t.Fatal(err)
	}
	var out []string
	for _, p := range props {
		out = append(out, p.Type+" "+p.FullName+" "+p.FileName)
	}
	return out
}

func TestEmailTemplateCaseRedeploy(t *testing.T) {
	f := setup(t)
	if r := f.files(etFiles(t)); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	before, rev := f.etRows(), f.etRevision()
	const body = "Hi {!Contact.FirstName}, a second note."
	meta := etMeta("Plain renamed", "text", "")
	r := f.files(map[string]string{
		"package.xml":                            etSfPackage("P79Notes/p79plain"),
		"email/P79Notes/p79plain.email":          body,
		"email/P79Notes/p79plain.email-meta.xml": meta,
	})
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	rows := f.etRows()
	if _, old := rows["P79Plain"]; old || len(rows) != 3 || rows["p79plain"].id != before["P79Plain"].id || rows["p79plain"].name != "Plain renamed" {
		t.Fatalf("rows %+v", rows)
	}
	if got := f.etStoredEmail(); got != "EmailFolder P79Notes email/P79Notes-meta.xml;EmailTemplate P79Notes/P79Styled email/P79Notes/P79Styled.email;EmailTemplate P79Notes/p79plain email/P79Notes/p79plain.email" {
		t.Fatalf("stored %q", got)
	}
	if got, want := f.etListed(mdapi.ListQuery{Type: "EmailTemplate", Folder: "P79Notes"}), []string{
		"EmailTemplate P79Notes/P79Styled email/P79Notes/P79Styled.email",
		"EmailTemplate P79Notes/p79plain email/P79Notes/p79plain.email",
	}; !slices.Equal(got, want) {
		t.Fatalf("list:\n%s", strings.Join(got, "\n"))
	}
	a, res := f.retrieve(member("EmailTemplate", "P79Notes/p79plain"))
	if len(res.Messages) != 0 || len(a.Files) != 3 || string(a.Files["email/P79Notes/p79plain.email"]) != body || string(a.Files["email/P79Notes/p79plain.email-meta.xml"]) != meta {
		t.Fatalf("retrieve: %v, %+v", slices.Sorted(maps.Keys(a.Files)), res.Messages)
	}
	if _, res = f.retrieve(member("EmailTemplate", "P79Notes/P79Plain")); len(res.Messages) != 1 {
		t.Fatalf("old name: %+v", res.Messages)
	}
	if f.etRevision() <= rev {
		t.Fatal("the rename did not bump the setup revision")
	}
}

func TestEmailFolderCaseRedeploy(t *testing.T) {
	f := setup(t)
	if r := f.files(etFiles(t)); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	before, rev := f.etRows(), f.etRevision()
	folderID := f.etText("select id from sc_setup.email_folders where tenant_id=$1 and developer_name='P79Notes'")
	// The folder alone comes back as p79notes with new bytes.
	r := f.files(map[string]string{
		"package.xml":             etSfPackage("p79notes"),
		"email/p79notes-meta.xml": etDraftsMeta,
	})
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	if got := f.etText("select id||','||developer_name||','||name from sc_setup.email_folders where tenant_id=$1"); got != folderID+",p79notes,P79 drafts" {
		t.Fatalf("folder %q", got)
	}
	rows := f.etRows()
	for _, name := range []string{"P79Plain", "P79Styled"} {
		if row := rows[name]; row.id != before[name].id || row.folderName != "p79notes" || row.emailFolderID != folderID {
			t.Fatalf("%s: %+v", name, row)
		}
	}
	const stored = "EmailFolder p79notes email/p79notes-meta.xml;EmailTemplate p79notes/P79Plain email/p79notes/P79Plain.email;EmailTemplate p79notes/P79Styled email/p79notes/P79Styled.email"
	if got := f.etStoredEmail(); got != stored {
		t.Fatalf("stored %q", got)
	}
	if got, want := f.etListed(mdapi.ListQuery{Type: "EmailTemplate", Folder: "p79notes"}, mdapi.ListQuery{Type: "EmailFolder"}), []string{
		"EmailTemplate p79notes/P79Plain email/p79notes/P79Plain.email",
		"EmailTemplate p79notes/P79Styled email/p79notes/P79Styled.email",
		"EmailFolder p79notes email/p79notes-meta.xml",
	}; !slices.Equal(got, want) {
		t.Fatalf("list:\n%s", strings.Join(got, "\n"))
	}
	files := etFiles(t)
	a, res := f.retrieve(mdapi.PackageType{Name: "EmailTemplate", Members: []string{"p79notes", "p79notes/P79Plain", "p79notes/P79Styled"}})
	if len(res.Messages) != 0 || len(a.Files) != 6 || string(a.Files["email/p79notes-meta.xml"]) != etDraftsMeta {
		t.Fatalf("retrieve: %v, %+v", slices.Sorted(maps.Keys(a.Files)), res.Messages)
	}
	for _, name := range []string{"P79Plain.email", "P79Plain.email-meta.xml", "P79Styled.email", "P79Styled.email-meta.xml"} {
		if got := string(a.Files["email/p79notes/"+name]); got != files["email/P79Notes/"+name] {
			t.Fatalf("%s: %q", name, got)
		}
	}
	if f.etRevision() <= rev {
		t.Fatal("the rename did not bump the setup revision")
	}
	// A template deployed later under the folder's old case follows the folder.
	if r := f.files(map[string]string{
		"package.xml":                            etSfPackage("P79Notes/P79Plain"),
		"email/P79Notes/P79Plain.email":          files["email/P79Notes/P79Plain.email"],
		"email/P79Notes/P79Plain.email-meta.xml": files["email/P79Notes/P79Plain.email-meta.xml"],
	}); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	if got := f.etStoredEmail(); got != stored {
		t.Fatalf("stored after a template in the old case %q", got)
	}
}

// etLegacy inserts a component as a deploy before Plan 79 left it (D79-19):
// no template or folder row is made for it.
func (f fixture) etLegacy(kind, full, path, content string) {
	f.t.Helper()
	if _, err := f.Pool.Exec(f.ctx, `insert into sc_setup.metadata_components(tenant_id,type,full_name,path,content,sha256,modified_by)
 values($1,$2,$3,$4,$5,'sha-legacy','actor')`, f.tenant, kind, full, path, []byte(content)); err != nil {
		f.t.Fatal(err)
	}
}

// etFolderTypes lists the stored folder components as "type full_name".
func (f fixture) etFolderTypes() string {
	f.t.Helper()
	return f.etText(`select coalesce(string_agg(type||' '||full_name,';' order by type,full_name collate "C"),'') from sc_setup.metadata_components
 where tenant_id=$1 and type in ('EmailFolder','EmailTemplateFolder')`)
}

// TestEmailFolderCaseLegacyDuplicates: components left before Plan 79 under
// other cases of a template's name, P79Notes/p79plain beside P79Notes/P79Plain
// and p79notes/P79Styled beside P79Notes/P79Styled, would all take one full
// name when the folder is renamed to p79notes. The template's own component
// stays and the others go, so the rename succeeds with one row per template.
func TestEmailFolderCaseLegacyDuplicates(t *testing.T) {
	f := setup(t)
	files := etFiles(t)
	if r := f.files(files); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	f.etLegacy("EmailTemplate", "P79Notes/p79plain", "email/P79Notes/p79plain.email", "legacy plain")
	f.etLegacy("EmailTemplate", "p79notes/P79Styled", "email/p79notes/P79Styled.email", "legacy styled")
	rev := f.etRevision()
	r := f.files(map[string]string{
		"package.xml":             etSfPackage("p79notes"),
		"email/p79notes-meta.xml": etDraftsMeta,
	})
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	if got := f.etStoredEmail(); got != "EmailFolder p79notes email/p79notes-meta.xml;EmailTemplate p79notes/P79Plain email/p79notes/P79Plain.email;EmailTemplate p79notes/P79Styled email/p79notes/P79Styled.email" {
		t.Fatalf("stored %q", got)
	}
	want := "p79notes/P79Plain|" + files["email/P79Notes/P79Plain.email-meta.xml"] + ";p79notes/P79Styled|" + files["email/P79Notes/P79Styled.email-meta.xml"]
	if got := f.etText(`select string_agg(full_name||'|'||convert_from(content,'UTF8'),';' order by full_name collate "C") from sc_setup.metadata_components
 where tenant_id=$1 and type='EmailTemplate' and lower(full_name collate "C") like 'p79notes/%'`); got != want {
		t.Fatalf("stored bytes %q", got)
	}
	if f.etRevision() <= rev {
		t.Fatal("the rename did not bump the setup revision")
	}
}

// TestEmailFolderLegacyOtherType: an EmailTemplateFolder component left
// before Plan 79 without a folder row is no folder, so a Classic folder of
// that name in another case deploys and replaces it. The name is then one
// EmailFolder, which a Lightning folder can't take.
func TestEmailFolderLegacyOtherType(t *testing.T) {
	f := setup(t)
	f.etLegacy("EmailTemplateFolder", "p79notes", "email/p79notes.emailTemplateFolder-meta.xml", etPromoMeta)
	if r := f.files(etFiles(t)); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	if got := f.etFolderTypes(); got != "EmailFolder P79Notes" {
		t.Fatalf("stored %q", got)
	}
	if got := f.etListed(mdapi.ListQuery{Type: "EmailTemplateFolder"}, mdapi.ListQuery{Type: "EmailFolder"}); !slices.Equal(got, []string{"EmailFolder P79Notes email/P79Notes-meta.xml"}) {
		t.Fatalf("list:\n%s", strings.Join(got, "\n"))
	}
	r := f.files(map[string]string{
		"package.xml": etSfPackage("P79Notes"),
		"email/P79Notes.emailTemplateFolder-meta.xml": etPromoMeta,
	})
	if r.Success || etFailure(r, "P79Notes") != "A folder named P79Notes already exists as an EmailFolder." {
		t.Fatalf("Lightning over Classic: %+v", r.Details.ComponentFailures)
	}
}

// TestEmailFolderTypeLegacyTie: where components of both types match one
// folder row, the one under the row's exact name decides the folder's type,
// though the other is newer; a redeploy of that type removes the other.
func TestEmailFolderTypeLegacyTie(t *testing.T) {
	f := setup(t)
	if r := f.files(etLightning()); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	f.etLegacy("EmailFolder", "p79promo", "email/p79promo-meta.xml", etFolderMeta)
	r := f.files(map[string]string{
		"package.xml":             etSfPackage("P79Promo"),
		"email/P79Promo-meta.xml": etFolderMeta,
	})
	if r.Success || etFailure(r, "P79Promo") != "A folder named P79Promo already exists as an EmailTemplateFolder." {
		t.Fatalf("Classic over Lightning: %+v", r.Details.ComponentFailures)
	}
	rev := f.etRevision()
	r = f.files(map[string]string{
		"package.xml": etSfPackage("P79Promo"),
		"email/P79Promo.emailTemplateFolder-meta.xml": etPromoMeta,
	})
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	if got := f.etFolderTypes(); got != "EmailTemplateFolder P79Open;EmailTemplateFolder P79Promo" {
		t.Fatalf("stored %q", got)
	}
	if f.etRevision() <= rev {
		t.Fatal("removing the other type's component did not bump the setup revision")
	}
}

// TestEmailFolderTypeLegacyExactTie: a Classic folder deployed before a
// newer stored-only Lightning component of the same exact name keeps its
// type; only the type order decides an exact tie, never which is newer.
func TestEmailFolderTypeLegacyExactTie(t *testing.T) {
	f := setup(t)
	classic := map[string]string{"package.xml": etSfPackage("P79Promo"), "email/P79Promo-meta.xml": etFolderMeta}
	if r := f.files(classic); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	f.etLegacy("EmailTemplateFolder", "P79Promo", "email/P79Promo.emailTemplateFolder-meta.xml", etPromoMeta)
	if r := f.files(classic); !r.Success {
		t.Fatalf("Classic redeploy refused: %+v", r.Details.ComponentFailures)
	}
}

func TestEmailTemplateLegacyCaseRedeploy(t *testing.T) {
	f := setup(t)
	// A row a deploy before Plan 79 left (D79-19), named in another case than
	// the template now deployed.
	if _, err := f.Pool.Exec(f.ctx, `insert into sc_setup.metadata_components(tenant_id,type,full_name,path,content,sha256,modified_by)
 values($1,'EmailTemplate','P79Notes/p79styled','email/P79Notes/p79styled.email',$2,'sha-legacy','actor')`, f.tenant, []byte(etStyledBody)); err != nil {
		t.Fatal(err)
	}
	files := etFiles(t)
	if r := f.files(files); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	if got := f.etText(`select string_agg(full_name||'|'||convert_from(content,'UTF8'),';') from sc_setup.metadata_components where tenant_id=$1 and type='EmailTemplate' and lower(full_name)='p79notes/p79styled'`); got != "P79Notes/P79Styled|"+files["email/P79Notes/P79Styled.email-meta.xml"] {
		t.Fatalf("stored %q", got)
	}
	want := []string{
		"EmailTemplate P79Notes/P79Plain email/P79Notes/P79Plain.email",
		"EmailTemplate P79Notes/P79Styled email/P79Notes/P79Styled.email",
		"EmailTemplate unfiled$public/P79Loose email/unfiled$public/P79Loose.email",
		"EmailFolder P79Notes email/P79Notes-meta.xml",
	}
	if got := f.etList(); !slices.Equal(got, want) {
		t.Fatalf("list:\n%s", strings.Join(got, "\n"))
	}
	a, res := f.retrieve(member("EmailTemplate", "P79Notes/P79Styled"))
	if len(res.Messages) != 0 || len(a.Files) != 3 || string(a.Files["email/P79Notes/P79Styled.email-meta.xml"]) != files["email/P79Notes/P79Styled.email-meta.xml"] ||
		string(a.Files["email/P79Notes/P79Styled.email"]) != etStyledBody {
		t.Fatalf("retrieve: %v, %+v", slices.Sorted(maps.Keys(a.Files)), res.Messages)
	}
}
