package metadeploy

import (
	"fmt"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"strings"
	"testing"
)

func (f fixture) catalog() metadata.Snapshot {
	f.t.Helper()
	tx, e := f.Pool.Begin(f.ctx)
	if e != nil {
		f.t.Fatal(e)
	}
	defer tx.Rollback(f.ctx)
	s, e := metadata.Load(f.ctx, tx, f.tenant)
	if e != nil {
		f.t.Fatal(e)
	}
	return s
}
func (f fixture) files(files map[string]string) mdapi.DeployResult {
	return f.deploy(archive(f.t, files), mdapi.DeployOptions{RollbackOnError: true})
}
func fieldXML(name, kind, extra string) string {
	return fmt.Sprintf("<fields><fullName>%s</fullName><label>Example</label><type>%s</type>%s</fields>", name, kind, extra)
}
func TestDeployStoredTypes(t *testing.T) {
	f := setup(t)
	raw := "<CustomObject>" + fieldXML("Value__c", "Number", "<formula>1</formula>") + fieldXML("Link__c", "ExternalLookup", "") + "</CustomObject>"
	files := map[string]string{"objects/Account.object": raw, "objects/Setting__c.object": "<CustomObject><customSettingsType>List</customSettingsType></CustomObject>", "objects/Notes__mdt.object": "<CustomObject/>", "labels/CustomLabels.labels": "<CustomLabels/>", "objectTranslations/Account-en_US.objectTranslation": "<CustomObjectTranslation/>"}
	r := f.files(files)
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	n := 0
	for _, m := range r.Details.ComponentSuccesses {
		if m.ProblemType == "Info" {
			if m.Problem != storedText && (m.FullName != "Account.Value__c" || m.Problem != liveFormulaText) {
				t.Fatal(m)
			}
			n++
		}
	}
	if n != 6 {
		t.Fatal(r.Details)
	}
	if len(f.catalog().Stored) != 2 {
		t.Fatal(f.catalog().Stored)
	}
}
func TestDeployStandardObject(t *testing.T) {
	f := setup(t)
	before := f.catalog()
	account, _ := before.Object("Account")
	r := f.files(map[string]string{"objects/Account.object": "<CustomObject><label>Renamed</label><pluralLabel>Renamed</pluralLabel><enableHistory>true</enableHistory><fields><fullName>Name</fullName></fields>" + fieldXML("Notes__c", "Text", "<length>80</length>") + "</CustomObject>"})
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	s := f.catalog()
	o, e := s.Object("Account")
	if e != nil || !o.Standard {
		t.Fatal(o, e)
	}
	if _, e = s.Field("Account", "Notes__c"); e != nil {
		t.Fatal(e)
	}
	if o.ID != account.ID || o.Label != account.Label || o.PluralLabel != account.PluralLabel || o.Label == "Renamed" {
		t.Fatal("Account changed", account.Label, o.Label)
	}
	var accounts int
	if e = f.Pool.QueryRow(f.ctx, "select count(*) from sc_catalog.objects where tenant_id=$1 and api_name='Account'", f.tenant).Scan(&accounts); e != nil || accounts != 1 || len(s.Objects) != len(before.Objects) {
		t.Fatal(accounts, e, len(s.Objects), len(before.Objects))
	}
	for _, m := range r.Details.ComponentSuccesses {
		if m.ComponentType == "CustomObject" && (m.Created || m.Deleted) {
			t.Fatal(m)
		}
	}
	var xml string
	if e = f.Pool.QueryRow(f.ctx, "select xml from sc_setup.metadata_remainders where tenant_id=$1 and type='CustomObject'", f.tenant).Scan(&xml); e != nil || !strings.Contains(xml, "enableHistory") || !strings.Contains(xml, "<fullName>Name</fullName>") {
		t.Fatal(xml, e)
	}
}
func TestDeployUnsupportedChange(t *testing.T) {
	f := setup(t)
	if r := f.deploy(objectZip(t), mdapi.DeployOptions{}); !r.Success {
		t.Fatal(r)
	}
	r := f.files(map[string]string{"objects/Compat_P35_Obj__c.object": "<CustomObject>" + fieldXML("Notes__c", "Text", "<length>120</length>") + "</CustomObject>"})
	if r.Status != "Failed" || r.Details.ComponentFailures[0].Problem != "SalesCompel cannot change length on an existing field yet" {
		t.Fatal(r, r.Details)
	}
}
func TestDeployDestructive(t *testing.T) {
	f := setup(t)
	if r := f.deploy(objectZip(t), mdapi.DeployOptions{}); !r.Success {
		t.Fatal(r)
	}
	del := func(typ, name string) mdapi.DeployResult {
		return f.files(map[string]string{"destructiveChangesPost.xml": "<Package><types><members>Compat_P35_Obj__c." + name + "</members><name>" + typ + "</name></types></Package>"})
	}
	r := del("CustomField", "Notes__c")
	if !r.Success {
		t.Fatal(r, r.Details)
	}
	r = del("CustomField", "Notes__c")
	if !r.Success || r.Details.ComponentSuccesses[0].ProblemType != "Warning" {
		t.Fatal(r, r.Details)
	}
	s := f.catalog()
	o, _ := s.Object("Compat_P35_Obj__c")
	field, _ := s.Field(o.Name, "RecordTypeId")
	_, e := f.Pool.Exec(f.ctx, "insert into "+o.TableSQL()+"(tenant_id,id,name,owner_id,"+pgx.Identifier{field.Column}.Sanitize()+") select tenant_id,'a00000000000001AAA','test','005000000000001AAA',id from sc_setup.record_types where tenant_id=$1", f.tenant)
	if e != nil {
		t.Fatal(e)
	}
	r = del("RecordType", "Normal")
	if r.Status != "Failed" || r.Details.ComponentFailures[0].Problem != "This record type is in use and can't be deleted" {
		t.Fatal(r, r.Details)
	}
}

func TestDeployRepeat(t *testing.T) {
	f := setup(t)
	z := objectZip(t)
	for i := 0; i < 2; i++ {
		r := f.deploy(z, mdapi.DeployOptions{})
		if !r.Success {
			t.Fatal(r, r.Details)
		}
		if i == 1 {
			for _, m := range r.Details.ComponentSuccesses {
				if m.Changed || m.Created {
					t.Fatal(m)
				}
			}
		}
	}
}

func TestDeployManifestFieldSelection(t *testing.T) {
	f := setup(t)
	xml := "<CustomObject>" + fieldXML("Chosen__c", "Text", "<length>80</length>") + fieldXML("Other__c", "Text", "<length>80</length>") + "</CustomObject>"
	files := map[string]string{"objects/Account.object": xml, "package.xml": "<Package><types><members>Account.Chosen__c</members><name>CustomField</name></types></Package>"}
	r := f.files(files)
	if !r.Success || *r.NumberComponentsTotal != 1 {
		t.Fatal(r, r.Details)
	}
	s := f.catalog()
	if _, e := s.Field("Account", "Other__c"); e == nil {
		t.Fatal("unlisted field applied")
	}
}

func TestDeployReplaceStoredField(t *testing.T) {
	f := setup(t)
	const path = "objects/Account.object"
	raw := "<CustomObject>" + fieldXML("Value__c", "Number", "<formula>1</formula>") + "</CustomObject>"
	if r := f.files(map[string]string{path: raw}); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	r := f.files(map[string]string{
		"destructiveChangesPre.xml": "<Package><types><members>Account.Value__c</members><name>CustomField</name></types></Package>",
		path:                        "<CustomObject>" + fieldXML("Value__c", "Text", "<length>80</length>") + "</CustomObject>",
	})
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	if _, err := f.catalog().Field("Account", "Value__c"); err != nil {
		t.Fatal(err)
	}
}
