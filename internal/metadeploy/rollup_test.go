package metadeploy

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
)

// rdFixture adds Master__c and Detail__c with its master-detail Master__c,
// the Number(18,2) Amount__c, the Text Kind__c and the Date Due__c.
func rdFixture(t *testing.T) fixture {
	f := setup(t)
	f.rdOwner(func(tx pgx.Tx) error {
		for _, name := range []string{"Master", "Detail"} {
			if _, err := metadata.CreateObjectTx(f.ctx, tx, f.tenant, metadata.ObjectInput{Name: name + "__c", Label: name, PluralLabel: name + "s"}); err != nil {
				return err
			}
		}
		return nil
	})
	f.rdCreate(
		metadata.FieldInput{Object: "Detail__c", Name: "Master__c", Label: "Master", Type: "MasterDetail", ReferenceTo: "Master__c"},
		metadata.FieldInput{Object: "Detail__c", Name: "Amount__c", Label: "Amount", Type: "Number", Precision: 18, Scale: 2},
		metadata.FieldInput{Object: "Detail__c", Name: "Kind__c", Label: "Kind", Type: "Text", Length: 40},
		metadata.FieldInput{Object: "Detail__c", Name: "Due__c", Label: "Due", Type: "Date"},
	)
	return f
}

// rdOwner runs fn in one owner transaction and bumps the revision.
func (f fixture) rdOwner(fn func(tx pgx.Tx) error) {
	f.t.Helper()
	err := metadata.OwnerTx(f.ctx, f.Pool, f.tenant, func(tx pgx.Tx) error {
		if err := fn(tx); err != nil {
			return err
		}
		return metadata.BumpRevisionTx(f.ctx, tx, f.tenant)
	})
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f fixture) rdCreate(ins ...metadata.FieldInput) {
	f.t.Helper()
	f.rdOwner(func(tx pgx.Tx) error {
		for _, in := range ins {
			if _, err := metadata.CreateFieldTx(f.ctx, tx, f.tenant, in); err != nil {
				return fmt.Errorf("%s.%s: %w", in.Object, in.Name, err)
			}
		}
		return nil
	})
}

func rdEl(tag, text string) string { return "<" + tag + ">" + text + "</" + tag + ">" }

// rdSummary is the XML of a Summary field; members follow its type.
func rdSummary(name, label string, members ...string) string {
	return "<fields>" + rdEl("fullName", name) + rdEl("label", label) + rdEl("type", "Summary") + strings.Join(members, "") + "</fields>"
}

// rdRollup is a Summary field with its foreign key and operation.
func rdRollup(name, fk, op string, members ...string) string {
	return rdSummary(name, name, append([]string{rdEl("summaryForeignKey", fk), rdEl("summaryOperation", op)}, members...)...)
}

// rdTotal is Master__c.Total__c over Detail__c.
func rdTotal(op string, members ...string) string {
	return rdSummary("Total__c", "Total", append([]string{rdEl("summaryForeignKey", "Detail__c.Master__c"), rdEl("summaryOperation", op)}, members...)...)
}

func rdSum(field string) string { return rdEl("summarizedField", field) }

func rdFilter(field, op, value string) string {
	return "<summaryFilterItems>" + rdEl("field", field) + rdEl("operation", op) + rdEl("value", value) + "</summaryFilterItems>"
}

func rdObject(fields ...string) string {
	return "<CustomObject>" + strings.Join(fields, "") + "</CustomObject>"
}

// rdNewObject is the XML of a new custom object with a text name.
func rdNewObject(label, sharing string, fields ...string) string {
	return "<CustomObject>" + rdEl("label", label) + rdEl("pluralLabel", label+"s") +
		"<nameField><label>Name</label><type>Text</type></nameField>" + rdEl("sharingModel", sharing) + strings.Join(fields, "") + "</CustomObject>"
}

func rdMasterDetail(name, to, relationship string) string {
	return "<fields>" + rdEl("fullName", name) + rdEl("label", "Parent") + rdEl("type", "MasterDetail") + rdEl("referenceTo", to) + rdEl("relationshipName", relationship) + "</fields>"
}

func rdFormula(name string) string {
	return "<fields>" + rdEl("fullName", name) + rdEl("label", "Calc") + rdEl("type", "Number") + "<precision>18</precision><scale>2</scale><formula>1</formula></fields>"
}

// rdMessage is the deploy message of the CustomField fullName.
func rdMessage(t *testing.T, r mdapi.DeployResult, fullName string) mdapi.DeployMessage {
	t.Helper()
	for _, m := range slices.Concat(r.Details.ComponentSuccesses, r.Details.ComponentFailures) {
		if m.ComponentType == "CustomField" && m.FullName == fullName {
			return m
		}
	}
	t.Fatalf("no message for %s: %+v", fullName, r.Details)
	return mdapi.DeployMessage{}
}

// rdLive returns the live roll-up object.field.
func (f fixture) rdLive(object, field string) metadata.Field {
	f.t.Helper()
	fl, err := f.catalog().Field(object, field)
	if err != nil || fl.Options.Summary == nil || !fl.Calculated {
		f.t.Fatalf("%s.%s is not a live roll-up: %+v %v", object, field, fl, err)
	}
	return fl
}

// rdStored reports a stored RollupSummary definition object.field.
func (f fixture) rdStored(object, field string) bool {
	f.t.Helper()
	return slices.ContainsFunc(f.catalog().Stored, func(s metadata.StoredField) bool {
		return s.Object == object && s.Name == field && s.Kind == "RollupSummary"
	})
}

// rdJobs counts the roll-up job rows of the live field object.field.
func (f fixture) rdJobs(object, field string) int {
	f.t.Helper()
	fl := f.rdLive(object, field)
	var n int
	err := f.scoped(f.ctx, f.tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(f.ctx, "SELECT count(*) FROM sc_setup.rollup_jobs WHERE tenant_id=$1 AND field_id=$2", f.tenant, fl.ID).Scan(&n)
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return n
}

// rdDeploy deploys one object file and fails the test unless it succeeds.
func (f fixture) rdDeploy(object, xml string) mdapi.DeployResult {
	f.t.Helper()
	r := f.files(map[string]string{"objects/" + object + ".object": xml})
	if !r.Success {
		f.t.Fatal(r.Status, r.ErrorMessage, r.Details)
	}
	return r
}

func TestRollupDeploy(t *testing.T) {
	f := rdFixture(t)
	r := f.rdDeploy("Master__c", rdObject(rdTotal("sum", rdSum("Detail__c.Amount__c"))))
	if m := rdMessage(t, r, "Master__c.Total__c"); !m.Success || !m.Created || !m.Changed || m.ProblemType != "" {
		t.Fatalf("%+v", m)
	}
	fl := f.rdLive("Master__c", "Total__c")
	if s := fl.Options.Summary; s.Detail != "Detail__c" || s.ForeignKey != "Master__c" || s.Operation != "sum" || s.Field != "Amount__c" || len(s.Filters) != 0 {
		t.Fatalf("%+v", s)
	}
	if n := f.rdJobs("Master__c", "Total__c"); n != 1 {
		t.Fatal("jobs", n)
	}
}

func TestRollupDeployRedeployUnchanged(t *testing.T) {
	f := rdFixture(t)
	deploy := func(op string) mdapi.DeployMessage {
		t.Helper()
		return rdMessage(t, f.rdDeploy("Master__c", rdObject(rdTotal(op, rdSum("Detail__c.Amount__c")))), "Master__c.Total__c")
	}
	deploy("sum")
	for _, op := range []string{"sum", "SUM"} {
		if m := deploy(op); m.Changed || m.Created || !m.Success {
			t.Fatalf("%s: %+v", op, m)
		}
		if n := f.rdJobs("Master__c", "Total__c"); n != 1 {
			t.Fatal(op, "jobs", n)
		}
	}
	if op := f.rdLive("Master__c", "Total__c").Options.Summary.Operation; op != "sum" {
		t.Fatal(op)
	}
	// Fill the master up to the limit; a redeploy of one of them still passes.
	var more []metadata.FieldInput
	for i := 1; len(more)+1 < metadata.MaxRollupsPerObject; i++ {
		more = append(more, metadata.FieldInput{Object: "Master__c", Name: fmt.Sprintf("C%02d__c", i), Label: "Count", Type: "RollupSummary",
			Summary: &metadata.Summary{Detail: "Detail__c", ForeignKey: "Master__c", Operation: "count"}})
	}
	f.rdCreate(more...)
	master, err := f.catalog().Object("Master__c")
	if err != nil || len(metadata.RollupsOn(master)) != metadata.MaxRollupsPerObject {
		t.Fatal(len(metadata.RollupsOn(master)), err)
	}
	if m := deploy("sum"); m.Changed || !m.Success {
		t.Fatalf("%+v", m)
	}
	if n := f.rdJobs("Master__c", "Total__c"); n != 1 {
		t.Fatal("jobs", n)
	}
}

func TestRollupDeployOverArtifact(t *testing.T) {
	f := rdFixture(t)
	r := f.files(map[string]string{
		"objects/Detail__c.object": rdObject(rdFormula("Score__c")),
		"objects/Master__c.object": rdObject(rdTotal("count", rdFilter("Detail__c.Score__c", "greaterThan", "1"))),
	})
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	if m := rdMessage(t, r, "Master__c.Total__c"); m.ProblemType != "Info" || m.Problem != storedText+" Reason: a filter field is a formula or a roll-up." {
		t.Fatalf("%+v", m)
	}
	if _, err := f.catalog().Field("Master__c", "Total__c"); err == nil || !f.rdStored("Master__c", "Total__c") {
		t.Fatal("Total__c is not a stored definition", err)
	}
	r = f.rdDeploy("Master__c", rdObject(rdTotal("count")))
	if m := rdMessage(t, r, "Master__c.Total__c"); !m.Changed || m.Created || m.ProblemType != "" {
		t.Fatalf("%+v", m)
	}
	if op := f.rdLive("Master__c", "Total__c").Options.Summary.Operation; op != "count" {
		t.Fatal(op)
	}
	if f.rdStored("Master__c", "Total__c") {
		t.Fatal("the stored definition is still there")
	}
	if n := f.rdJobs("Master__c", "Total__c"); n != 1 {
		t.Fatal("jobs", n)
	}
}

func TestRollupDeployChange(t *testing.T) {
	f := rdFixture(t)
	f.rdDeploy("Master__c", rdObject(rdTotal("sum", rdSum("Detail__c.Amount__c"))))
	steps := []struct {
		name, xml, op string
		filters, jobs int
		label         string
	}{
		{"operation", rdTotal("max", rdSum("Detail__c.Amount__c")), "max", 0, 2, "Total"},
		{"filters", rdTotal("max", rdSum("Detail__c.Amount__c"), rdFilter("Detail__c.Kind__c", "equals", "A")), "max", 1, 3, "Total"},
		{"label only", rdSummary("Total__c", "Grand total", rdEl("summaryForeignKey", "Detail__c.Master__c"), rdEl("summaryOperation", "max"),
			rdSum("Detail__c.Amount__c"), rdFilter("Detail__c.Kind__c", "equals", "A")), "max", 1, 3, "Grand total"},
	}
	for _, s := range steps {
		r := f.rdDeploy("Master__c", rdObject(s.xml))
		if m := rdMessage(t, r, "Master__c.Total__c"); !m.Changed || m.Created {
			t.Fatalf("%s: %+v", s.name, m)
		}
		fl := f.rdLive("Master__c", "Total__c")
		if def := fl.Options.Summary; def.Operation != s.op || len(def.Filters) != s.filters || fl.Label != s.label {
			t.Fatalf("%s: %+v %+v", s.name, fl, def)
		}
		if n := f.rdJobs("Master__c", "Total__c"); n != s.jobs {
			t.Fatal(s.name, "jobs", n)
		}
	}
}

// rdRefused deploys one Master__c file and returns the failure of field.
func (f fixture) rdRefused(xml, field string) mdapi.DeployMessage {
	f.t.Helper()
	r := f.files(map[string]string{"objects/Master__c.object": rdObject(xml)})
	m := rdMessage(f.t, r, "Master__c."+field)
	if r.Success || m.Success || m.ProblemType != "Error" {
		f.t.Fatalf("%s was not refused: %+v", field, m)
	}
	return m
}

func TestRollupDeployRefusedChange(t *testing.T) {
	f := rdFixture(t)
	f.rdOwner(func(tx pgx.Tx) error {
		_, err := metadata.CreateObjectTx(f.ctx, tx, f.tenant, metadata.ObjectInput{Name: "Other__c", Label: "Other", PluralLabel: "Others"})
		return err
	})
	f.rdCreate(
		metadata.FieldInput{Object: "Other__c", Name: "Master__c", Label: "Master", Type: "MasterDetail", ReferenceTo: "Master__c", ChildRelationshipName: "Others"},
		metadata.FieldInput{Object: "Master__c", Name: "Plain__c", Label: "Plain", Type: "Number", Precision: 18, Scale: 2},
	)
	f.rdDeploy("Master__c", rdObject(rdTotal("sum", rdSum("Detail__c.Amount__c"))))
	m := f.rdRefused(rdSummary("Total__c", "Total", rdEl("summaryForeignKey", "Other__c.Master__c"), rdEl("summaryOperation", "count")), "Total__c")
	if m.Problem != "SalesCompel cannot change detail object on an existing field yet" {
		t.Fatal(m.Problem)
	}
	if def := f.rdLive("Master__c", "Total__c").Options.Summary; def.Detail != "Detail__c" || def.Operation != "sum" {
		t.Fatalf("%+v", def)
	}
	if n := f.rdJobs("Master__c", "Total__c"); n != 1 {
		t.Fatal("jobs", n)
	}
	// A roll-up over a live field of another kind never reaches the build,
	// so its "already exists" check does not show.
	m = f.rdRefused(rdRollup("Plain__c", "Detail__c.Master__c", "count"), "Plain__c")
	if m.Problem != "SalesCompel cannot change type on an existing field yet" {
		t.Fatal(m.Problem)
	}
	if fl, err := f.catalog().Field("Master__c", "Plain__c"); err != nil || fl.Options.Summary != nil || fl.Calculated {
		t.Fatalf("%+v %v", fl, err)
	}
	// A plain field of the roll-up's own kind over the live roll-up is a
	// change of type too: refused, not applied as a new label.
	plain := "<fields>" + rdEl("fullName", "Total__c") + rdEl("label", "Renamed") + rdEl("type", "Number") + "<precision>18</precision><scale>2</scale></fields>"
	m = f.rdRefused(plain, "Total__c")
	if m.Problem != "SalesCompel cannot change type on an existing field yet" {
		t.Fatal(m.Problem)
	}
	if fl := f.rdLive("Master__c", "Total__c"); fl.Label != "Total" || fl.Options.Summary == nil || fl.Options.Summary.Operation != "sum" {
		t.Fatalf("%+v", fl)
	}
}

func TestRollupDeployUnsupportedOverLive(t *testing.T) {
	f := rdFixture(t)
	f.rdDeploy("Master__c", rdObject(rdTotal("sum", rdSum("Detail__c.Amount__c"))))
	r := f.files(map[string]string{
		"objects/Detail__c.object": rdObject(rdFormula("Score__c")),
		"objects/Master__c.object": rdObject(rdTotal("sum", rdSum("Detail__c.Amount__c"), rdFilter("Detail__c.Score__c", "greaterThan", "1"))),
	})
	m := rdMessage(t, r, "Master__c.Total__c")
	if r.Success || m.Success || m.Problem != "SalesCompel cannot keep this definition on the live roll-up summary field: a filter field is a formula or a roll-up" {
		t.Fatalf("%+v", m)
	}
	if def := f.rdLive("Master__c", "Total__c").Options.Summary; def.Operation != "sum" || len(def.Filters) != 0 {
		t.Fatalf("%+v", def)
	}
	if f.rdStored("Master__c", "Total__c") {
		t.Fatal("stored beside the live field")
	}
	if n := f.rdJobs("Master__c", "Total__c"); n != 1 {
		t.Fatal("jobs", n)
	}
}

func TestRollupDeployUnsupported(t *testing.T) {
	const (
		operand  = "the summarized field is a formula or a roll-up"
		standard = "the detail object is a standard object"
		relative = "a filter uses a relative date"
		compares = "a filter compares with another field"
	)
	f := rdFixture(t)
	// Detail__c is also the master of Leaf__c and carries a live roll-up.
	f.rdOwner(func(tx pgx.Tx) error {
		_, err := metadata.CreateObjectTx(f.ctx, tx, f.tenant, metadata.ObjectInput{Name: "Leaf__c", Label: "Leaf", PluralLabel: "Leafs"})
		return err
	})
	f.rdCreate(
		metadata.FieldInput{Object: "Leaf__c", Name: "Detail__c", Label: "Detail", Type: "MasterDetail", ReferenceTo: "Detail__c"},
		metadata.FieldInput{Object: "Detail__c", Name: "Leaves__c", Label: "Leaves", Type: "RollupSummary", Summary: &metadata.Summary{Detail: "Leaf__c", ForeignKey: "Detail__c", Operation: "count"}},
	)
	master := func(xml string) map[string]string {
		return map[string]string{"objects/Master__c.object": rdObject(xml)}
	}
	rows := []struct {
		name, member, reason string
		files                map[string]string
	}{
		{"formula operand, detail file first", "Master__c.R1__c", operand, map[string]string{
			"objects/Detail__c.object": rdObject(rdFormula("F1__c")),
			"objects/Master__c.object": rdObject(rdRollup("R1__c", "Detail__c.Master__c", "sum", rdSum("Detail__c.F1__c"))),
		}},
		{"formula operand, detail file last", "Master__c.R2__c", operand, map[string]string{
			"objects/Master__c.object":  rdObject(rdRollup("R2__c", "Zz_Calc__c.Master__c", "sum", rdSum("Zz_Calc__c.F2__c"))),
			"objects/Zz_Calc__c.object": rdNewObject("Calc", "ControlledByParent", rdMasterDetail("Master__c", "Master__c", "Calcs"), rdFormula("F2__c")),
		}},
		{"roll-up operand in the catalog", "Master__c.R3__c", operand, master(rdRollup("R3__c", "Detail__c.Master__c", "sum", rdSum("Detail__c.Leaves__c")))},
		// Zz_Mid__c.Leaves__c is visited after R4__c; only the bundle's list
		// of computed fields tells that it is a roll-up.
		{"roll-up operand later in the bundle", "Master__c.R4__c", operand, map[string]string{
			"objects/Master__c.object": rdObject(rdRollup("R4__c", "Zz_Mid__c.Master__c", "sum", rdSum("Zz_Mid__c.Leaves__c"))),
			"objects/Zz_Mid__c.object": rdNewObject("Mid", "ControlledByParent", rdMasterDetail("Master__c", "Master__c", "Mids"),
				rdRollup("Leaves__c", "Zz_Leaf__c.Zz_Mid__c", "count")),
			"objects/Zz_Leaf__c.object": rdNewObject("Leaf", "ControlledByParent", rdMasterDetail("Zz_Mid__c", "Zz_Mid__c", "Leaves")),
		}},
		{"standard detail", "Account.R5__c", standard, map[string]string{"objects/Account.object": rdObject(rdRollup("R5__c", "Opportunity.AccountId", "count"))}},
		{"standard detail SalesCompel lacks", "Master__c.R8__c", standard, master(rdRollup("R8__c", "Contract.Master__c", "count"))},
		{"relative date", "Master__c.R6__c", relative, master(rdRollup("R6__c", "Detail__c.Master__c", "count", rdFilter("Detail__c.Due__c", "equals", "LAST_N_DAYS:30")))},
		{"value field", "Master__c.R7__c", compares, master(rdRollup("R7__c", "Detail__c.Master__c", "count",
			"<summaryFilterItems><field>Detail__c.Kind__c</field><operation>equals</operation><valueField>Detail__c.Due__c</valueField></summaryFilterItems>"))},
	}
	for _, row := range rows {
		r := f.files(row.files)
		if !r.Success {
			t.Fatal(row.name, r.ErrorMessage, r.Details)
		}
		m := rdMessage(t, r, row.member)
		if !m.Success || m.ProblemType != "Info" || m.Problem != storedText+" Reason: "+row.reason+"." {
			t.Fatalf("%s: %+v", row.name, m)
		}
		object, field, _ := strings.Cut(row.member, ".")
		if _, err := f.catalog().Field(object, field); err == nil || !f.rdStored(object, field) {
			t.Fatal(row.name, "not stored", err)
		}
	}
	f.rdLive("Zz_Mid__c", "Leaves__c")
}

func TestRollupDeployInvalid(t *testing.T) {
	f := rdFixture(t)
	rows := []struct{ name, field, xml, want string }{
		{"within", "R1__c", rdRollup("R1__c", "Detail__c.Master__c", "count", rdFilter("Detail__c.Kind__c", "within", "x")),
			`filter on Kind__c: operation "within" with value "x" is not valid`},
		{"unknown field", "R2__c", rdRollup("R2__c", "Detail__c.Master__c", "sum", rdSum("Detail__c.Nope__c")),
			`summarized field "Nope__c" is not a field of Detail__c`},
		{"count with a field", "R3__c", rdRollup("R3__c", "Detail__c.Master__c", "count", rdSum("Detail__c.Amount__c")),
			"a count roll-up takes no summarized field"},
		// Deviation 32: no stored artifact without the relationship.
		{"no foreign key", "R4__c", rdSummary("R4__c", "R4__c", rdEl("summaryOperation", "count")),
			"summaryForeignKey must be written as the detail object and its master-detail field"},
		{"bare foreign key", "R5__c", rdRollup("R5__c", "Master__c", "count"),
			"summaryForeignKey must be written as the detail object and its master-detail field"},
	}
	for _, row := range rows {
		m := f.rdRefused(row.xml, row.field)
		if !strings.Contains(m.Problem, row.want) {
			t.Fatalf("%s: %q", row.name, m.Problem)
		}
		if _, err := f.catalog().Field("Master__c", row.field); err == nil || f.rdStored("Master__c", row.field) {
			t.Fatal(row.name, "was kept", err)
		}
	}
}

// TestRollupDeployBundleOrder: the master's file sorts before the detail's,
// so only the rank of Summary fields lets the roll-ups see the detail.
func TestRollupDeployBundleOrder(t *testing.T) {
	f := setup(t)
	amount := "<fields>" + rdEl("fullName", "Amount__c") + rdEl("label", "Amount") + rdEl("type", "Number") + "<precision>18</precision><scale>2</scale></fields>"
	ops := map[string]string{"Cnt__c": "count", "Total__c": "sum", "Low__c": "min", "High__c": "max"}
	var rollups []string
	for _, name := range []string{"Cnt__c", "Total__c", "Low__c", "High__c"} {
		var members []string
		if ops[name] != "count" {
			members = append(members, rdSum("Zz_Detail__c.Amount__c"))
		}
		rollups = append(rollups, rdRollup(name, "Zz_Detail__c.Aa_Master__c", ops[name], members...))
	}
	r := f.files(map[string]string{
		"objects/Aa_Master__c.object": rdNewObject("Master", "ReadWrite", rollups...),
		"objects/Zz_Detail__c.object": rdNewObject("Detail", "ControlledByParent", rdMasterDetail("Aa_Master__c", "Aa_Master__c", "Details"), amount),
	})
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	for name, op := range ops {
		if got := f.rdLive("Aa_Master__c", name).Options.Summary.Operation; got != op {
			t.Fatal(name, got)
		}
		if n := f.rdJobs("Aa_Master__c", name); n != 1 {
			t.Fatal(name, "jobs", n)
		}
	}
}
