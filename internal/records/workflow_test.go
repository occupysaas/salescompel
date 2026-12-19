package records

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/assignment"
	"salescompel/internal/formula"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/workflow"
)

func installWorkflow(b *binDB, object string, rules ...workflow.Rule) {
	b.t.Helper()
	installWorkflowSet(b, workflow.Set{Object: object, Rules: rules})
}

// installWorkflowSet deploys set and activates every rule but "Inactive".
func installWorkflowSet(b *binDB, set workflow.Set) {
	b.t.Helper()
	err := metadata.OwnerTx(b.ctx, b.pool, b.p.Tenant, func(tx pgx.Tx) error {
		if err := workflow.Merge(b.ctx, tx, set, b.p.User); err != nil {
			return err
		}
		set, err := workflow.Load(b.ctx, tx, set.Object)
		if err != nil {
			return err
		}
		for _, r := range set.Rules {
			if r.Name != "Inactive" {
				if err := workflow.SetActive(b.ctx, tx, r.ID, true); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		b.t.Fatal(err)
	}
	b.do(func(db database) {
		snap, err := metadata.Load(b.ctx, db.(pgx.Tx), b.p.Tenant)
		if err != nil {
			b.t.Fatal(err)
		}
		b.p.Catalog = &snap
	})
}

func recordWorkflow(t *testing.T) func(...string) {
	var names []string
	old := setObserver(func(_ context.Context, st Stage, s *saveState) {
		if st == StageWorkflowRules {
			s.workflowActions = func(_ context.Context, rules []workflow.Rule) error {
				for _, r := range rules {
					names = append(names, r.Name)
				}
				return nil
			}
		}
	})
	t.Cleanup(func() { setObserver(old) })
	return func(want ...string) {
		t.Helper()
		if !slices.Equal(names, want) {
			t.Fatalf("fired %v, want %v", names, want)
		}
		names = nil
	}
}

func TestWorkflowTriggerTypes(t *testing.T) {
	b := ruleFixture(t)
	var rules []workflow.Rule
	for _, tc := range []struct {
		name    string
		trigger workflow.Trigger
	}{
		{"Z", "onCreateOnly"}, {"Entry", "onCreateOrTriggeringUpdate"}, {"All", "onAllChanges"}, {"Inactive", "onAllChanges"},
	} {
		rules = append(rules, workflow.Rule{Name: tc.name, Trigger: tc.trigger, Criteria: []assignment.Criterion{item("Name", "equals", "Met")}})
	}
	installWorkflow(b, "Account", rules...)
	check := recordWorkflow(t)
	id := b.create("Account", map[string]any{"Name": "Met"})
	check("Z", "Entry", "All")
	for _, patch := range []map[string]any{{"Name": "Met"}, {}} {
		b.update("Account", id, patch)
		check("All")
	}
	b.update("Account", id, map[string]any{"Name": "Left"})
	check()
	b.update("Account", id, map[string]any{"Name": "Met"})
	check("Entry", "All")
}

func TestWorkflowCriteria(t *testing.T) {
	b := ruleFixture(t)
	installWorkflow(b, "Lead",
		workflow.Rule{Name: "Items", Trigger: "onAllChanges", BooleanFilter: "1 AND (2 OR 3)", Criteria: []assignment.Criterion{
			item("Lead.Company", "contains", "corp"), item("City", "equals", ""), item("NumberOfEmployees", "lessThan", "0"),
		}},
		workflow.Rule{Name: "Changed", Trigger: "onAllChanges", Formula: "ISCHANGED(Company)"},
		workflow.Rule{Name: "Invalid", Trigger: "onAllChanges", Criteria: []assignment.Criterion{item("Missing", "equals", "x")}},
	)
	check := recordWorkflow(t)
	id := b.create("Lead", newLead("Corporation"))
	check("Items")
	b.update("Lead", id, map[string]any{"City": "Boston"})
	check("Items") // A blank number is less than zero.
	b.update("Lead", id, map[string]any{"NumberOfEmployees": json.Number("0")})
	check()
	b.update("Lead", id, map[string]any{"City": nil})
	check("Items")
	b.update("Lead", id, map[string]any{"Company": "Changed"})
	check("Changed")
}

func TestWorkflowReparentFires(t *testing.T) {
	b := ruleFixture(t)
	parent := func(n string) string { return b.create("Account", map[string]any{"Name": n}) }
	a, z := parent("One"), parent("Two")
	installWorkflow(b, "Opportunity", workflow.Rule{Name: "Move", Trigger: "onCreateOrTriggeringUpdate", Formula: `Name = "Opp"`})
	check := recordWorkflow(t)
	id := b.create("Opportunity", map[string]any{"Name": "Opp", "CloseDate": "2030-01-01", "StageName": "Prospecting", "AccountId": a})
	check("Move")
	b.update("Opportunity", id, map[string]any{"AccountId": a, "NextStep": "Same parent"})
	check()
	b.update("Opportunity", id, map[string]any{"AccountId": z})
	check("Move")
	b.update("Opportunity", id, map[string]any{"AccountId": a, "Name": "Other"})
	check()
}

func TestWorkflowReparentDetail(t *testing.T) {
	r, m := masterFixture(t)
	other := r.create("Rm__c", map[string]any{"Name": "other"})
	installWorkflow(r.binDB, "Rd__c", workflow.Rule{Name: "Move", Trigger: "onCreateOrTriggeringUpdate", Criteria: []assignment.Criterion{item("Name", "equals", "detail")}})
	check := recordWorkflow(t)
	id := r.create("Rd__c", detailAmount(m, "1"))
	check("Move")
	r.update("Rd__c", id, map[string]any{"Amount__c": json.Number("2")})
	check()
	r.update("Rd__c", id, map[string]any{"Master__c": other})
	check("Move")
}

func losAngelesOrg(b *binDB) {
	b.t.Helper()
	b.do(func(db database) {
		if _, err := db.Exec(b.ctx, "UPDATE sc_catalog.settings SET time_zone_sid_key='America/Los_Angeles' WHERE tenant_id=$1", b.p.Tenant); err != nil {
			b.t.Fatal(err)
		}
	})
}

// The second master controls no access and has no roll-up; a move still counts.
func TestWorkflowReparentSecondMaster(t *testing.T) {
	r := newRollupDB(t)
	field := func(name, master string) metadata.FieldInput {
		return metadata.FieldInput{Object: "Wj__c", Name: name, Label: name[:1], Type: "MasterDetail", ReferenceTo: master, Reparentable: true}
	}
	r.customObjects([]string{"Wa__c", "Wb__c", "Wj__c"}, []metadata.FieldInput{field("A__c", "Wa__c"), field("B__c", "Wb__c")})
	if f, ok := policy.ControllingField(r.object("Wj__c")); !ok || f.Name != "A__c" || len(r.p.Catalog.RollupsOver("Wj__c")) != 0 {
		t.Fatal("B__c must be neither controlling nor rolled up", f.Name)
	}
	a := r.create("Wa__c", map[string]any{"Name": "a"})
	b1, b2 := r.create("Wb__c", map[string]any{"Name": "b1"}), r.create("Wb__c", map[string]any{"Name": "b2"})
	installWorkflow(r.binDB, "Wj__c", workflow.Rule{Name: "Move", Trigger: "onCreateOrTriggeringUpdate", Formula: "TRUE"})
	check := recordWorkflow(t)
	id := r.create("Wj__c", map[string]any{"Name": "j", "A__c": a, "B__c": b1})
	check("Move")
	r.update("Wj__c", id, map[string]any{"B__c": b1})
	check()
	r.update("Wj__c", id, map[string]any{"B__c": b2})
	check("Move")
}

// Every kind passes from the stored row to the criteria query and back.
func TestWorkflowCriteriaKinds(t *testing.T) {
	r, m := masterFixture(t)
	losAngelesOrg(r.binDB) // 11:00 AM is 19:00 UTC.
	var rules []workflow.Rule
	for _, c := range []assignment.Criterion{
		item("Amount__c", "greaterOrEqual", "12"), item("Price__c", "equals", "1.5"), item("Rate__c", "lessThan", "50"),
		item("Day__c", "equals", "1/2/2030"), item("At__c", "lessThan", "1/2/2030 11:00 AM"), item("Note__c", "startsWith", "NO"),
		item("Stage__c", "equals", rollupStages[0].Value+",Nope"), item("Flag__c", "equals", "True"), item("Master__c", "notEqual", ""),
	} {
		rules = append(rules, workflow.Rule{Name: c.Field, Trigger: "onAllChanges", Criteria: []assignment.Criterion{c}})
	}
	installWorkflow(r.binDB, "Rd__c", rules...)
	check := recordWorkflow(t)
	id := r.create("Rd__c", map[string]any{"Name": "d", "Master__c": m, "Amount__c": json.Number("12"), "Price__c": json.Number("1.5"), "Rate__c": json.Number("49.5"),
		"Day__c": "2030-01-02", "At__c": "2030-01-02T18:30:00Z", "Note__c": "note", "Stage__c": rollupStages[0].Value, "Flag__c": true})
	check("Amount__c", "Price__c", "Rate__c", "Day__c", "At__c", "Note__c", "Stage__c", "Flag__c", "Master__c")
	r.update("Rd__c", id, map[string]any{"Amount__c": json.Number("11"), "Price__c": nil, "Rate__c": nil, "Day__c": "2030-01-03", "At__c": nil, "Note__c": nil, "Stage__c": nil, "Flag__c": false})
	check("Rate__c", "At__c", "Master__c") // A blank is lower than every value.
}

// A formula field has no column: its value comes from the formula batch, for
// the prior row too.
func TestWorkflowFormulaFieldCriteria(t *testing.T) {
	b := ruleFixture(t)
	if err := metadata.OwnerTx(b.ctx, b.pool, b.p.Tenant, func(tx pgx.Tx) error {
		for name, f := range map[string][2]string{
			"Twice__c": {"NumberOfEmployees * 2", "Number"}, "Shout__c": {"UPPER(City)", "Text"}, "Big__c": {"NumberOfEmployees > 5", "Checkbox"},
			"Bad__c": {"1 / NumberOfEmployees", "Number"}, "When__c": {"DATE(2030, NumberOfEmployees, 1)", "Date"},
			"Share__c": {"NumberOfEmployees / 100", "Percent"}, "Third__c": {"NumberOfEmployees / 3", "Number"}, "Half__c": {"NumberOfEmployees / 2", "Number"},
		} {
			raw, err := json.Marshal(map[string]any{"name": name, "label": name, "type": "Formula", "formula": f[0], "returnType": f[1], "scale": 0})
			if err != nil {
				return err
			}
			if _, err = metadata.CreateStoredFieldTx(b.ctx, tx, b.p.Tenant, "Lead", raw); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	rule := func(name string, trigger workflow.Trigger, c ...assignment.Criterion) workflow.Rule {
		return workflow.Rule{Name: name, Trigger: trigger, Criteria: c}
	}
	installWorkflow(b, "Lead",
		rule("Number", "onCreateOrTriggeringUpdate", item("Twice__c", "greaterThan", "10"), item("Company", "equals", "acme")),
		rule("Text", "onAllChanges", item("Shout__c", "equals", "BOSTON")),
		rule("Checkbox", "onAllChanges", item("Big__c", "equals", "true")),
		rule("Error", "onAllChanges", item("Bad__c", "lessThan", "1")),
		rule("Date", "onAllChanges", item("When__c", "equals", "6/1/2030")),
		rule("Percent", "onAllChanges", item("Share__c", "equals", "25")),
		rule("PercentOver", "onCreateOrTriggeringUpdate", item("Share__c", "greaterThan", "10")),
		rule("Rounded", "onAllChanges", item("Third__c", "equals", "8")),
		rule("HalfUp", "onAllChanges", item("Half__c", "equals", "13")),
	)
	for _, name := range []string{"Twice__c", "Shout__c", "Big__c", "Bad__c", "When__c", "Share__c", "Third__c", "Half__c"} {
		if f, err := b.p.Catalog.Field("Lead", name); err != nil || f.Formula == nil {
			t.Fatal("not a live formula field", name, err)
		}
	}
	check := recordWorkflow(t)
	lead := newLead("Acme")
	lead["City"], lead["NumberOfEmployees"] = "Boston", json.Number("0")
	id := b.create("Lead", lead)
	check("Text") // Bad__c divides by zero, which is no match.
	b.update("Lead", id, map[string]any{"NumberOfEmployees": json.Number("6")})
	check("Number", "Text", "Checkbox", "Error", "Date")
	b.update("Lead", id, map[string]any{"City": "Reno", "NumberOfEmployees": json.Number("7")})
	check("Checkbox", "Error") // Twice__c stayed over 10.
	// Criteria read what the API shows: 0.25 is 25 percent, 8.33 is 8 and 12.5 is 13.
	b.update("Lead", id, map[string]any{"NumberOfEmployees": json.Number("25")})
	check("Checkbox", "Error", "Percent", "PercentOver", "Rounded", "HalfUp")
	b.update("Lead", id, map[string]any{"NumberOfEmployees": json.Number("26")})
	check("Checkbox", "Error", "HalfUp") // Share__c was over 10 before too.
}

func TestWorkflowNoFlagNoQuery(t *testing.T) {
	b := ruleFixture(t)
	id := b.create("Account", map[string]any{"Name": "Old"})
	// Compare each save with the same save without the workflow stage.
	saves := func(op, id string) (counts []int) {
		for _, enable := range []bool{false, true} {
			b.do(func(db database) {
				counted := &workflowCountingDB{ruleCountingDB{database: db}}
				mask := stagesMask(SaveStages...)
				mask[StageWorkflowRules] = enable
				s := newSaveState(counted, b.p, op, "Account", id, map[string]any{"Name": "Saved"}, mask)
				if _, err := s.run(b.ctx); err != nil {
					t.Fatal(err)
				}
				counts = append(counts, counted.queries)
			})
		}
		return counts
	}
	for op, id := range map[string]string{"create": "", "update": id} {
		if n := saves(op, id); n[0] != n[1] {
			t.Fatalf("%s: queries without and with the stage: %v", op, n)
		}
	}
	// The count sees the stage's queries once the object has a rule.
	installWorkflow(b, "Account", workflow.Rule{Name: "Entry", Trigger: "onCreateOrTriggeringUpdate", Formula: "TRUE"})
	// Update: prior row, zone, rules, new row and two formula batches.
	if n := saves("update", id); n[1] != n[0]+6 {
		t.Fatalf("queries without and with a rule: %v", n)
	}
}

type workflowCountingDB struct{ ruleCountingDB }

func (d *workflowCountingDB) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	d.queries++
	return d.database.QueryRow(ctx, sql, args...)
}

func (d *workflowCountingDB) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	d.queries++
	return d.database.Exec(ctx, sql, args...)
}

func TestWorkflowOrgDate(t *testing.T) {
	b := ruleFixture(t)
	losAngelesOrg(b)
	installWorkflow(b, "Opportunity", workflow.Rule{Name: "Relative", Trigger: "onAllChanges", Criteria: []assignment.Criterion{item("CloseDate", "equals", "TODAY")}}, workflow.Rule{Name: "Formula", Trigger: "onAllChanges", Formula: "CloseDate = TODAY()"})
	b.ctx = WithRequestTime(b.ctx, time.Date(2030, 1, 2, 1, 0, 0, 0, time.UTC))
	check := recordWorkflow(t)
	b.create("Opportunity", map[string]any{"Name": "Opp", "CloseDate": "2030-01-01", "StageName": "Prospecting"})
	check("Relative", "Formula")
}

func TestWorkflowBatches(t *testing.T) {
	b := ruleFixture(t)
	rules := []workflow.Rule{
		{Formula: "NumberOfEmployees > 0"}, {Formula: "1 / (NumberOfEmployees - 1) > 0"},
		{Criteria: []assignment.Criterion{item("Lead.Company", "equals", "acme")}},
		{Criteria: []assignment.Criterion{item("NumberOfEmployees", "greaterThan", "0")}},
	}
	b.do(func(db database) {
		counted := &workflowCountingDB{ruleCountingDB{database: db}}
		s := saveState{p: b.p, o: b.object("Lead"), object: "Lead", db: counted, workflowEnv: formula.Env{Now: time.Now(), Zone: time.UTC}}
		match, err := s.matches(b.ctx, rules, map[string]any{"NumberOfEmployees": json.Number("1"), "Company": "Acme"}, nil, true)
		if err != nil || !slices.Equal(match, []bool{true, false, true, true}) || counted.queries != 2 {
			t.Fatalf("matches %v, queries %d, err %v", match, counted.queries, err)
		}
	})
}
