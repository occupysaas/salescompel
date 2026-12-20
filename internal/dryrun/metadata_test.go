package dryrun

import (
	"testing"

	"salescompel/internal/mdapi"
	"salescompel/internal/metadeploy"
)

func codes(items []Item) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Type+":"+it.Name+":"+it.Code+":"+string(it.Severity))
	}
	return out
}

func count(items []Item, kind, code string, sev Severity) int {
	n := 0
	for _, it := range items {
		if it.Type == kind && it.Code == code && it.Severity == sev {
			n++
		}
	}
	return n
}

func TestPackageOncePerNamespace(t *testing.T) {
	r := metadeploy.CheckResult{Components: []metadeploy.Checked{
		stored(t, "CustomObject", "acme__X__c", "<CustomObject/>"),
		stored(t, "CustomObject", "acme__Y__c", "<CustomObject/>"),
		stored(t, "ApexClass", "acme__Z", "<ApexClass/>"),
	}}
	v := ClassifyMetadata(r, nil, "", nil)
	if len(v.Items) != 1 {
		t.Fatalf("items = %v", codes(v.Items))
	}
	it := v.Items[0]
	if it.Code != "package-not-run" || it.Severity != Blocker || it.Name != "acme" || it.Rows == nil || *it.Rows != 3 || !v.Package["acme"] {
		t.Fatalf("item = %+v", it)
	}
	v = ClassifyMetadata(r, nil, "acme", nil)
	for _, it := range v.Items {
		if it.Code == "package-not-run" {
			t.Fatalf("own namespace reported: %+v", it)
		}
	}
	if len(v.Package) != 0 {
		t.Fatalf("package = %v", v.Package)
	}
}

func TestNamespaceDetection(t *testing.T) {
	for name, want := range map[string]string{
		"acme__X__c": "acme", "acme__Z": "acme", "Account.acme__F__c": "acme", "Thing__c": "", "Thing__mdt": "",
		"Account.Plain__c": "", "Account-Account Layout": "", "Account": "",
	} {
		if got := namespaceOf(mdapi.Component{Type: "X", FullName: name}); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	if got := namespaceOf(mdapi.Component{Type: "InstalledPackage", FullName: "acme"}); got != "acme" {
		t.Errorf("installed package: %q", got)
	}
}

func TestFailedIsInvalid(t *testing.T) {
	msg := mdapi.DeployMessage{FullName: "Probe", ComponentType: "CustomObject", FileName: "objects/Probe.object", LineNumber: 4, ColumnNumber: 9, Problem: "Error parsing file: unexpected EOF", ProblemType: "Error"}
	r := metadeploy.CheckResult{Components: []metadeploy.Checked{{Component: mdapi.Component{Type: "CustomObject", FullName: "Probe", FileName: "objects/Probe.object"}, Outcome: metadeploy.OutcomeFailed, Messages: []mdapi.DeployMessage{msg}}}}
	v := ClassifyMetadata(r, nil, "", nil)
	if len(v.Items) != 1 {
		t.Fatalf("items = %+v", v.Items)
	}
	it := v.Items[0]
	if it.Classification != Invalid || it.Code != "metadata-invalid" || it.Line == nil || *it.Line != 4 || it.Column == nil || *it.Column != 9 || it.Message != msg.Problem || it.Path != "objects/Probe.object" {
		t.Fatalf("item = %+v", it)
	}
}

func TestPackageErrorIsOneInvalidItem(t *testing.T) {
	v := ClassifyMetadata(metadeploy.CheckResult{ErrorMessage: "The deployment package is invalid: missing package.xml"}, nil, "", nil)
	if len(v.Items) != 1 || v.Items[0].Area != "metadata" || v.Items[0].Classification != Invalid || v.Items[0].Code != "metadata-invalid" || v.Items[0].Message != "The deployment package is invalid: missing package.xml" {
		t.Fatalf("items = %+v", v.Items)
	}
}

func TestCodeComponentsAreClassified(t *testing.T) {
	code := []mdapi.Component{
		{Type: "ApexTrigger", FullName: "T", FileName: "triggers/T.trigger", Node: node(t, "<ApexTrigger><status>Active</status></ApexTrigger>")},
		{Type: "LightningComponentBundle", FullName: "hello", FileName: "lwc/hello"},
		{Type: "StaticResource", FullName: "Logo", FileName: "staticresources/Logo.resource"},
		{Type: "EmailTemplate", FullName: "F/E", FileName: "email/F/E.email"},
	}
	v := ClassifyMetadata(metadeploy.CheckResult{Components: []metadeploy.Checked{}}, code, "", nil)
	want := []string{"ApexTrigger:T:apex-not-run:blocker", "LightningComponentBundle:hello:custom-ui-not-run:blocker", "StaticResource:Logo:asset-stored:warning", "EmailTemplate:F/E:email-template-supported:info"}
	got := codes(v.Items)
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v", got)
		}
	}
}

const accountObject = `<CustomObject>
<validationRules><fullName>NeedsName</fullName><active>true</active></validationRules>
<listViews><fullName>All</fullName><label>All</label></listViews>
<actionOverrides><actionName>View</actionName></actionOverrides>
<actionOverrides><actionName>Edit</actionName></actionOverrides>
<fields><fullName>Industry</fullName><type>Picklist</type></fields>
<fields><fullName>Calc</fullName><type>Number</type><formula>1</formula></fields>
</CustomObject>`

func TestChildrenOfExistingObject(t *testing.T) {
	c := stored(t, "CustomObject", "Account", accountObject)
	c.Outcome = metadeploy.OutcomeApplied
	v := ClassifyMetadata(metadeploy.CheckResult{Components: []metadeploy.Checked{c}}, nil, "", nil)
	if n := count(v.Items, "ValidationRule", "validation-rule-unsupported", Blocker); n != 1 {
		t.Fatalf("items = %v", codes(v.Items))
	}
	if n := count(v.Items, "ListView", "presentation-stored", Warning); n != 1 {
		t.Fatalf("items = %v", codes(v.Items))
	}
	if n := count(v.Items, "ActionOverride", "presentation-stored", Warning); n != 1 {
		t.Fatalf("one item per object expected: %v", codes(v.Items))
	}
	if n := count(v.Items, "CustomField", "formula-not-live", Blocker); n != 1 {
		t.Fatalf("items = %v", codes(v.Items))
	}
	if len(v.Items) != 5 {
		t.Fatalf("plain standard fields must not add items: %v", codes(v.Items))
	}
	if !v.Computed["account.calc"] || v.Computed["account.industry"] {
		t.Fatalf("computed = %v", v.Computed)
	}
	if v.Objects["account"]["industry"].Type != "Picklist" {
		t.Fatalf("objects = %+v", v.Objects)
	}
}

func TestChildrenOfStoredObjectAreNotDuplicated(t *testing.T) {
	c := stored(t, "CustomObject", "Case", `<CustomObject><validationRules><fullName>R</fullName><active>true</active></validationRules></CustomObject>`)
	embedded := stored(t, "ValidationRule", "Case.R", `<validationRules><fullName>R</fullName><active>true</active></validationRules>`)
	v := ClassifyMetadata(metadeploy.CheckResult{Components: []metadeploy.Checked{c, embedded}}, nil, "", func(string) bool { return true })
	if count(v.Items, "ValidationRule", "validation-rule-unsupported", Blocker) != 1 || count(v.Items, "CustomObject", "object-absent", Warning) != 1 || len(v.Items) != 2 {
		t.Fatalf("items = %v", codes(v.Items))
	}
	// Without Check's embedded entry the walk reports the rule itself.
	v = ClassifyMetadata(metadeploy.CheckResult{Components: []metadeploy.Checked{c}}, nil, "", nil)
	if count(v.Items, "ValidationRule", "validation-rule-unsupported", Blocker) != 1 || count(v.Items, "CustomObject", "object-absent", Warning) != 1 {
		t.Fatalf("items = %v", codes(v.Items))
	}
}

func TestFieldDefinitions(t *testing.T) {
	obj := stored(t, "CustomObject", "Probe__c", "<CustomObject/>")
	obj.Outcome = metadeploy.OutcomeApplied
	pick := stored(t, "CustomField", "Probe__c.Stage__c", `<fields><fullName>Stage__c</fullName><type>Picklist</type><length>20</length><valueSet><restricted>true</restricted><valueSetDefinition><value><fullName>A</fullName><isActive>true</isActive></value><value><fullName>B</fullName><isActive>false</isActive></value></valueSetDefinition></valueSet></fields>`)
	pick.Outcome = metadeploy.OutcomeApplied
	num := stored(t, "CustomField", "Probe__c.Amt__c", `<fields><fullName>Amt__c</fullName><type>Number</type><precision>10</precision><scale>2</scale></fields>`)
	num.Outcome = metadeploy.OutcomeApplied
	roll := stored(t, "CustomField", "Probe__c.Sum__c", `<fields><fullName>Sum__c</fullName><type>Summary</type></fields>`)
	loc := stored(t, "CustomField", "Probe__c.Where__c", `<fields><fullName>Where__c</fullName><type>Location</type></fields>`)
	v := ClassifyMetadata(metadeploy.CheckResult{Components: []metadeploy.Checked{obj, pick, num, roll, loc}}, nil, "", nil)
	fs := v.Objects["probe__c"]
	st := fs["stage__c"]
	if st.Type != "Picklist" || st.Length != 20 || !st.Restricted || len(st.Values) != 2 || len(st.Inactive) != 1 || st.Inactive[0] != "B" || st.Stored {
		t.Fatalf("stage = %+v", st)
	}
	if a := fs["amt__c"]; a.Precision != 10 || a.Scale != 2 {
		t.Fatalf("amount = %+v", a)
	}
	if !fs["sum__c"].Stored || !fs["where__c"].Stored {
		t.Fatalf("stored flags: %+v", fs)
	}
	if !v.Computed["probe__c.sum__c"] || !v.Computed["probe__c.where__c"] || v.Computed["probe__c.amt__c"] {
		t.Fatalf("computed = %v", v.Computed)
	}
}

// A custom object's Name column comes from its nameField, so an export of an
// object the metadata would create is not reported as field-absent.
func TestCustomObjectNameFromNameField(t *testing.T) {
	obj := stored(t, "CustomObject", "Probe__c", `<CustomObject><nameField><label>Probe Name</label><type>Text</type></nameField></CustomObject>`)
	obj.Outcome = metadeploy.OutcomeApplied
	auto := stored(t, "CustomObject", "Auto__c", `<CustomObject><nameField><label>No</label><type>AutoNumber</type></nameField></CustomObject>`)
	auto.Outcome = metadeploy.OutcomeApplied
	none := stored(t, "CustomObject", "None__c", "<CustomObject/>")
	none.Outcome = metadeploy.OutcomeApplied
	v := ClassifyMetadata(metadeploy.CheckResult{Components: []metadeploy.Checked{obj, auto, none}}, nil, "", nil)
	if n := v.Objects["probe__c"]["name"]; n.Name != "Name" || n.Type != "Text" || n.Length != 80 {
		t.Fatalf("Text name = %+v", n)
	}
	if n := v.Objects["auto__c"]["name"]; n.Type != "AutoNumber" {
		t.Fatalf("AutoNumber name = %+v", n)
	}
	if _, ok := v.Objects["none__c"]["name"]; ok {
		t.Fatal("an object without a nameField got a Name")
	}
}

// classifyZip runs SplitCode and the engine's manifest filter, then builds a
// CheckResult the way Check does for failures.
func classifyZip(t *testing.T, files map[string]string) MetadataView {
	t.Helper()
	rest, code, err := SplitCode(zipOf(t, files))
	if err != nil {
		t.Fatal(err)
	}
	a, err := mdapi.ReadZip(rest, mdapi.DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	comps, failures, invalid := metadeploy.Components(a)
	r := metadeploy.CheckResult{ErrorMessage: invalid, Components: []metadeploy.Checked{}}
	for _, m := range failures {
		r.Components = append(r.Components, metadeploy.Checked{Component: mdapi.Component{Type: m.ComponentType, FullName: m.FullName, FileName: m.FileName}, Outcome: metadeploy.OutcomeFailed, Messages: []mdapi.DeployMessage{m}})
	}
	for _, c := range comps {
		r.Components = append(r.Components, metadeploy.Checked{Component: c, Outcome: metadeploy.OutcomeStored})
	}
	return ClassifyMetadata(r, code, "", nil)
}

func narrowManifest(kind string) string {
	return `<?xml version="1.0" encoding="UTF-8"?><Package xmlns="http://soap.sforce.com/2006/04/metadata"><types><members>*</members><name>` + kind + `</name></types><version>65.0</version></Package>`
}

func TestNarrowManifestDoesNotHideFiles(t *testing.T) {
	v := classifyZip(t, map[string]string{
		"package.xml":            narrowManifest("ValidationRule"),
		"objects/Account.object": accountObject,
	})
	if count(v.Items, "ValidationRule", "validation-rule-unsupported", Blocker) != 1 {
		t.Fatalf("items = %v", codes(v.Items))
	}
	v = classifyZip(t, map[string]string{
		"package.xml":                narrowManifest("WorkflowRule"),
		"workflows/Account.workflow": "<Workflow><rules><fullName>On</fullName><active>true</active></rules></Workflow>",
	})
	if count(v.Items, "Workflow", "automation-inactive", Blocker) != 1 {
		t.Fatalf("items = %v", codes(v.Items))
	}
	v = classifyZip(t, map[string]string{
		"package.xml":     narrowManifest("ValidationRule"),
		"misc/readme.bin": "not xml \x00",
	})
	if len(v.Items) != 1 || v.Items[0].Code != "type-not-reviewed" || v.Items[0].Severity != Blocker || v.Items[0].Name != "misc/readme.bin" || v.Items[0].Path != "misc/readme.bin" {
		t.Fatalf("items = %+v", v.Items)
	}
}

func TestDamagedXMLStaysForPlan35(t *testing.T) {
	for _, file := range []string{"objects/Account.object", "layouts/Account-Account Layout.layout", "workflows/Account.workflow"} {
		v := classifyZip(t, map[string]string{
			"package.xml": narrowManifest("ValidationRule"),
			file:          "<CustomObject>\n  <label>x</lbl>\n</CustomObject>",
		})
		if len(v.Items) != 1 {
			t.Fatalf("%s: items = %+v", file, v.Items)
		}
		it := v.Items[0]
		if it.Code != "metadata-invalid" || it.Classification != Invalid || it.Path != file || it.Line == nil || it.Column == nil || *it.Line != 2 {
			t.Fatalf("%s: item = %+v", file, it)
		}
	}
	v := classifyZip(t, map[string]string{"package.xml": narrowManifest("X"), "misc/readme.bin": "binary \x00"})
	if len(v.Items) != 1 || v.Items[0].Code != "type-not-reviewed" {
		t.Fatalf("items = %+v", v.Items)
	}
}

func TestUntypableXMLIsReported(t *testing.T) {
	v := classifyZip(t, map[string]string{"package.xml": narrowManifest("X"), "misc/readme": "<Readme><broken"})
	if len(v.Items) != 1 || v.Items[0].Code != "type-not-reviewed" || v.Items[0].Name != "misc/readme" {
		t.Fatalf("items = %+v", v.Items)
	}
}

func TestRootLevelFileIsReported(t *testing.T) {
	v := classifyZip(t, map[string]string{"package.xml": narrowManifest("X"), "notes.xml": "<Notes/>"})
	if len(v.Items) != 1 || v.Items[0].Code != "type-not-reviewed" || v.Items[0].Name != "notes.xml" || v.Items[0].Severity != Blocker {
		t.Fatalf("items = %+v", v.Items)
	}
}
