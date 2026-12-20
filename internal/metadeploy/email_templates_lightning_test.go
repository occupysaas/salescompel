package metadeploy

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/mdapi"
	"salescompel/internal/policy"
	"salescompel/internal/policy/policytest"
	"salescompel/internal/soql"
)

// Lightning folders in our own words (Plan 79, D79-09): one without an
// accessType, which is Hidden, and a Public one.
const (
	etPromoMeta = `<?xml version="1.0" encoding="UTF-8"?>
<EmailTemplateFolder xmlns="http://soap.sforce.com/2006/04/metadata">
    <name>P79 promo</name>
</EmailTemplateFolder>
`
	etOpenMeta = `<?xml version="1.0" encoding="UTF-8"?>
<EmailTemplateFolder xmlns="http://soap.sforce.com/2006/04/metadata">
    <accessType>Public</accessType>
    <name>P79 open</name>
</EmailTemplateFolder>
`
)

// etLightningMembers are the members of etLightning, as sf lists them.
var etLightningMembers = []string{"P79Open", "P79Open/P79Hello", "P79Promo", "P79Promo/P79Welcome"}

// etLightning is what sf retrieves from an org with Lightning templates: each
// folder file under its own type's name, and a Lightning template in each.
func etLightning() map[string]string {
	return map[string]string{
		"package.xml": etSfPackage(etLightningMembers...),
		"email/P79Promo.emailTemplateFolder-meta.xml": etPromoMeta,
		"email/P79Promo/P79Welcome.email":             etModernBody,
		"email/P79Promo/P79Welcome.email-meta.xml":    etMeta("Welcome note", "custom", "\n    <uiType>SFX</uiType>"),
		"email/P79Open.emailTemplateFolder-meta.xml":  etOpenMeta,
		"email/P79Open/P79Hello.email":                etModernBody,
		"email/P79Open/P79Hello.email-meta.xml":       etMeta("Hello note", "custom", "\n    <uiType>SFX</uiType>"),
	}
}

// etQueryAs runs SOQL in the fixture's tenant as a new user of profile,
// holding perms.
func (f fixture) etQueryAs(profile string, perms policy.Permissions, text string) []map[string]any {
	f.t.Helper()
	snap := f.catalog()
	user := f.addUser(profile)
	tx, err := f.Pool.Begin(f.ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	defer tx.Rollback(f.ctx)
	if _, err := tx.Exec(f.ctx, "select set_config('salescompel.tenant_id',$1,true)", f.tenant); err != nil {
		f.t.Fatal(err)
	}
	p := policy.Principal{Tenant: f.tenant, User: user, Perms: perms, Catalog: &snap}
	e := policy.ExecutionContext{Principal: p, APIVersion: "65.0", PrivilegeMode: "user", SharingMode: "tenant"}
	res, err := soql.Run(f.ctx, tx, e, snap, text, soql.Options{})
	if err != nil {
		f.t.Fatal(text, err)
	}
	return res.Records
}

func etIDs(recs []map[string]any) []string {
	var out []string
	for _, rec := range recs {
		out = append(out, fmt.Sprint(rec["Id"]))
	}
	slices.Sort(out)
	return out
}

func TestDeployLightningEmailFolder(t *testing.T) {
	f := setup(t)
	r := f.files(etLightning())
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	for _, name := range []string{"P79Promo", "P79Open"} {
		ms := messages(r, "EmailTemplateFolder", name)
		if len(ms) != 1 || !ms[0].Created || ms[0].ProblemType != "Info" || ms[0].Problem != emailAppliedText || ms[0].FileName != "email/"+name+".emailTemplateFolder-meta.xml" {
			t.Fatalf("%s: %+v", name, ms)
		}
	}
	// A Lightning folder registers a folder row as an EmailFolder does; with
	// no accessType it is Hidden.
	if got := f.etText(`select string_agg(developer_name||','||name||','||access_type,';' order by developer_name collate "C") from sc_setup.email_folders where tenant_id=$1`); got != "P79Open,P79 open,Public;P79Promo,P79 promo,Hidden" {
		t.Fatalf("folders %q", got)
	}
	promo := f.etText("select id from sc_setup.email_folders where tenant_id=$1 and developer_name='P79Promo'")
	rows := f.etRows()
	if w := rows["P79Welcome"]; len(rows) != 2 || w.folderName != "P79Promo" || w.emailFolderID != promo || w.folderID != promo || w.uiType != "SFX" || w.html != etModernBody {
		t.Fatalf("rows %+v", rows)
	}
	// The folder file is stored under its own type and path, not as a remainder.
	if got := f.etText("select type||'|'||path||'|'||convert_from(content,'UTF8') from sc_setup.metadata_components where tenant_id=$1 and full_name='P79Promo'"); got != "EmailTemplateFolder|email/P79Promo.emailTemplateFolder-meta.xml|"+etPromoMeta {
		t.Fatalf("stored %q", got)
	}
	if n := f.count("select count(*) from sc_setup.metadata_remainders where tenant_id=$1 and type='EmailTemplateFolder'"); n != 0 {
		t.Fatalf("%d remainders", n)
	}
	// The Hidden folder's template is read by an administrator, not by a
	// standard user; both read the Public folder's (D79-08).
	hello, welcome := rows["P79Hello"].id, rows["P79Welcome"].id
	all := []string{hello, welcome}
	slices.Sort(all)
	if got := etIDs(f.etQuery("SELECT Id FROM EmailTemplate")); !slices.Equal(got, all) {
		t.Fatalf("administrator reads %v, want %v", got, all)
	}
	std := policytest.StandardUser(f.catalog().Objects)
	if got := etIDs(f.etQueryAs("Standard User", std, "SELECT Id FROM EmailTemplate")); !slices.Equal(got, []string{hello}) {
		t.Fatalf("standard user reads %v, want %v", got, []string{hello})
	}
	// A redeploy changes nothing.
	r = f.files(etLightning())
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	if ms := messages(r, "EmailTemplateFolder", "P79Promo"); len(ms) != 1 || ms[0].Changed || ms[0].Created {
		t.Fatalf("redeploy: %+v", ms)
	}
}

func TestRetrieveLightningEmailFolder(t *testing.T) {
	f := setup(t)
	files := etLightning()
	if r := f.files(files); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	a, r := f.retrieve(mdapi.PackageType{Name: "EmailTemplate", Members: etLightningMembers})
	if len(r.Messages) != 0 {
		t.Fatalf("messages %+v", r.Messages)
	}
	for name, want := range files {
		if name == "package.xml" {
			continue
		}
		if got, ok := a.Files[name]; !ok || string(got) != want {
			t.Fatalf("%s: %q, want %q", name, got, want)
		}
	}
	if len(a.Files) != len(files) {
		t.Fatalf("%d files, want %d: %v", len(a.Files), len(files), slices.Sorted(maps.Keys(a.Files)))
	}
	want := []string{
		"EmailTemplate P79Open/P79Hello unpackaged/email/P79Open/P79Hello.email",
		"EmailTemplate P79Promo/P79Welcome unpackaged/email/P79Promo/P79Welcome.email",
		"EmailTemplateFolder P79Open unpackaged/email/P79Open.emailTemplateFolder-meta.xml",
		"EmailTemplateFolder P79Promo unpackaged/email/P79Promo.emailTemplateFolder-meta.xml",
		"Package package.xml unpackaged/package.xml",
	}
	if got := etFileProps(r); !slices.Equal(got, want) {
		t.Fatalf("file properties:\n%s", strings.Join(got, "\n"))
	}
	// Under its own type the folder comes back alone.
	a, r = f.retrieve(member("EmailTemplateFolder", "P79Promo"))
	if len(r.Messages) != 0 || len(a.Files) != 2 || string(a.Files["email/P79Promo.emailTemplateFolder-meta.xml"]) != etPromoMeta {
		t.Fatalf("folder: %v, %+v", slices.Sorted(maps.Keys(a.Files)), r.Messages)
	}
	props, err := ListMetadata(f.ctx, f.Pool, f.tenant, []mdapi.ListQuery{{Type: "EmailTemplateFolder"}, {Type: "EmailTemplate", Folder: "P79Promo"}})
	if err != nil {
		t.Fatal(err)
	}
	var listed []string
	for _, p := range props {
		listed = append(listed, p.Type+" "+p.FullName+" "+p.FileName)
	}
	wantList := []string{
		"EmailTemplateFolder P79Open email/P79Open.emailTemplateFolder-meta.xml",
		"EmailTemplateFolder P79Promo email/P79Promo.emailTemplateFolder-meta.xml",
		"EmailTemplate P79Promo/P79Welcome email/P79Promo/P79Welcome.email",
	}
	if !slices.Equal(listed, wantList) {
		t.Fatalf("list:\n%s", strings.Join(listed, "\n"))
	}
	d, err := DescribeMetadata(f.ctx, f.Pool, f.tenant)
	if err != nil {
		t.Fatal(err)
	}
	var described []string
	for _, o := range d.MetadataObjects {
		if strings.HasPrefix(o.XMLNameValue, "EmailTemplate") {
			described = append(described, fmt.Sprintf("%s %s %v %v", o.XMLNameValue, o.DirectoryName, o.InFolder, o.MetaFile))
		}
	}
	if want := []string{"EmailTemplate email true true", "EmailTemplateFolder email false false"}; !slices.Equal(described, want) {
		t.Fatalf("describe %q", described)
	}
}

// TestEmailFolderTypeClash: one name is one folder. A folder of either type
// whose name, in any case, a folder of the other type has, stored or earlier
// in the same deploy, is refused, and the deploy rolls back.
func TestEmailFolderTypeClash(t *testing.T) {
	f := setup(t)
	for _, files := range []map[string]string{etFiles(t), etLightning()} {
		if r := f.files(files); !r.Success {
			t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
		}
	}
	r := f.files(map[string]string{
		"package.xml": etSfPackage("p79notes"),
		"email/p79notes.emailTemplateFolder-meta.xml": etPromoMeta,
	})
	if r.Success || etFailure(r, "p79notes") != "A folder named p79notes already exists as an EmailFolder." {
		t.Fatalf("Lightning over Classic: %+v", r.Details.ComponentFailures)
	}
	r = f.files(map[string]string{
		"package.xml":             etSfPackage("P79Promo"),
		"email/P79Promo-meta.xml": etFolderMeta,
	})
	if r.Success || etFailure(r, "P79Promo") != "A folder named P79Promo already exists as an EmailTemplateFolder." {
		t.Fatalf("Classic over Lightning: %+v", r.Details.ComponentFailures)
	}
	both := map[string]string{"package.xml": etSfPackage("P79Both"), "email/P79Both-meta.xml": etFolderMeta}
	both["email/P79Both.emailTemplateFolder-meta.xml"] = etPromoMeta
	r = f.files(both)
	if fs := r.Details.ComponentFailures; r.Success || len(fs) != 1 || !strings.HasPrefix(fs[0].Problem, "A folder named P79Both already exists as an ") {
		t.Fatalf("both in one deploy: %+v", fs)
	}
	if got := f.etText(`select string_agg(developer_name||','||access_type,';' order by developer_name collate "C") from sc_setup.email_folders where tenant_id=$1`); got != "P79Notes,Public;P79Open,Public;P79Promo,Hidden" {
		t.Fatalf("folders %q", got)
	}
	if got := f.etText(`select string_agg(type||' '||full_name,';' order by type,full_name collate "C") from sc_setup.metadata_components where tenant_id=$1 and type in ('EmailFolder','EmailTemplateFolder')`); got != "EmailFolder P79Notes;EmailTemplateFolder P79Open;EmailTemplateFolder P79Promo" {
		t.Fatalf("stored %q", got)
	}
}

// TestDestructiveLightningEmailFolder: an EmailTemplateFolder is deleted as
// an EmailFolder is, under its own type or under EmailTemplate; under the
// other folder type it is not found.
func TestDestructiveLightningEmailFolder(t *testing.T) {
	f := setup(t)
	if r := f.files(etLightning()); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	r := f.destroy("EmailFolder", "P79Promo")
	if ms := messages(r, "EmailFolder", "P79Promo"); len(ms) != 1 || ms[0].Problem != "No EmailFolder named: P79Promo found" {
		t.Fatalf("other type: %+v", ms)
	}
	r = f.destroy("EmailTemplateFolder", "P79Promo")
	if r.Success || etFailure(r, "P79Promo") != "Folder P79Promo is not empty." {
		t.Fatalf("not empty: %+v", r.Details.ComponentFailures)
	}
	if len(f.etRows()) != 2 || f.count("select count(*) from sc_setup.email_folders where tenant_id=$1") != 2 {
		t.Fatal("a refused delete removed rows")
	}
	r = f.files(map[string]string{"destructiveChanges.xml": etManifest(
		mdapi.PackageType{Name: "EmailTemplateFolder", Members: []string{"P79Promo"}},
		mdapi.PackageType{Name: "EmailTemplate", Members: []string{"P79Promo/P79Welcome"}})})
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	if r = f.files(map[string]string{"destructiveChanges.xml": etSfPackage("P79Open", "P79Open/P79Hello")}); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	if len(f.etRows()) != 0 || f.count("select count(*) from sc_setup.email_folders where tenant_id=$1") != 0 ||
		f.count("select count(*) from sc_setup.metadata_components where tenant_id=$1 and type in ('EmailTemplate','EmailFolder','EmailTemplateFolder')") != 0 {
		t.Fatal("rows left after the deletes")
	}
}
