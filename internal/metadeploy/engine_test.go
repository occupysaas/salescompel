package metadeploy

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"github.com/jackc/pgx/v5/pgxpool"
	"os"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/migration"
	"salescompel/internal/policy/policytest"
	"salescompel/internal/records"
	"strings"
	"testing"
	"time"
)

type fixture struct {
	*Engine
	tenant string
	t      *testing.T
	ctx    context.Context
}

func setup(t *testing.T) fixture {
	ctx := context.Background()
	p, e := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(p.Close)
	if e = migration.Up(ctx, p); e != nil {
		t.Fatal(e)
	}
	tenant := fmt.Sprintf("deploy%d", time.Now().UnixNano())
	tx, e := p.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, "insert into tenants(id) values($1)", tenant); e != nil {
		t.Fatal(e)
	}
	if _, e = metadata.SeedTenant(ctx, tx, tenant); e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	return fixture{&Engine{Pool: p}, tenant, t, ctx}
}
func archive(t *testing.T, files map[string]string) []byte {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	if _, ok := files["package.xml"]; !ok {
		manifest := mdapi.Package{Version: "65.0"}
		for _, kind := range []string{"CustomObject", "CustomObjectTranslation", "CustomLabels"} {
			manifest.Types = append(manifest.Types, mdapi.PackageType{Name: kind, Members: []string{"*"}})
		}
		files["package.xml"] = string(manifest.Marshal())
	}
	for path, data := range files {
		f, e := w.Create(path)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = f.Write([]byte(data)); e != nil {
			t.Fatal(e)
		}
	}
	if e := w.Close(); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}
func (f fixture) deploy(raw []byte, opts mdapi.DeployOptions) mdapi.DeployResult {
	f.t.Helper()
	id, e := StartDeploy(f.ctx, f.Pool, f.tenant, "fixture", raw, opts)
	if e != nil {
		f.t.Fatal(e)
	}
	r, e := DeployStatus(f.ctx, f.Pool, f.tenant, id, true)
	if e != nil || r.Status != "Pending" {
		f.t.Fatal(r, e)
	}
	if ran, e := f.RunOnceDeploy(f.ctx); !ran || e != nil {
		f.t.Fatal(ran, e)
	}
	r, e = DeployStatus(f.ctx, f.Pool, f.tenant, id, true)
	if e != nil {
		f.t.Fatal(e)
	}
	return r
}
func objectZip(t *testing.T) []byte {
	b, e := os.ReadFile("testdata/Compat_P35_Obj__c.object")
	if e != nil {
		t.Fatal(e)
	}
	return archive(t, map[string]string{"objects/Compat_P35_Obj__c.object": string(b)})
}
func TestDeployCustomObject(t *testing.T) {
	f := setup(t)
	r := f.deploy(objectZip(t), mdapi.DeployOptions{})
	if r.Status != "Succeeded" || len(r.Details.ComponentSuccesses) != 5 {
		t.Fatalf("%+v %+v", r, r.Details)
	}
	const obj = "Compat_P35_Obj__c"
	for _, m := range r.Details.ComponentSuccesses {
		if m.FullName == "package.xml" {
			if m.FileName != "package.xml" || m.ComponentType != "" {
				t.Fatal(m)
			}
		} else if m.FileName != "objects/"+obj+".object" {
			t.Fatal(m)
		}
	}
	s := f.catalog()
	o, err := records.Describe(records.Principal{Catalog: &s, Perms: policytest.Admin()}, obj)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Notes__c", "Colour__c", "RecordTypeId"} {
		found := false
		for _, field := range o.Fields {
			if field.Name == name {
				found = true
			}
		}
		if !found {
			t.Fatal("missing from describe", name)
		}
	}
	var count int
	if err := f.Pool.QueryRow(f.ctx, "select count(*) from sc_setup.record_types where tenant_id=$1 and sobject_type=$2 and developer_name='Normal'", f.tenant, obj).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	checkPrivate := func() {
		t.Helper()
		var access string
		if err := f.Pool.QueryRow(f.ctx, "select internal_access from sc_sharing.object_settings where tenant_id=$1 and object_id=$2", f.tenant, o.ID).Scan(&access); err != nil || access != "None" {
			t.Fatal(access, err)
		}
	}
	checkPrivate()
	r = f.files(map[string]string{"objects/" + obj + ".object": "<CustomObject><sharingModel>ControlledByParent</sharingModel></CustomObject>"})
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	checkPrivate()
	var xml string
	if err := f.Pool.QueryRow(f.ctx, "select xml from sc_setup.metadata_remainders where tenant_id=$1 and type='CustomObject' and full_name=$2", f.tenant, obj).Scan(&xml); err != nil || !strings.Contains(xml, "<sharingModel>ControlledByParent</sharingModel>") {
		t.Fatal(xml, err)
	}
}
func TestDeployLimits(t *testing.T) {
	f := setup(t)
	r := f.deploy(make([]byte, 40894465), mdapi.DeployOptions{})
	if r.Status != "Failed" || !strings.HasPrefix(r.ErrorMessage, "The deployment package is invalid:") {
		t.Fatal(r)
	}
}
func TestDeployCheckOnly(t *testing.T) {
	f := setup(t)
	r := f.deploy(objectZip(t), mdapi.DeployOptions{CheckOnly: true})
	if !r.Success {
		t.Fatal(r, r.Details)
	}
	var n int
	if e := f.Pool.QueryRow(f.ctx, "select count(*) from sc_catalog.objects where tenant_id=$1 and api_name=$2", f.tenant, "Compat_P35_Obj__c").Scan(&n); e != nil || n != 0 {
		t.Fatal(n, e)
	}
}
func invalidFields(t *testing.T) []byte {
	return archive(t, map[string]string{"objects/Account.object": "<CustomObject><fields><fullName>Good__c</fullName><label>Good</label><type>Text</type><length>80</length></fields>\n<fields><fullName>Bad__c</fullName><label>Bad</label><type>NotARealType</type></fields></CustomObject>"})
}
func TestDeployRollbackOnError(t *testing.T) {
	f := setup(t)
	r := f.deploy(invalidFields(t), mdapi.DeployOptions{RollbackOnError: true})
	if r.Status != "Failed" || *r.NumberComponentsDeployed != 0 || len(r.Details.ComponentFailures) != 1 {
		t.Fatal(r, r.Details)
	}
	if _, err := f.catalog().Field("Account", "Good__c"); err == nil {
		t.Fatal("good field survived rollback")
	}
	m := r.Details.ComponentFailures[0]
	if m.FullName != "Account" || m.LineNumber != 2 || m.ColumnNumber == 0 || m.Problem != "Error parsing file: 'NotARealType' is not a valid value for the enum 'FieldType'" {
		t.Fatal(m)
	}
}
func TestDeployPartial(t *testing.T) {
	f := setup(t)
	r := f.deploy(invalidFields(t), mdapi.DeployOptions{})
	if r.Status != "SucceededPartial" {
		t.Fatal(r, r.Details)
	}
	if _, err := f.catalog().Field("Account", "Good__c"); err != nil {
		t.Fatal(err)
	}
}

func keyedObject(fields string) string {
	return `<CustomObject><label>Keyed</label><pluralLabel>Keyeds</pluralLabel><nameField><label>Title</label><type>Text</type></nameField><sharingModel>Private</sharingModel>` + fields + `</CustomObject>`
}

func TestDeployExternalIDAndUniqueFields(t *testing.T) {
	f := setup(t)
	r := f.files(map[string]string{"objects/Keyed__c.object": keyedObject(
		`<fields><fullName>Key__c</fullName><label>Key</label><type>Text</type><length>40</length><externalId>true</externalId><unique>true</unique></fields>` +
			`<fields><fullName>Num__c</fullName><label>Num</label><type>Number</type><precision>10</precision><scale>0</scale><externalId>true</externalId></fields>` +
			`<fields><fullName>Plain__c</fullName><label>Plain</label><type>Text</type><length>40</length></fields>`)})
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	s := f.catalog()
	o, err := records.Describe(records.Principal{Catalog: &s, Perms: policytest.Admin()}, "Keyed__c")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][2]bool{"Key__c": {true, true}, "Num__c": {true, false}, "Plain__c": {false, false}}
	for _, field := range o.Fields {
		if w, ok := want[field.Name]; ok {
			if field.ExternalID != w[0] || field.Unique != w[1] {
				t.Fatalf("%s: externalId=%v unique=%v", field.Name, field.ExternalID, field.Unique)
			}
			delete(want, field.Name)
		}
	}
	if len(want) != 0 {
		t.Fatal("missing from describe", want)
	}
	// The unique index is on the live table only, never the bin table.
	var live, bin int
	if err := f.Pool.QueryRow(f.ctx, `select
		(select count(*) from pg_index where indrelid=$1::regclass and indisunique and not indisprimary),
		(select count(*) from pg_index where indrelid=$2::regclass and indisunique and not indisprimary)`,
		o.TableSQL(), metadata.BinTableSQL(o)).Scan(&live, &bin); err != nil || live != 1 || bin != 0 {
		t.Fatal(live, bin, err)
	}
}

func TestDeployExternalIDDisallowedType(t *testing.T) {
	f := setup(t)
	for _, tc := range []struct{ typ, flag string }{
		{"Phone", "externalId"}, {"Date", "externalId"}, {"Phone", "unique"}, {"Checkbox", "unique"},
	} {
		r := f.files(map[string]string{"objects/Keyed__c.object": keyedObject(
			`<fields><fullName>Bad__c</fullName><label>Bad</label><type>` + tc.typ + `</type><` + tc.flag + `>true</` + tc.flag + `></fields>`)})
		if r.Success || !strings.Contains(fmt.Sprint(r.Details.ComponentFailures), "applies only to") {
			t.Fatal(tc, r.Success, r.ErrorMessage, r.Details.ComponentFailures)
		}
	}
	r := f.files(map[string]string{"objects/Keyed__c.object": keyedObject(
		`<fields><fullName>Mail__c</fullName><label>Mail</label><type>Email</type><unique>true</unique></fields>`)})
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
}
