package metadeploy

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/mdapi"
)

// Fixture text in our own words (Plan 79, Task 8).
const etDraftsMeta = `<?xml version="1.0" encoding="UTF-8"?>
<EmailFolder xmlns="http://soap.sforce.com/2006/04/metadata">
    <accessType>Public</accessType>
    <name>P79 drafts</name>
</EmailFolder>
`

const (
	etPageBody   = "<p>Page markup for {!Contact.FirstName}, kept as written.</p>"
	etModernBody = "<p>{{{Recipient.FirstName}}}, a modern note.</p>"
)

// etSfPackage writes a package.xml the way the sf client does (see
// testdata/email_sf_package.xml): every member under EmailTemplate, each
// folder beside its templates.
func etSfPackage(members ...string) string {
	var b strings.Builder
	b.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<Package xmlns=\"http://soap.sforce.com/2006/04/metadata\">\n    <types>\n")
	for _, m := range members {
		b.WriteString("        <members>" + m + "</members>\n")
	}
	b.WriteString("        <name>EmailTemplate</name>\n    </types>\n    <version>62.0</version>\n</Package>\n")
	return b.String()
}

// etRoundTripMembers are the members of etRoundTrip, sorted as sf lists them.
var etRoundTripMembers = []string{"P79Drafts", "P79Drafts/P79Modern", "P79Drafts/P79Page", "P79Notes", "P79Notes/P79Plain", "P79Notes/P79Styled", "unfiled$public/P79Loose"}

// etRoundTrip is etFiles plus a Visualforce and a Lightning template in a
// second folder, whose file uses the <F>.emailFolder-meta.xml name.
func etRoundTrip(t *testing.T) map[string]string {
	t.Helper()
	files := etFiles(t)
	files["package.xml"] = etSfPackage(etRoundTripMembers...)
	files["email/P79Drafts.emailFolder-meta.xml"] = etDraftsMeta
	files["email/P79Drafts/P79Page.email"] = etPageBody
	files["email/P79Drafts/P79Page.email-meta.xml"] = etMeta("Page note", "visualforce", "\n    <apiVersion>62.0</apiVersion>")
	files["email/P79Drafts/P79Modern.email"] = etModernBody
	files["email/P79Drafts/P79Modern.email-meta.xml"] = etMeta("Modern note", "custom", "\n    <uiType>SFX</uiType>")
	return files
}

func etFileProps(r mdapi.RetrieveResult) []string {
	var out []string
	for _, p := range r.FileProperties {
		out = append(out, p.Type+" "+p.FullName+" "+p.FileName)
	}
	slices.Sort(out)
	return out
}

func (f fixture) etList() []string {
	f.t.Helper()
	p, err := ListMetadata(f.ctx, f.Pool, f.tenant, []mdapi.ListQuery{{Type: "EmailTemplate", Folder: "P79Notes"}, {Type: "EmailTemplate", Folder: "unfiled$public"}, {Type: "EmailFolder"}})
	if err != nil {
		f.t.Fatal(err)
	}
	var out []string
	for _, v := range p {
		if v.LastModifiedDate == "" {
			f.t.Fatalf("no date: %+v", v)
		}
		out = append(out, v.Type+" "+v.FullName+" "+v.FileName)
	}
	return out
}

func TestRetrieveEmailTemplateBytes(t *testing.T) {
	f := setup(t)
	files := etRoundTrip(t)
	if r := f.files(files); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	a, r := f.retrieve(mdapi.PackageType{Name: "EmailTemplate", Members: etRoundTripMembers})
	if len(r.Messages) != 0 {
		t.Fatalf("messages %+v", r.Messages)
	}
	// Every file comes back byte for byte, the folder files under the names
	// they were deployed with, and nothing else.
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
		"EmailFolder P79Drafts unpackaged/email/P79Drafts.emailFolder-meta.xml",
		"EmailFolder P79Notes unpackaged/email/P79Notes-meta.xml",
		"EmailTemplate P79Drafts/P79Modern unpackaged/email/P79Drafts/P79Modern.email",
		"EmailTemplate P79Drafts/P79Page unpackaged/email/P79Drafts/P79Page.email",
		"EmailTemplate P79Notes/P79Plain unpackaged/email/P79Notes/P79Plain.email",
		"EmailTemplate P79Notes/P79Styled unpackaged/email/P79Notes/P79Styled.email",
		"EmailTemplate unfiled$public/P79Loose unpackaged/email/unfiled$public/P79Loose.email",
		"Package package.xml unpackaged/package.xml",
	}
	if got := etFileProps(r); !slices.Equal(got, want) {
		t.Fatalf("file properties:\n%s", strings.Join(got, "\n"))
	}
	// "*" selects no template and no folder, without a message.
	a, r = f.retrieve(member("EmailTemplate", "*"))
	if len(a.Files) != 1 || len(r.Messages) != 0 || len(r.FileProperties) != 1 {
		t.Fatalf("*: %d files, %+v, %+v", len(a.Files), r.Messages, r.FileProperties)
	}
	// A named member brings its content and -meta.xml files.
	a, r = f.retrieve(member("EmailTemplate", "P79Notes/P79Styled"))
	if len(a.Files) != 3 || len(r.Messages) != 0 ||
		string(a.Files["email/P79Notes/P79Styled.email"]) != files["email/P79Notes/P79Styled.email"] ||
		string(a.Files["email/P79Notes/P79Styled.email-meta.xml"]) != files["email/P79Notes/P79Styled.email-meta.xml"] {
		t.Fatalf("named: %d files, %+v", len(a.Files), r.Messages)
	}
}

func TestListMetadataEmailTemplates(t *testing.T) {
	f := setup(t)
	if r := f.files(etFiles(t)); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	// A row a deploy before Plan 79 left (D79-19): content bytes under the
	// template's name, no template row.
	if _, err := f.Pool.Exec(f.ctx, `insert into sc_setup.metadata_components(tenant_id,type,full_name,path,content,sha256,modified_by)
 values($1,'EmailTemplate','P79Notes/P79Old','email/P79Notes/P79Old.email',$2,'sha-legacy','actor')`, f.tenant, []byte(etStyledBody)); err != nil {
		t.Fatal(err)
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
	// Retrieve skips the legacy row too.
	a, r := f.retrieve(member("EmailTemplate", "P79Notes/P79Old"))
	if len(a.Files) != 1 || len(r.Messages) != 1 || r.Messages[0].Problem != "Entity of type 'EmailTemplate' named 'P79Notes/P79Old' cannot be found" {
		t.Fatalf("legacy: %d files, %+v", len(a.Files), r.Messages)
	}
}

func TestDescribeListsEmailTemplate(t *testing.T) {
	f := setup(t)
	check := func(when string) {
		t.Helper()
		d, err := DescribeMetadata(f.ctx, f.Pool, f.tenant)
		if err != nil {
			t.Fatal(err)
		}
		var found []mdapi.MetadataObject
		for _, o := range d.MetadataObjects {
			if o.XMLNameValue == "EmailTemplate" {
				found = append(found, o)
			}
		}
		if len(found) != 1 || found[0].DirectoryName != "email" || found[0].Suffix != "email" || !found[0].InFolder || !found[0].MetaFile {
			t.Fatalf("%s: %+v", when, found)
		}
	}
	check("new tenant")
	if r := f.files(etFiles(t)); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	check("after a deploy")
}

func TestDestructiveEmailTemplatesBeforeFolder(t *testing.T) {
	f := setup(t)
	if r := f.files(etFiles(t)); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	stored := func() int {
		return f.count("select count(*) from sc_setup.metadata_components where tenant_id=$1 and type in ('EmailTemplate','EmailFolder')")
	}
	// A folder that still holds templates is refused, under either type and
	// when only one of its two templates goes with it.
	for _, r := range []mdapi.DeployResult{
		f.destroy("EmailTemplate", "P79Notes"),
		f.destroy("EmailFolder", "P79Notes"),
		f.files(map[string]string{"destructiveChanges.xml": etSfPackage("P79Notes", "P79Notes/P79Plain")}),
	} {
		if r.Success || etFailure(r, "P79Notes") != "Folder P79Notes is not empty." {
			t.Fatalf("%+v", r.Details.ComponentFailures)
		}
	}
	if len(f.etRows()) != 3 || f.count("select count(*) from sc_setup.email_folders where tenant_id=$1") != 1 || stored() != 4 {
		t.Fatal("a refused delete removed rows")
	}
	// One list removes the folder and its templates; sf names the folder first.
	r := f.files(map[string]string{"destructiveChanges.xml": etSfPackage("P79Notes", "P79Notes/P79Plain", "P79Notes/P79Styled")})
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	for _, name := range []string{"P79Notes", "P79Notes/P79Plain", "P79Notes/P79Styled"} {
		if ms := messages(r, "EmailTemplate", name); len(ms) != 1 || !ms[0].Deleted {
			t.Fatalf("%s: %+v", name, ms)
		}
	}
	rows := f.etRows()
	if _, ok := rows["P79Loose"]; len(rows) != 1 || !ok || f.count("select count(*) from sc_setup.email_folders where tenant_id=$1") != 0 || stored() != 1 {
		t.Fatalf("after delete: %+v, %d stored", rows, stored())
	}
	// A template in the pre-deploy list counts as gone for a folder in the
	// post-deploy list.
	if r := f.files(etFiles(t)); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	r = f.files(map[string]string{
		"destructiveChangesPre.xml": etSfPackage("P79Notes/P79Plain"),
		"destructiveChanges.xml":    etSfPackage("P79Notes", "P79Notes/P79Styled"),
	})
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	if rows := f.etRows(); len(rows) != 1 || f.count("select count(*) from sc_setup.email_folders where tenant_id=$1") != 0 || stored() != 1 {
		t.Fatalf("pre and post: %+v, %d stored", rows, stored())
	}
}
