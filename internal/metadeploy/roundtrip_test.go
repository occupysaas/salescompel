package metadeploy

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"salescompel/internal/mdapi"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
	"slices"
	"strings"
	"testing"
)

func containsXML(want, got *mdapi.Node) bool {
	if want.Name != got.Name || strings.TrimSpace(want.Text) != strings.TrimSpace(got.Text) {
		return false
	}
	used := make([]bool, len(got.Children))
	for _, wc := range want.Children {
		found := false
		for i, gc := range got.Children {
			if !used[i] && containsXML(wc, gc) {
				used[i] = true
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
func TestDeployRealShapeProfile(t *testing.T) {
	f := setup(t)
	b, err := os.ReadFile("testdata/admin-real-shape.profile")
	if err != nil {
		t.Fatal(err)
	}
	// One modelled entry proves the Profile applier ran, not just the stored path.
	b = []byte(strings.Replace(string(b), "</Profile>", "<userPermissions><name>ApiEnabled</name><enabled>false</enabled></userPermissions></Profile>", 1))
	r := f.component("Profile", "profiles/Admin.profile", string(b))
	if !r.Success || r.Details.ComponentSuccesses[0].Problem != storedText {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	if f.count("select count(*) from sc_setup.permission_sets s join sc_setup.profiles p on (p.tenant_id,p.permission_set_id)=(s.tenant_id,s.id) where p.tenant_id=$1 and p.name='System Administrator' and not s.permissions_api_enabled") != 1 {
		t.Fatal("modelled userPermission not applied")
	}
	a, _ := f.retrieve(member("Profile", "Admin"))
	w, err := mdapi.ParseTree("Admin", b)
	if err != nil {
		t.Fatal(err)
	}
	g, err := mdapi.ParseTree("Admin", a.Files["profiles/Admin.profile"])
	if err != nil || !containsXML(w, g) {
		t.Fatal("missing stored profile entries", err)
	}
}
func TestRetrieveProfileScope(t *testing.T) {
	f := setup(t)
	r := f.component("Profile", "profiles/Admin.profile", "<Profile><fieldPermissions><field>Account.Phone</field><readable>true</readable><editable>false</editable><customFlag>true</customFlag></fieldPermissions></Profile>")
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	for _, include := range []bool{false, true} {
		types := []mdapi.PackageType{member("Profile", "Admin")}
		if include {
			types = append(types, member("CustomObject", "Account"))
		}
		a, _ := f.retrieve(types...)
		s := string(a.Files["profiles/Admin.profile"])
		if strings.Contains(s, ">Account.Phone<") != include || strings.Contains(s, "customFlag") != include || !strings.Contains(s, ">ApiEnabled<") {
			t.Fatal("profile scoping or overlay mismatch", include)
		}
	}
}
func TestRetrieveRoundTrip(t *testing.T) {
	f := setup(t)
	// The observed fixture files are overlays on an existing object and profile.
	r := f.files(map[string]string{"objects/Compat_P35_Obj__c.object": "<CustomObject><label>Example</label><pluralLabel>Examples</pluralLabel></CustomObject>"})
	if !r.Success {
		t.Fatal(r.Details)
	}
	r = f.component("Profile", "profiles/Compat_P35_Profile.profile", "<Profile><userLicense>Salesforce</userLicense></Profile>")
	if !r.Success {
		t.Fatal(r.Details)
	}
	files := map[string]string{}
	for _, dir := range []string{"objects", "layouts", "permissionsets", "objectTranslations", "profiles"} {
		paths, err := filepath.Glob("../mdapi/testdata/" + dir + "/*")
		if err != nil || len(paths) == 0 {
			t.Fatal(paths, err)
		}
		for _, p := range paths {
			b, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			files[dir+"/"+filepath.Base(p)] = string(b)
		}
	}
	b, err := os.ReadFile("../mdapi/testdata/package.xml")
	if err != nil {
		t.Fatal(err)
	}
	objectFile := "objects/Compat_P35_Obj__c.object"
	files[objectFile] = strings.Replace(files[objectFile], "</CustomObject>", embeddedRule("RoundTrip")+"</CustomObject>", 1)
	files["package.xml"] = string(b)
	r = f.files(files)
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	manifest, err := mdapi.ParsePackage(b)
	if err != nil {
		t.Fatal(err)
	}
	a, res := f.retrieve(manifest.Types...)
	for file, src := range files {
		if file == "package.xml" {
			continue
		}
		w, err := mdapi.ParseTree(file, []byte(src))
		if err != nil {
			t.Fatal(err)
		}
		g, err := mdapi.ParseTree(file, a.Files[file])
		if err != nil || !containsXML(w, g) {
			t.Fatal(file, err, string(a.Files[file]))
		}
	}
	raw, err := base64.StdEncoding.DecodeString(res.ZipFile)
	if err != nil {
		t.Fatal(err)
	}
	r = f.deploy(raw, mdapi.DeployOptions{RollbackOnError: true})
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	for _, m := range r.Details.ComponentSuccesses {
		if m.Changed {
			t.Fatal("changed on redeploy", m)
		}
	}
}
func TestDeployProfileOverlay(t *testing.T) {
	f := setup(t)
	r := f.deploy(objectZip(t), mdapi.DeployOptions{})
	if !r.Success {
		t.Fatal(r.Details)
	}
	user, err := recordid.New("005")
	if err != nil {
		t.Fatal(err)
	}
	login := f.tenant + "@example.invalid"
	_, err = f.Pool.Exec(f.ctx, "insert into public.users(id,tenant_id,username,username_canonical,password_hash,role) values($1,$2,$3,$3,'','admin')", user, f.tenant, login)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.Pool.Exec(f.ctx, `insert into sc_setup.users(id,tenant_id,username,username_canonical,last_name,alias,email,profile_id,time_zone_sid_key,locale_sid_key,language_locale_key,email_encoding_key) select $1,$2,$3,$3,'Example','example',$3,id,'UTC','en_US','en_US','UTF-8' from sc_setup.profiles where tenant_id=$2 and name='System Administrator'`, user, f.tenant, login)
	if err != nil {
		t.Fatal(err)
	}
	other := func() string {
		var data string
		err := f.Pool.QueryRow(f.ctx, "select coalesce(jsonb_agg(to_jsonb(op) order by op.id)::text,'') from sc_setup.object_permissions op where tenant_id=$1 and sobject_type<>'Account'", f.tenant).Scan(&data)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	before := other()
	_, defBefore, err := records.AvailableRecordTypes(f.ctx, f.Pool, f.tenant, user, "Compat_P35_Obj__c")
	if err != nil || defBefore != "" {
		t.Fatal("default before the deploy", defBefore, err)
	}
	const visibility = "<recordTypeVisibilities><recordType>Compat_P35_Obj__c.Normal</recordType><visible>true</visible><default>true</default></recordTypeVisibilities>"
	r = f.component("Profile", "profiles/Admin.profile", "<Profile><objectPermissions><object>Account</object><allowRead>true</allowRead></objectPermissions>"+visibility+"</Profile>")
	if !r.Success || other() != before {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	ids, def, err := records.AvailableRecordTypes(f.ctx, f.Pool, f.tenant, user, "Compat_P35_Obj__c")
	var normal string
	if e := f.Pool.QueryRow(f.ctx, "select id from sc_setup.record_types where tenant_id=$1 and developer_name='Normal'", f.tenant).Scan(&normal); e != nil {
		t.Fatal(e)
	}
	if err != nil || def != normal || !slices.Contains(ids, def) {
		t.Fatal(ids, def, normal, err)
	}
	if f.count("select count(*) from sc_setup.object_permissions o join sc_setup.profiles p on (p.tenant_id,p.permission_set_id)=(o.tenant_id,o.parent_id) where p.tenant_id=$1 and p.name='System Administrator' and o.sobject_type='Account' and o.permissions_read") != 1 {
		t.Fatal("Account allowRead not applied")
	}
	r = f.component("Profile", "profiles/Admin.profile", "<Profile>"+visibility+visibility+"</Profile>")
	if len(r.Details.ComponentFailures) != 1 || r.Details.ComponentFailures[0].Problem != "Only one default record type is allowed per object" {
		t.Fatal(r.Details)
	}
}
