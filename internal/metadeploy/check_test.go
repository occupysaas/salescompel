package metadeploy

import (
	"archive/zip"
	"bytes"
	"reflect"
	"salescompel/internal/mdapi"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func (f fixture) check(raw []byte) CheckResult {
	f.t.Helper()
	tx, err := f.Pool.BeginTx(f.ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		f.t.Fatal(err)
	}
	defer tx.Rollback(f.ctx)
	r, err := f.Check(f.ctx, tx, f.tenant, "fixture", raw)
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}
func manifestOf(types ...string) string {
	p := mdapi.Package{Version: "65.0"}
	for _, t := range types {
		p.Types = append(p.Types, mdapi.PackageType{Name: t, Members: []string{"*"}})
	}
	return string(p.Marshal())
}
func checked(t *testing.T, r CheckResult, kind, name string) Checked {
	t.Helper()
	for _, c := range r.Components {
		if c.Component.Type == kind && c.Component.FullName == name {
			return c
		}
	}
	t.Fatalf("no %s %s in %+v", kind, name, r.Components)
	return Checked{}
}
func outcomesFiles() map[string]string {
	return map[string]string{
		"package.xml":                           manifestOf("CustomObject", "ApexClass", "Profile", "Layout"),
		"objects/Probe__c.object":               "<CustomObject><label>Probe</label><pluralLabel>Probes</pluralLabel><fields><fullName>Note__c</fullName><label>Note</label><type>Text</type><length>80</length></fields>\n<fields><fullName>Bad__c</fullName><label>Bad</label><type>NotARealType</type></fields></CustomObject>",
		"classes/Example.cls":                   "public class Example {}",
		"classes/Example.cls-meta.xml":          "<ApexClass><apiVersion>65.0</apiVersion><status>Active</status></ApexClass>",
		"profiles/Admin.profile":                "<Profile><objectPermissions><object>Account</object><allowRead>true</allowRead></objectPermissions><loginIpRanges><startAddress>10.0.0.1</startAddress><endAddress>10.0.0.9</endAddress></loginIpRanges><loginHours><mondayStart>480</mondayStart></loginHours><loginHours><mondayEnd>1020</mondayEnd></loginHours></Profile>",
		"objects/Case.object":                   "<CustomObject><validationRules><fullName>Rule</fullName><active>true</active><errorConditionFormula>true</errorConditionFormula></validationRules><fields><fullName>Score__c</fullName><label>Score</label><type>Number</type><formula>1</formula></fields></CustomObject>",
		"objects/Account.object":                "<CustomObject><fields><fullName>Plain__c</fullName><label>Plain</label><type>Text</type><length>40</length></fields></CustomObject>",
		"layouts/Account-Account Layout.layout": "<Layout/>",
	}
}
func TestCheckOutcomes(t *testing.T) {
	f := setup(t)
	r := f.check(archive(t, outcomesFiles()))
	if r.ErrorMessage != "" {
		t.Fatal(r.ErrorMessage)
	}
	if c := checked(t, r, "CustomObject", "Probe__c"); c.Outcome != OutcomeApplied {
		t.Fatalf("%+v", c)
	}
	if c := checked(t, r, "CustomField", "Probe__c.Note__c"); c.Outcome != OutcomeApplied {
		t.Fatalf("%+v", c)
	}
	// Split names the class after its -meta.xml file (Plan 35 behavior).
	if c := checked(t, r, "ApexClass", "Example.cls-meta"); c.Outcome != OutcomeStored {
		t.Fatalf("%+v", c)
	}
	c := checked(t, r, "CustomField", "Probe__c.Bad__c")
	if c.Outcome != OutcomeFailed || len(c.Messages) != 1 || c.Messages[0].Problem != "Error parsing file: 'NotARealType' is not a valid value for the enum 'FieldType'" {
		t.Fatalf("%+v", c)
	}
}
func TestCheckWholeChildren(t *testing.T) {
	f := setup(t)
	r := f.check(archive(t, outcomesFiles()))
	for _, want := range [][2]string{{"CustomObject", "Case"}, {"ValidationRule", "Case.Rule"}, {"CustomField", "Case.Score__c"}} {
		c := checked(t, r, want[0], want[1])
		if c.Outcome != OutcomeStored || c.Component.Node == nil || len(c.Messages) != 1 || c.Messages[0].ProblemType != "Info" {
			t.Fatalf("%+v", c)
		}
	}
	if c := checked(t, r, "ValidationRule", "Case.Rule"); c.Component.Node.Value("active") != "true" || c.Component.Parent != "Case" {
		t.Fatalf("%+v", c)
	}
}
func TestCheckProfileStoredElements(t *testing.T) {
	f := setup(t)
	r := f.check(archive(t, outcomesFiles()))
	c := checked(t, r, "Profile", "Admin")
	if c.Outcome != OutcomeStored || !slices.Equal(c.StoredElements, []string{"loginHours", "loginIpRanges"}) {
		t.Fatalf("%+v", c)
	}
	files := outcomesFiles()
	files["profiles/Admin.profile"] = "<Profile><objectPermissions><object>Account</object><allowRead>true</allowRead></objectPermissions></Profile>"
	r = f.check(archive(t, files))
	if c := checked(t, r, "Profile", "Admin"); c.Outcome != OutcomeApplied || c.StoredElements != nil {
		t.Fatalf("%+v", c)
	}
}
func TestCheckUnpackagedFolder(t *testing.T) {
	f := setup(t)
	files := outcomesFiles()
	nested := map[string]string{}
	for path, data := range files {
		nested["unpackaged/"+path] = data
	}
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for path, data := range nested {
		out, err := w.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = out.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	flat, deep := f.check(archive(t, files)), f.check(b.Bytes())
	if len(flat.Components) < 10 || !reflect.DeepEqual(flat, deep) {
		t.Fatalf("%+v\n%+v", flat, deep)
	}
}
func TestCheckWritesNothing(t *testing.T) {
	f := setup(t)
	count := func() (n int) {
		if err := f.Pool.QueryRow(f.ctx, "select count(*) from sc_setup.metadata_jobs").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return
	}
	before := count()
	files := outcomesFiles()
	files["destructiveChanges.xml"] = string((&mdapi.Package{Types: []mdapi.PackageType{member("Layout", "Account-Account Layout")}}).Marshal())
	r := f.check(archive(t, files))
	if count() != before {
		t.Fatal("metadata_jobs changed")
	}
	deletions := 0
	for _, c := range r.Components {
		if c.Component.FileName == "destructiveChanges.xml" && c.Component.Type == "Layout" && c.Component.FullName == "Account-Account Layout" {
			deletions++
		}
	}
	if deletions != 1 {
		t.Fatalf("%+v", r.Components)
	}
	if _, err := f.catalog().Field("Account", "Plain__c"); err == nil {
		t.Fatal("check applied a field")
	}
}
func TestCheckPackageErrors(t *testing.T) {
	f := setup(t)
	if r := f.check([]byte("not a zip")); !strings.HasPrefix(r.ErrorMessage, "The deployment package is invalid:") || r.Components != nil {
		t.Fatalf("%+v", r)
	}
	if r := f.check(archive(t, map[string]string{"package.xml": manifestOf("Profile"), "profiles/Bad.txt": "<Profile/>"})); r.ErrorMessage != "" || len(r.Components) != 1 || r.Components[0].Outcome != OutcomeFailed || r.Components[0].Component.Type != "Profile" {
		t.Fatalf("%+v", r)
	}
}
func TestDeployUnchanged(t *testing.T) {
	f := setup(t)
	r := f.deploy(archive(t, map[string]string{"objects/Case.object": outcomesFiles()["objects/Case.object"]}), mdapi.DeployOptions{})
	if !r.Success || len(r.Details.ComponentSuccesses) != 2 {
		t.Fatalf("%+v %+v", r, r.Details)
	}
}

// TestOutcomeStoredDefault: a field whose default-value formula alone stays
// stored is applied (the field is created); the stored notice still stores
// and a failure still fails, whatever Info messages come with it.
func TestOutcomeStoredDefault(t *testing.T) {
	info := func(text string) mdapi.DeployMessage {
		return mdapi.DeployMessage{Success: true, ProblemType: "Info", Problem: text}
	}
	for _, c := range []struct {
		ms   []mdapi.DeployMessage
		want Outcome
	}{
		{[]mdapi.DeployMessage{info(defaultStoredText + " Reason.")}, OutcomeApplied},
		{[]mdapi.DeployMessage{info(liveFormulaText), info(defaultStoredText + " Reason.")}, OutcomeApplied},
		{[]mdapi.DeployMessage{info(defaultStoredText)}, OutcomeStored},
		{[]mdapi.DeployMessage{info(defaultStoredText + " Reason."), info(storedText)}, OutcomeStored},
		{[]mdapi.DeployMessage{info(defaultStoredText + " Reason."), {Success: false, Problem: "x"}}, OutcomeFailed},
	} {
		if got := outcome(c.ms); got != c.want {
			t.Errorf("%v: %s, want %s", c.ms, got, c.want)
		}
	}
}
