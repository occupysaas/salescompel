package dryrun

import (
	"strings"
	"testing"

	"salescompel/internal/fieldtype"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/metadeploy"
	"salescompel/internal/validation"
)

func TestDryRunRuleCells(t *testing.T) {
	for _, tc := range []struct {
		kind fieldtype.Kind
		raw  string
		want any
		ok   bool
	}{
		{fieldtype.Number, "1.25", "1.25", true}, {fieldtype.Number, "too many", nil, false}, {fieldtype.Date, "2026-02-29", nil, false}, {fieldtype.Date, "2024-02-29", "2024-02-29", true}, {fieldtype.DateTime, "2026-12-01T16:00:00-0500", "2026-12-01T21:00:00Z", true}, {fieldtype.Checkbox, "0", false, true}, {fieldtype.Checkbox, "true", true, true}, {fieldtype.Checkbox, "maybe", nil, false}, {fieldtype.Number, "", nil, true},
	} {
		f := metadata.Field{Options: metadata.Options{Kind: tc.kind}, Precision: 18, Scale: 2}
		got, ok := ruleCell(f, catalogRule(f), tc.raw)
		if ok != tc.ok || ok && got != tc.want {
			t.Errorf("%s %q got %v %v", tc.kind, tc.raw, got, ok)
		}
	}
}

func TestDryRunNewParentUnavailable(t *testing.T) {
	target := Target{Meta: MetadataView{Objects: map[string]FieldSet{
		"child__c":  {"parent__c": {Name: "Parent__c", Type: "Lookup", ReferenceTo: "Parent__c"}},
		"parent__c": {"name": {Name: "Name", Type: "Text"}},
	}}}
	snap := target.ruleSnapshot()
	c, p := validation.Check(&snap, validation.Rule{Object: "Child__c", Formula: "Parent__r.Name = 'Example'"})
	if len(p) > 0 {
		t.Fatal(p)
	}
	if exportTestable(c) {
		t.Fatal("a parent read can't be tested against the export")
	}
}

func TestDryRunRuleClearsDeployPosition(t *testing.T) {
	c := stored(t, "ValidationRule", "Account.R", "<validationRules><fullName>R</fullName><active>true</active><errorConditionFormula>$Profile.Name = 'x'</errorConditionFormula></validationRules>")
	c.Outcome = metadeploy.OutcomeFailed
	c.Messages = []mdapi.DeployMessage{{Problem: "deploy refused", LineNumber: 4, ColumnNumber: 9}}
	target := Target{Catalog: loadSnapshot(t), Meta: ClassifyMetadata(metadeploy.CheckResult{Components: []metadeploy.Checked{c}}, nil, "", nil)}
	if it := target.Meta.Items[0]; it.Line == nil || it.Column == nil {
		t.Fatalf("deploy position missing: %+v", it)
	}
	snap := target.ruleSnapshot()
	target.compileRules(&snap)
	it := target.Meta.Items[0]
	if it.Code != "validation-rule-unsupported" || it.Line != nil || it.Column != nil || it.Message == "deploy refused" {
		t.Fatalf("item = %+v", it)
	}
}

func TestDryRunGlobalRuleSkipped(t *testing.T) {
	c := stored(t, "ValidationRule", "Account.R", "<validationRules><fullName>R</fullName><active>true</active><errorConditionFormula>$User.IsActive</errorConditionFormula><errorMessage>Active</errorMessage></validationRules>")
	catalog := loadSnapshot(t)
	for _, o := range metadata.SetupObjects() {
		if o.Name == "User" {
			catalog.Objects = append(catalog.Objects, o)
		}
	}
	target := Target{Catalog: catalog, Meta: ClassifyMetadata(metadeploy.CheckResult{Components: []metadeploy.Checked{c}}, nil, "", nil)}
	snap := target.ruleSnapshot()
	groups := target.compileRules(&snap)
	it := target.Meta.Items[0]
	if len(groups) != 0 || it.Classification != Supported || it.Severity != Info || it.Code != "" || it.Message != "This rule can't be tested against the export." {
		t.Fatalf("groups = %v, item = %+v", groups, it)
	}
	checked, p := validation.Check(&snap, validation.Rule{Object: "Account", Formula: "$User.IsActive"})
	if len(p) > 0 || !checked.ReadsUser || exportTestable(checked) {
		t.Fatal(p, checked)
	}
}

func TestDryRunSetupObjectRuleUnsupported(t *testing.T) {
	c := stored(t, "ValidationRule", "User.R", "<validationRules><fullName>R</fullName><active>true</active><errorConditionFormula>ISNEW()</errorConditionFormula><errorMessage>New</errorMessage></validationRules>")
	catalog := loadSnapshot(t)
	catalog.Objects = append(catalog.Objects, metadata.Object{Name: "User", Fields: []metadata.Field{{Name: "Id", Column: "id", Options: metadata.Options{Kind: fieldtype.Id}}}})
	target := Target{Catalog: catalog, Meta: ClassifyMetadata(metadeploy.CheckResult{Components: []metadeploy.Checked{c}}, nil, "", nil)}
	snap := target.ruleSnapshot()
	target.compileRules(&snap)
	it := target.Meta.Items[0]
	if it.Code != "validation-rule-unsupported" || it.Severity != Blocker || it.Classification != Unsupported || !strings.HasSuffix(it.Message, " Validation rules on setup objects aren't enforced yet.") {
		t.Fatalf("item = %+v", it)
	}
}
