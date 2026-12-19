package metadeploy

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/fieldtype"
	"salescompel/internal/formula"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
)

func defaultOf(t *testing.T, s metadata.Snapshot, name string) metadata.Field {
	t.Helper()
	f, err := s.Field("Account", name)
	if err != nil {
		t.Fatal(name, err)
	}
	return f
}

// retrievedField is Account's field node name in a retrieve of Account.
func (f fixture) retrievedField(name string) *mdapi.Node {
	f.t.Helper()
	a, _ := f.retrieve(member("CustomObject", "Account"))
	n, err := mdapi.ParseTree("Account", a.Files["objects/Account.object"])
	if err != nil {
		f.t.Fatal(err)
	}
	for _, c := range named(n, "fields") {
		if c.Value("fullName") == name {
			return c
		}
	}
	f.t.Fatal("not retrieved", name)
	return nil
}

func (f fixture) accountFields(fields ...string) mdapi.DeployResult {
	f.t.Helper()
	return f.files(map[string]string{"objects/Account.object": "<CustomObject>" + strings.Join(fields, "") + "</CustomObject>"})
}

func picklistXML(name, values, extra string) string {
	return fieldXML(name, "Picklist", "<valueSet><valueSetDefinition>"+values+"</valueSetDefinition></valueSet>"+extra)
}

func valueXML(name string, def bool) string {
	d := "false"
	if def {
		d = "true"
	}
	return "<value><fullName>" + name + "</fullName><default>" + d + "</default></value>"
}

// defaultValue becomes a default formula on every type but Checkbox; it is
// stored, shown in the catalog and returned on retrieve, and a redeploy
// changes or drops it.
func TestDeployDefaultFormulas(t *testing.T) {
	f := setup(t)
	r := f.accountFields(
		fieldXML("When__c", "Date", "<defaultValue>TODAY()+7</defaultValue>"),
		fieldXML("Mail__c", "Email", "<defaultValue>$User.Email</defaultValue>"),
		picklistXML("Stage__c", valueXML("A", false)+valueXML("New", false), `<defaultValue>"New"</defaultValue>`),
	)
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	for _, m := range r.Details.ComponentSuccesses {
		if strings.HasPrefix(m.Problem, defaultStoredText) {
			t.Fatal(m)
		}
	}
	s := f.catalog()
	for name, want := range map[string]string{"When__c": "TODAY()+7", "Mail__c": "$User.Email", "Stage__c": `"New"`} {
		fl := defaultOf(t, s, name)
		if fl.DefaultValueFormula == nil || *fl.DefaultValueFormula != want || !fl.DefaultedOnCreate || fl.DefaultReason != "" {
			t.Fatalf("%s: %+v", name, fl)
		}
	}
	if got := f.retrievedField("When__c").Value("defaultValue"); got != "TODAY()+7" {
		t.Fatalf("retrieved %q", got)
	}
	if r = f.accountFields(fieldXML("When__c", "Date", "<defaultValue>TODAY()+1</defaultValue>")); !r.Success {
		t.Fatal(r.Details)
	}
	if fl := defaultOf(t, f.catalog(), "When__c"); fl.DefaultValueFormula == nil || *fl.DefaultValueFormula != "TODAY()+1" {
		t.Fatalf("changed: %+v", fl)
	}
	if r = f.accountFields(fieldXML("When__c", "Date", "")); !r.Success {
		t.Fatal(r.Details)
	}
	if fl := defaultOf(t, f.catalog(), "When__c"); fl.DefaultValueFormula != nil || fl.DefaultedOnCreate {
		t.Fatalf("dropped: %+v", fl)
	}
	if n := f.retrievedField("When__c"); n.Child("defaultValue") != nil {
		t.Fatal("a dropped default is retrieved", n.Value("defaultValue"))
	}
}

// A redeploy can't put a default formula on a field that takes none: a
// LongTextArea, or a standard field.
func TestDeployDefaultFormulaRefusedFields(t *testing.T) {
	f := setup(t)
	notes := "<length>1000</length><visibleLines>3</visibleLines>"
	if r := f.accountFields(fieldXML("Notes__c", "LongTextArea", notes)); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	r := f.accountFields(fieldXML("Notes__c", "LongTextArea", notes+`<defaultValue>"x"</defaultValue>`))
	if r.Success || len(r.Details.ComponentFailures) != 1 || !strings.Contains(r.Details.ComponentFailures[0].Problem, "does not apply") {
		t.Fatal(r.Details)
	}
	// A standard field stays part of its CustomObject component (mdapi.Split
	// makes a CustomField only of a __c field), so its default is never set.
	if r = f.accountFields(fieldXML("Phone", "Phone", `<defaultValue>"1"</defaultValue>`)); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	if fl := defaultOf(t, f.catalog(), "Phone"); fl.DefaultValueFormula != nil {
		t.Fatalf("%+v", fl)
	}
}

// A standard field's CustomField component (a source-format file) with a
// defaultValue is updated as before: the default is reported as not stored,
// the component stays applied and the field's default formula is unchanged.
func TestDeployDefaultValueOnStandardField(t *testing.T) {
	f := setup(t)
	n, err := mdapi.ParseTree("Account.Phone", []byte(`<fields><fullName>Phone</fullName><type>Phone</type><defaultValue>"1"</defaultValue></fields>`))
	if err != nil {
		t.Fatal(err)
	}
	c := mdapi.Component{Type: "CustomField", FullName: "Account.Phone", FileName: "objects/Account.object", Parent: "Account", Node: n}
	ms, step := field(f.ctx, &Snapshot{Snapshot: f.catalog()}, c)
	if step == nil || len(ms) != 1 || !ms[0].Success || ms[0].ProblemType != "Info" || ms[0].Problem != defaultIgnoredText {
		t.Fatal(ms, step)
	}
	if got := outcome(ms); got != OutcomeApplied {
		t.Fatal(got)
	}
	if got := DefaultStored(Checked{Component: c, Outcome: OutcomeApplied, Messages: ms}); got != "" {
		t.Fatal("an ignored default is reported as stored", got)
	}
	f.rdOwner(func(tx pgx.Tx) error {
		_, _, err := step.Apply(f.ctx, tx)
		return err
	})
	if fl := defaultOf(t, f.catalog(), "Phone"); fl.DefaultValueFormula != nil {
		t.Fatalf("%+v", fl)
	}
}

// A multi-select picklist takes no default formula: its defaultValue names
// the default value, as before Plan 64, and a redeploy keeps it.
func TestDeployMultiselectDefaultValue(t *testing.T) {
	f := setup(t)
	tags := fieldXML("Tags__c", "MultiselectPicklist", "<valueSet><valueSetDefinition>"+valueXML("A", false)+valueXML("B", false)+"</valueSetDefinition></valueSet><defaultValue>B</defaultValue>")
	for range 2 {
		if r := f.accountFields(tags); !r.Success {
			t.Fatal(r.ErrorMessage, r.Details)
		}
		fl := defaultOf(t, f.catalog(), "Tags__c")
		if fl.DefaultValueFormula != nil || len(fl.PicklistValues) != 2 || fl.PicklistValues[0].DefaultValue || !fl.PicklistValues[1].DefaultValue {
			t.Fatalf("%+v", fl)
		}
	}
}

// The catalog owns defaultValue on retrieve: a remainder that still holds
// one the catalog dropped does not bring it back.
func TestRetrieveStaleDefaultValue(t *testing.T) {
	f := setup(t)
	if r := f.accountFields(fieldXML("When__c", "Date", "<defaultValue>TODAY()+7</defaultValue>")); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	f.rdOwner(func(tx pgx.Tx) error {
		_, err := metadata.UpdateFieldDefaultFormulaTx(f.ctx, tx, f.tenant, "Account", "When__c", nil)
		return err
	})
	if xml, ok := f.remainder("CustomField", "Account.When__c"); !ok || !strings.Contains(xml, "<defaultValue>") {
		t.Fatal("remainder is not stale", ok, xml)
	}
	if fl := defaultOf(t, f.catalog(), "When__c"); fl.DefaultValueFormula != nil {
		t.Fatalf("%+v", fl)
	}
	if n := f.retrievedField("When__c"); n.Child("defaultValue") != nil {
		t.Fatal("a stale default is retrieved", n.Value("defaultValue"))
	}
}

// A picklist's value-set default stays a value default, not a formula.
func TestDeployPicklistValueSetDefault(t *testing.T) {
	f := setup(t)
	if r := f.accountFields(picklistXML("Kind__c", valueXML("A", true)+valueXML("B", false), "")); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	fl := defaultOf(t, f.catalog(), "Kind__c")
	if fl.DefaultValueFormula != nil || len(fl.PicklistValues) != 2 || fl.PicklistValues[0].Value != "A" || !fl.PicklistValues[0].DefaultValue || fl.PicklistValues[1].DefaultValue {
		t.Fatalf("%+v", fl)
	}
}

// A formula error fails the component with the engine's message; a default
// that needs a feature a later plan adds is stored with the reason.
func TestDeployDefaultFormulaProblems(t *testing.T) {
	f := setup(t)
	r := f.accountFields(fieldXML("Bad__c", "Date", "<defaultValue>TODAY(</defaultValue>"))
	if r.Success || len(r.Details.ComponentFailures) != 1 {
		t.Fatal(r.Details)
	}
	s := f.catalog()
	src := "TODAY("
	_, problems := formula.CompileDefault(&s, "Account", metadata.Field{Name: "Bad__c", Options: metadata.Options{Kind: fieldtype.Date}, DefaultValueFormula: &src})
	got := r.Details.ComponentFailures[0].Problem
	if len(problems) == 0 || got != ruleProblemText(problems[0]) || !strings.Contains(got, problems[0].Message) {
		t.Fatalf("%q, engine %v", got, problems)
	}
	if _, err := s.Field("Account", "Bad__c"); err == nil {
		t.Fatal("refused field created")
	}
	later := fieldXML("Later__c", "Text", "<length>80</length><defaultValue>GEOLOCATION(1,2)</defaultValue>")
	infoOf := func(r mdapi.DeployResult) string {
		t.Helper()
		if !r.Success {
			t.Fatal(r.ErrorMessage, r.Details)
		}
		for _, m := range r.Details.ComponentSuccesses {
			if m.FullName == "Account.Later__c" {
				if m.ProblemType != "Info" || !strings.HasPrefix(m.Problem, defaultStoredText+" ") {
					t.Fatal(m)
				}
				return strings.TrimPrefix(m.Problem, defaultStoredText+" ")
			}
		}
		t.Fatal("no message for Account.Later__c", r.Details)
		return ""
	}
	told := infoOf(f.accountFields(later))
	reason := defaultOf(t, f.catalog(), "Later__c").DefaultReason
	if reason == "" || reason != told {
		t.Fatalf("catalog %q, deploy %q", reason, told)
	}
	// A second load is a cache hit with the same reason.
	if again := defaultOf(t, f.catalog(), "Later__c").DefaultReason; again != reason {
		t.Fatalf("%q then %q", reason, again)
	}
	// A redeploy of the unchanged default still says why it is not applied.
	if again := infoOf(f.accountFields(later)); again != reason {
		t.Fatal(again)
	}
}
