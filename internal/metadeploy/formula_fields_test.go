package metadeploy

import (
	"strings"
	"testing"

	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
)

func formulaXML(name, typ, formula, extra string) string {
	return fieldXML(name, typ, "<formula>"+formula+"</formula>"+extra)
}

func liveField(s metadata.Snapshot, object, name string) (metadata.Field, bool) {
	f, err := s.Field(object, name)
	return f, err == nil && f.Formula != nil
}

func storedReason(s metadata.Snapshot, object, name string) (string, bool) {
	for _, sf := range s.Stored {
		if sf.Object == object && sf.Name == name {
			return sf.Reason, true
		}
	}
	return "", false
}

// A deployed formula the engine accepts is calculated; later fields of the
// same deploy can read it whatever order the file lists them in.
func TestDeployFormulaFieldsLive(t *testing.T) {
	f := setup(t)
	raw := "<CustomObject>" +
		formulaXML("Double__c", "Number", "Base__c * 2", "<precision>18</precision><scale>2</scale>") +
		formulaXML("Base__c", "Number", "LEN(Name)", "<precision>18</precision><scale>0</scale><formulaTreatBlanksAs>BlankAsBlank</formulaTreatBlanksAs>") +
		"</CustomObject>"
	r := f.files(map[string]string{"objects/Account.object": raw})
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	for _, m := range r.Details.ComponentSuccesses {
		if m.ComponentType == "CustomField" && (m.ProblemType != "Info" || m.Problem != liveFormulaText) {
			t.Fatal(m)
		}
	}
	s := f.catalog()
	double, ok := liveField(s, "Account", "Double__c")
	if !ok || !double.Calculated || double.Createable || double.Updateable || double.Type != "double" || double.Scale != 2 || *double.CalculatedFormula != "Base__c * 2" {
		t.Fatalf("%+v", double)
	}
	if base, ok := liveField(s, "Account", "Base__c"); !ok || base.Formula.BlankAsZero {
		t.Fatalf("%+v", base)
	}
	// An edit replaces the formula.
	r = f.files(map[string]string{"objects/Account.object": "<CustomObject>" + formulaXML("Double__c", "Number", "Base__c * 3", "<precision>18</precision><scale>2</scale>") + "</CustomObject>"})
	if !r.Success {
		t.Fatal(r.Details)
	}
	if double, _ = liveField(f.catalog(), "Account", "Double__c"); *double.CalculatedFormula != "Base__c * 3" {
		t.Fatal(*double.CalculatedFormula)
	}
	// Base__c is read by Double__c: its return type can't change.
	r = f.files(map[string]string{"objects/Account.object": "<CustomObject>" + formulaXML("Base__c", "Text", "Name", "") + "</CustomObject>"})
	if r.Success || !strings.Contains(r.Details.ComponentFailures[0].Problem, "Custom Field - Account.Double__c") {
		t.Fatal(r.Details)
	}
	a, _ := f.retrieve(member("CustomObject", "Account"))
	n, err := mdapi.ParseTree("Account", a.Files["objects/Account.object"])
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, field := range named(n, "fields") {
		if got[field.Value("fullName")] != "" {
			t.Fatal("field retrieved twice", field.Value("fullName"))
		}
		got[field.Value("fullName")] = field.Value("formula")
	}
	if got["Double__c"] != "Base__c * 3" || got["Base__c"] != "LEN(Name)" {
		t.Fatal(got)
	}
}

// A formula error fails the component with the engine's message. A formula
// that only needs a feature a later plan adds is stored with the reason.
func TestDeployFormulaFieldProblems(t *testing.T) {
	f := setup(t)
	r := f.files(map[string]string{"objects/Account.object": "<CustomObject>" + formulaXML("Bad__c", "Number", "Missing__c + 1", "") + "</CustomObject>"})
	if r.Success || len(r.Details.ComponentFailures) != 1 || r.Details.ComponentFailures[0].Problem != "Field Missing__c does not exist. Check spelling." {
		t.Fatal(r.Details)
	}
	if _, stored := storedReason(f.catalog(), "Account", "Bad__c"); stored {
		t.Fatal("refused formula stored")
	}
	r = f.files(map[string]string{"objects/Account.object": "<CustomObject>" + formulaXML("Wrong__c", "Text", "1 + 1", "") + "</CustomObject>"})
	if r.Success || !strings.Contains(r.Details.ComponentFailures[0].Problem, "incompatible with expected data type") {
		t.Fatal(r.Details)
	}
	r = f.files(map[string]string{"objects/Account.object": "<CustomObject>" + formulaXML("Later__c", "Text", "$Label.Later", "") + formulaXML("Clock__c", "Time", "TIMENOW()", "") + "</CustomObject>"})
	if !r.Success {
		t.Fatal(r.Details)
	}
	for _, m := range r.Details.ComponentSuccesses {
		if m.ComponentType == "CustomField" && (m.ProblemType != "Info" || !strings.HasPrefix(m.Problem, storedText+" ")) {
			t.Fatal(m)
		}
	}
	s := f.catalog()
	for _, name := range []string{"Later__c", "Clock__c"} {
		if _, live := liveField(s, "Account", name); live {
			t.Fatal(name, "is live")
		}
		if reason, stored := storedReason(s, "Account", name); !stored || reason == "" {
			t.Fatal(name, "has no reason")
		}
	}
}

// Deleting a formula field removes its definition; deleting a field a
// formula field reads is refused.
func TestDestructiveFormulaField(t *testing.T) {
	f := setup(t)
	raw := "<CustomObject>" + fieldXML("Num__c", "Number", "<precision>18</precision><scale>0</scale>") + formulaXML("Twice__c", "Number", "Num__c * 2", "") + "</CustomObject>"
	if r := f.files(map[string]string{"objects/Account.object": raw}); !r.Success {
		t.Fatal(r.Details)
	}
	r := f.destroy("CustomField", "Account.Num__c")
	if r.Success || r.Details.ComponentFailures[0].Problem != "This custom field is referenced elsewhere in salesforce.com. : Custom Field - Account.Twice__c." {
		t.Fatal(r.Details)
	}
	if r = f.destroy("CustomField", "Account.Twice__c"); !r.Success {
		t.Fatal(r.Details)
	}
	s := f.catalog()
	if _, err := s.Field("Account", "Twice__c"); err == nil {
		t.Fatal("formula field still in the catalog")
	}
	if _, stored := storedReason(s, "Account", "Twice__c"); stored {
		t.Fatal("definition kept")
	}
	if r = f.destroy("CustomField", "Account.Num__c"); !r.Success {
		t.Fatal(r.Details)
	}
}
