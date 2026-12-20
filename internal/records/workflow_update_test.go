package records

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/assignment"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/recordid"
	"salescompel/internal/workflow"
)

// installUpdates installs rules whose field updates are named by their actions.
func installUpdates(b *binDB, object string, updates []workflow.FieldUpdate, rules ...workflow.Rule) {
	b.t.Helper()
	set := workflow.Set{Object: object, Rules: rules, Updates: map[string]workflow.FieldUpdate{}}
	for _, u := range updates {
		set.Updates[u.Name] = u
	}
	installWorkflowSet(b, set)
}

// updating is an onAllChanges rule that runs the named field updates.
func updating(name, condition string, updates ...string) workflow.Rule {
	r := workflow.Rule{Name: name, Trigger: "onAllChanges", Formula: condition}
	for _, u := range updates {
		r.Actions = append(r.Actions, workflow.ActionRef{Type: "FieldUpdate", Name: u})
	}
	return r
}

func literal(name, field, value string) workflow.FieldUpdate {
	return workflow.FieldUpdate{Name: name, Field: field, Operation: "Literal", Literal: value}
}

func computed(name, field, source string) workflow.FieldUpdate {
	return workflow.FieldUpdate{Name: name, Field: field, Operation: "Formula", Formula: source}
}

func TestWorkflowFieldUpdateOperations(t *testing.T) {
	r, m := masterFixture(t)
	operation := func(field, op string) workflow.FieldUpdate { return workflow.FieldUpdate{Field: field, Operation: op} }
	var updates []workflow.FieldUpdate
	var rules []workflow.Rule
	cases := []struct {
		update workflow.FieldUpdate
		given  map[string]any
		want   string
	}{
		{literal("", "Flag__c", "1"), nil, "true"},
		{literal("", "Flag__c", "true"), nil, "true"},
		{literal("", "Flag__c", "0"), map[string]any{"Flag__c": true}, "false"},
		{literal("", "Flag__c", "false"), map[string]any{"Flag__c": true}, "false"},
		{literal("", "Amount__c", "-12"), nil, "-12"},
		{literal("", "Rate__c", "12.5"), nil, "12.50"},
		{literal("", "Day__c", "2030-02-03"), nil, "2030-02-03"},
		{literal("", "At__c", "2030-02-03T04:05:06Z"), nil, "2030-02-03 04:05:06+00"},
		{literal("", "Rd__c.Note__c", "set"), nil, "set"},
		{literal("", "Stage__c", "Anything"), nil, "Anything"},
		{computed("", "Note__c", `UPPER("a" & TEXT(Amount__c))`), map[string]any{"Amount__c": json.Number("7")}, "A7"},
		{computed("", "Note__c", `IF(ISNEW(), "new", "old")`), nil, "new"},
		{computed("", "Note__c", `""`), map[string]any{"Note__c": "x"}, "NULL"},
		{computed("", "Stage__c", `"Lost"`), nil, "Lost"},
		{computed("", "Price__c", "Amount__c / 3"), map[string]any{"Amount__c": json.Number("10")}, "3.33"},
		{computed("", "Amount__c", "Price__c"), map[string]any{"Amount__c": json.Number("10")}, "NULL"},
		{computed("", "Rate__c", "Rate__c + 0.1"), map[string]any{"Rate__c": json.Number("25")}, "35.00"},
		{computed("", "Day__c", "Day__c + 1"), map[string]any{"Day__c": "2030-12-31"}, "2031-01-01"},
		{computed("", "At__c", "At__c + 1"), map[string]any{"At__c": "2030-12-31T10:00:00Z"}, "2031-01-01 10:00:00+00"},
		{computed("", "Flag__c", "Amount__c > 1"), map[string]any{"Amount__c": json.Number("2")}, "true"},
		{operation("Note__c", "Null"), map[string]any{"Note__c": "x"}, "NULL"},
		{operation("Flag__c", "Null"), map[string]any{"Flag__c": true}, "false"},
		{operation("Stage__c", "NextValue"), map[string]any{"Stage__c": "Open"}, "Won"},
		{operation("Stage__c", "NextValue"), map[string]any{"Stage__c": "Lost"}, "Lost"},
		{operation("Stage__c", "PreviousValue"), map[string]any{"Stage__c": "Won"}, "Open"},
		{operation("Stage__c", "PreviousValue"), map[string]any{"Stage__c": "Open"}, "Open"},
		{operation("Stage__c", "NextValue"), nil, "NULL"},
	}
	for i := range cases {
		name := fmt.Sprintf("u%02d", i)
		cases[i].update.Name = name
		updates = append(updates, cases[i].update)
		rules = append(rules, updating(name, fmt.Sprintf(`Name = %q`, name), name))
	}
	installUpdates(r.binDB, "Rd__c", updates, rules...)
	for i, c := range cases {
		data := map[string]any{"Name": fmt.Sprintf("u%02d", i), "Master__c": m}
		for k, v := range c.given {
			data[k] = v
		}
		id := r.create("Rd__c", data)
		field := strings.TrimPrefix(c.update.Field, "Rd__c.")
		// The session's time zone must not show in the expected text.
		got := r.textOf("Rd__c", field, id)
		if field == "At__c" {
			got = r.text("SELECT (" + pgx.Identifier{r.field("Rd__c", field).Column}.Sanitize() + " AT TIME ZONE 'UTC')::text||'+00' FROM " + r.object("Rd__c").TableSQL() + " WHERE tenant_id=$1 AND id='" + id + "'")
		}
		if got != c.want {
			t.Errorf("%s %s %q%q: got %s, want %s", c.update.Operation, field, c.update.Literal, c.update.Formula, got, c.want)
		}
	}
}

func TestWorkflowLookupUpdates(t *testing.T) {
	b := ruleFixture(t)
	owner := testUserID("005000000000AU1")
	b.leadUser(owner)
	lookup := func(name, field, value, kind string) workflow.FieldUpdate {
		return workflow.FieldUpdate{Name: name, Field: field, Operation: "LookupValue", Lookup: value, LookupType: kind}
	}
	if _, err := b.pool.Exec(b.ctx, `INSERT INTO sc_setup.record_types(tenant_id,id,sobject_type,developer_name,name,created_by,modified_by)
 VALUES($1,'012000000000007AAA','Lead','Partner','Partner','actor','actor'),($1,'012000000000008AAA','Account','Partner','Partner','actor','actor')`, b.p.Tenant); err != nil {
		t.Fatal(err)
	}
	if err := metadata.OwnerTx(b.ctx, b.pool, b.p.Tenant, func(tx pgx.Tx) error {
		_, err := metadata.AddRecordTypeFieldTx(b.ctx, tx, b.p.Tenant, "Lead")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	installUpdates(b, "Lead", []workflow.FieldUpdate{
		lookup("owner", "OwnerId", strings.ToUpper(leadUsername(owner)), "User"),
		lookup("type", "RecordTypeId", "Partner", "RecordType"),
		lookup("nobody", "OwnerId", "nobody@example.invalid", "User"),
		lookup("notype", "RecordTypeId", "Missing", "RecordType"),
	},
		updating("Owner", `Company = "owner"`, "owner"), updating("Type", `Company = "type"`, "type"),
		updating("Nobody", `Company = "nobody"`, "nobody"), updating("NoType", `Company = "notype"`, "notype"),
	)
	b.wantOwner(b.create("Lead", newLead("owner")), owner, "the field update")
	// The saving user has no access to the record type.
	id := b.create("Lead", newLead("type"))
	column := (&rollupDB{b}).field("Lead", "RecordTypeId").Column
	if got := b.text("SELECT "+column+" FROM public.leads WHERE tenant_id=$1 AND id=$2", id); got != "012000000000007AAA" {
		t.Fatal("record type", got)
	}
	for company, want := range map[string][2]string{"nobody": {"OwnerId", "nobody@example.invalid"}, "notype": {"RecordTypeId", "Missing"}} {
		_, err := b.createAs(b.p, "Lead", newLead(company))
		api := apiError(t, err)
		if api.Code != "INVALID_CROSS_REFERENCE_KEY" || len(api.Fields) != 1 || api.Fields[0] != want[0] || !strings.Contains(api.Message, want[1]) {
			t.Fatal(company, api)
		}
	}
	// The new owner passes the check a caller's does.
	if _, err := b.pool.Exec(b.ctx, "UPDATE sc_setup.users SET is_active=false WHERE tenant_id=$1 AND id=$2", b.p.Tenant, owner); err != nil {
		t.Fatal(err)
	}
	_, err := b.createAs(b.p, "Lead", newLead("owner"))
	wantCode(t, err, "INVALID_CROSS_REFERENCE_KEY")
}

// Formulas of one round read the record as it is when the round starts, and
// compare with the values before the caller's save (3a, 1t).
func TestWorkflowUpdateFormulaValues(t *testing.T) {
	b := ruleFixture(t)
	installUpdates(b, "Lead", []workflow.FieldUpdate{
		literal("a", "City", "Boston"),
		computed("b", "Description", `City & "/" & PRIORVALUE(City) & IF(ISCHANGED(City), "!", "")`),
	}, updating("Both", "TRUE", "a", "b"))
	id := b.create("Lead", newLead("x", "City", "Reno"))
	b.update("Lead", id, map[string]any{"City": "Austin"})
	if got := b.text("SELECT city||' '||description FROM public.leads WHERE tenant_id=$1 AND id=$2", id); got != "Boston Austin/Boston!" {
		t.Fatal(got)
	}
}

// The rule with the higher position stands, and in one rule the action whose
// name sorts last (3d, 3e).
func TestWorkflowUpdateSameField(t *testing.T) {
	b := ruleFixture(t)
	installUpdates(b, "Lead", []workflow.FieldUpdate{
		literal("a", "City", "A"), literal("m", "City", "M"), literal("z", "City", "Z"),
	}, updating("First", `Company = "two"`, "z"), updating("Second", "TRUE", "m", "a"))
	for company, want := range map[string]string{"one": "M", "two": "M"} {
		id := b.create("Lead", newLead(company))
		if got := b.text("SELECT city FROM public.leads WHERE tenant_id=$1 AND id=$2", id); got != want {
			t.Fatal(company, got)
		}
	}
}

func TestWorkflowUpdateSkipsValidation(t *testing.T) {
	b := ruleFixture(t)
	b.installRule("Account", "NoBad", `Description = "bad"`, true, false)
	installUpdates(b, "Account", []workflow.FieldUpdate{literal("bad", "Description", "bad")}, updating("Bad", "TRUE", "bad"))
	id := b.create("Account", map[string]any{"Name": "x"})
	if got := b.text("SELECT description FROM public.accounts WHERE tenant_id=$1 AND id=$2", id); got != "bad" {
		t.Fatal(got)
	}
	_, err := b.createAs(b.p, "Account", map[string]any{"Name": "x", "Description": "bad"})
	ruleFailure(t, err)
}

func TestWorkflowUpdateIgnoresFieldAccess(t *testing.T) {
	r, m := masterFixture(t)
	saver := testUserID("005000000000AU2")
	r.profileUser(saver, "Standard User", true)
	installUpdates(r.binDB, "Rd__c", []workflow.FieldUpdate{
		literal("a", "Note__c", "hidden"), computed("b", "Price__c", "Amount__c * 2"),
	}, updating("All", "TRUE", "a", "b"))
	id := r.detailRow("Rd__c", m, map[string]any{"Amount__c": json.Number("4")})
	r.setStored("Rd__c", id, map[string]string{"Amount__c": "6"})
	p := r.p
	p.User = saver
	p.Perms = policy.Union(policy.PermissionSet{
		Objects: map[string]policy.ObjectAccess{"Rd__c": {Read: true, Edit: true, ViewAll: true, ModifyAll: true}, "Rm__c": {Read: true, Edit: true, ViewAll: true, ModifyAll: true}},
		Fields:  map[string]policy.FieldAccess{"Rd__c.Day__c": {Read: true, Edit: true}},
	})
	if err := r.attempt(func(db database) error { return update(r.ctx, db, p, "Rd__c", id, map[string]any{"Note__c": "x"}) }); err == nil {
		t.Fatal("the user must not be able to write Note__c")
	}
	if err := r.attempt(func(db database) error {
		return update(r.ctx, db, p, "Rd__c", id, map[string]any{"Day__c": "2030-01-01"})
	}); err != nil {
		t.Fatal(err)
	}
	if a, b := r.textOf("Rd__c", "Note__c", id), r.textOf("Rd__c", "Price__c", id); a != "hidden" || b != "12.00" {
		t.Fatal(a, b)
	}
	if by := r.text("SELECT last_modified_by_id FROM "+r.object("Rd__c").TableSQL()+" WHERE tenant_id=$1 AND id=$2", id); by != saver {
		t.Fatal("last modified by", by)
	}
}

func TestWorkflowUpdateDerivedFields(t *testing.T) {
	b := ruleFixture(t)
	next := workflow.FieldUpdate{Name: "next", Field: "StageName", Operation: "NextValue"}
	installUpdates(b, "Opportunity", []workflow.FieldUpdate{literal("won", "StageName", "Closed Won"), next},
		updating("Win", `Name = "win"`, "won"), updating("Next", `Name = "next"`, "next"))
	row := func(name string) string {
		id := b.create("Opportunity", map[string]any{"Name": name, "CloseDate": "2030-01-01", "StageName": "Qualify"})
		return b.text("SELECT stage_name||' '||probability::int||' '||is_won||' '||is_closed||' '||forecast_category_name FROM public.opportunities WHERE tenant_id=$1 AND id=$2", id)
	}
	if got := row("win"); got != "Closed Won 100 true true Closed" {
		t.Fatal(got)
	}
	if got := row("next"); got != "Meet & Present 25 false false Pipeline" {
		t.Fatal(got)
	}
}

func TestWorkflowUpdateMovesRollup(t *testing.T) {
	r, m := masterFixture(t)
	installUpdates(r.binDB, "Rd__c", []workflow.FieldUpdate{literal("fifty", "Amount__c", "50")}, updating("Fifty", `Note__c = "go"`, "fifty"))
	id := r.detailRow("Rd__c", m, map[string]any{"Amount__c": json.Number("1")})
	r.expectValues(m, map[string]string{"Total__c": "1"})
	r.update("Rd__c", id, map[string]any{"Note__c": "go"})
	r.expectValues(m, map[string]string{"Total__c": "50"})
}

// The caller gives an Account to one user and the rule to another: both moves
// count, so the Contacts follow to the last owner.
func TestWorkflowUpdateOwnerDropsShares(t *testing.T) {
	b := ruleFixture(t)
	first, caller, last, viewer := testUserID("005000000000AU3"), testUserID("005000000000AU4"), testUserID("005000000000AU5"), testUserID("005000000000AU6")
	for _, u := range []string{first, caller, last, viewer} {
		b.leadUser(u)
	}
	id := b.create("Account", map[string]any{"Name": "x", "OwnerId": first})
	contact := b.create("Contact", map[string]any{"LastName": "c", "AccountId": id, "OwnerId": first})
	installUpdates(b, "Account", []workflow.FieldUpdate{{Name: "owner", Field: "OwnerId", Operation: "LookupValue", Lookup: leadUsername(last), LookupType: "User"}},
		updating("Move", `Description = "move"`, "owner"))
	share, err := recordid.New("02c")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = b.pool.Exec(b.ctx, `INSERT INTO sc_sharing.shares(tenant_id,id,object_id,record_id,user_or_group_id,access_level)
 VALUES($1,$2,$3,$4,$5,'Read')`, b.p.Tenant, share, b.object("Account").ID, id, viewer); err != nil {
		t.Fatal(err)
	}
	b.update("Account", id, map[string]any{"OwnerId": caller, "Description": "move"})
	if n := b.count("SELECT count(*) FROM sc_sharing.shares WHERE tenant_id=$1 AND record_id=$2", id); n != 0 {
		t.Fatal("manual shares left:", n)
	}
	if a, c := b.text("SELECT owner_id FROM public.accounts WHERE tenant_id=$1 AND id=$2", id), b.text("SELECT owner_id FROM public.contacts WHERE tenant_id=$1 AND id=$2", contact); a != last || c != last {
		t.Fatalf("owners: account %s, contact %s, want %s", a, c, last)
	}
}

func TestWorkflowUpdateSeenByAfterSaveFlow(t *testing.T) {
	b := ruleFixture(t)
	installUpdates(b, "Opportunity", []workflow.FieldUpdate{literal("won", "StageName", "Closed Won")}, updating("Win", "TRUE", "won"))
	t.Cleanup(resetSlotsForTest)
	var seen []string
	triggers := 0
	RegisterSlot(StageAfterSaveFlows, "Opportunity", func(_ context.Context, a *Automation, row SlotRow) error {
		seen = append(seen, fmt.Sprint(row.Op(), row.New("StageName"), row.New("Probability"), row.New("IsWon"), a.EnteredAfterSave(row.ID())))
		return nil
	})
	RegisterSlot(StageAfterTriggers, "Opportunity", func(context.Context, *Automation, SlotRow) error { triggers++; return nil })
	b.create("Opportunity", map[string]any{"Name": "x", "CloseDate": "2030-01-01", "StageName": "Prospecting"})
	if want := fmt.Sprint("create", "Closed Won", "100", true, 1); len(seen) != 1 || seen[0] != want || triggers != 2 {
		t.Fatalf("flows saw %v, want %q once; triggers ran %d times", seen, want, triggers)
	}
}

func TestWorkflowReevaluation(t *testing.T) {
	b := ruleFixture(t)
	mark := func(u workflow.FieldUpdate) workflow.FieldUpdate { u.Reevaluate = true; return u }
	city := func(value string) []assignment.Criterion {
		return []assignment.Criterion{item("City", "equals", value)}
	}
	plain := workflow.Rule{Name: "Follow", Trigger: "onAllChanges", Criteria: city("set"), Actions: []workflow.ActionRef{{Type: "FieldUpdate", Name: "follow"}}}
	installUpdates(b, "Lead", []workflow.FieldUpdate{
		literal("plain", "City", "set"), mark(literal("marked", "City", "set")), computed("follow", "Description", `Description & "+"`),
		mark(computed("self", "Street", `Street & "s"`)),
	},
		updating("Plain", `Company = "plain"`, "plain"), updating("Marked", `Company = "marked"`, "marked"),
		updating("Self", `Company = "self"`, "self"), plain)
	check := recordWorkflow(t)
	for _, c := range []struct {
		company, city string
		fired         []string
	}{
		{"plain", "", []string{"Plain"}},
		{"marked", "", []string{"Marked", "Follow"}},
		{"marked", "set", []string{"Marked", "Follow"}}, // Both at once: the same value re-evaluates nothing.
		{"self", "", []string{"Self"}},
	} {
		b.create("Lead", newLead(c.company, "City", c.city, "Description", "d"))
		check(c.fired...)
	}
	if n := b.count("SELECT count(*) FROM public.leads WHERE tenant_id=$1 AND (description IS DISTINCT FROM 'd+') = (company='marked')"); n != 0 {
		t.Fatal("Follow must run once for each marked lead only:", n)
	}
	if got := b.text("SELECT street FROM public.leads WHERE tenant_id=$1 AND company='self'"); got != "s" {
		t.Fatal("Self ran more than once:", got)
	}
}

// Eight chained rules stop after the first pass and five rounds (3b).
func TestWorkflowReevaluationStops(t *testing.T) {
	b := ruleFixture(t)
	var updates []workflow.FieldUpdate
	var rules []workflow.Rule
	for i := range 8 {
		name := fmt.Sprintf("r%d", i)
		u := literal(name, "City", fmt.Sprint(i+1))
		u.Reevaluate = true
		updates = append(updates, u)
		rules = append(rules, updating(name, fmt.Sprintf(`City = "%d"`, i), name))
	}
	installUpdates(b, "Lead", updates, rules...)
	check := recordWorkflow(t)
	id := b.create("Lead", newLead("chain", "City", "0"))
	check("r0", "r1", "r2", "r3", "r4", "r5")
	if got := b.text("SELECT city FROM public.leads WHERE tenant_id=$1 AND id=$2", id); got != "6" {
		t.Fatal("stopped at", got)
	}
}

func TestWorkflowUpdateRefusedValue(t *testing.T) {
	r, m := masterFixture(t)
	installUpdates(r.binDB, "Rd__c", []workflow.FieldUpdate{
		{Name: "null", Field: "Name", Operation: "Null"},
		literal("long", "Note__c", strings.Repeat("x", 41)),
		computed("longer", "Note__c", `"`+strings.Repeat("y", 41)+`"`),
		computed("error", "Price__c", "1 / Amount__c"),
		computed("range", "Rate__c", "Amount__c + 5000"),
		literal("total", "Master__c", m),
	},
		updating("Null", `Name = "null"`, "null"), updating("Long", `Name = "long"`, "long"), updating("Longer", `Name = "longer"`, "longer"),
		updating("Error", `Name = "error"`, "error"), updating("Range", `Name = "range"`, "range"), updating("Total", `Name = "total"`, "total"))
	for _, c := range []struct{ name, code, field string }{
		{"null", "REQUIRED_FIELD_MISSING", "Name"}, {"long", "STRING_TOO_LONG", "Note__c"}, {"longer", "STRING_TOO_LONG", "Note__c"},
		{"error", "FIELD_INTEGRITY_EXCEPTION", "Price__c"}, {"range", "NUMBER_OUTSIDE_VALID_RANGE", "Rate__c"},
		{"total", "INVALID_FIELD_FOR_INSERT_UPDATE", "Master__c"},
	} {
		_, err := r.createAs(r.p, "Rd__c", map[string]any{"Name": c.name, "Master__c": m, "Amount__c": json.Number("0")})
		if api := apiError(t, err); api.Code != c.code || len(api.Fields) != 1 || api.Fields[0] != c.field {
			t.Errorf("%s: got %s %v %q, want %s %s", c.name, api.Code, api.Fields, api.Message, c.code, c.field)
		}
	}
	if n := r.count("SELECT count(*) FROM " + r.object("Rd__c").TableSQL() + " WHERE tenant_id=$1"); n != 0 {
		t.Fatal("rows stored:", n)
	}
	// A later stage sees a number as it is stored.
	t.Cleanup(resetSlotsForTest)
	var seen any
	RegisterSlot(StageAfterSaveFlows, "Rd__c", func(_ context.Context, _ *Automation, row SlotRow) error {
		seen = row.New("Price__c")
		return nil
	})
	if _, err := r.createAs(r.p, "Rd__c", map[string]any{"Name": "error", "Master__c": m, "Amount__c": json.Number("3")}); err != nil || seen != "0.33" {
		t.Fatal(seen, err)
	}
	// A hook sees only values the field accepts, as for a caller.
	installUpdates(r.binDB, "Opportunity", []workflow.FieldUpdate{computed("over", "Probability", "50")}, updating("Over", "TRUE", "over"))
	_, err := r.createAs(r.p, "Opportunity", map[string]any{"Name": "x", "CloseDate": "2030-01-01", "StageName": "Prospecting"})
	if api := apiError(t, err); api.Code != "FIELD_INTEGRITY_EXCEPTION" || api.Fields[0] != "Probability" {
		t.Fatal(api)
	}
	// The object's own wording of a refusal stays.
	installUpdates(r.binDB, "Note", []workflow.FieldUpdate{{Name: "untitle", Field: "Title", Operation: "Null"}}, updating("Untitle", "TRUE", "untitle"))
	account := r.create("Account", map[string]any{"Name": "x"})
	_, err = r.createAs(r.p, "Note", map[string]any{"Title": "x", "ParentId": account})
	if api := apiError(t, err); api.Code != "REQUIRED_FIELD_MISSING" || api.Message != "Required fields are missing: [Title]" {
		t.Fatal(api)
	}
}

// A failed row undoes its own updates only.
func TestWorkflowUpdatePartialSuccess(t *testing.T) {
	r, m := masterFixture(t)
	u := literal("touch", "Status__c", "seen")
	u.TargetObject = "Master__c"
	r.customObjects(nil, []metadata.FieldInput{{Object: "Rm__c", Name: "Status__c", Label: "Status", Type: "Text", Length: 10}})
	installUpdates(r.binDB, "Rd__c", []workflow.FieldUpdate{
		u, literal("five", "Amount__c", "5"), {Name: "null", Field: "Name", Operation: "Null"},
	}, updating("Master", `Name = "bad"`, "touch"), updating("Five", "TRUE", "five"), updating("Null", `Note__c = "bad"`, "null"))
	good := map[string]any{"Name": "good", "Master__c": m}
	bad := map[string]any{"Name": "bad", "Master__c": m, "Note__c": "bad"}
	if err := r.masterUnit(func(ctx context.Context, tx *Tx) error {
		ctx, a := tx.Automation(ctx)
		results, err := a.SaveBatch(ctx, ModeUser, "Rd__c", []BatchRow{{Data: good}, {Data: bad}, {Data: good}})
		if err == nil && (results[0].Err != nil || results[1].Err == nil || results[2].Err != nil) {
			t.Fatal(results)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	r.expectValues(m, map[string]string{"Total__c": "10", "Status__c": "NULL"})
}

// Products keep an Opportunity's Amount: an update of it changes nothing, so
// it doesn't re-evaluate, even next to an unmarked one that does change.
func TestWorkflowReevaluationDroppedValue(t *testing.T) {
	r := newRollupDB(t)
	opp, entry := pricedOpportunity(r.binDB, "999")
	r.create("OpportunityLineItem", with(numbers("Quantity", "2", "UnitPrice", "50"), "OpportunityId", opp, "PricebookEntryId", entry))
	amount := computed("amount", "Amount", "5")
	amount.Reevaluate = true
	installUpdates(r.binDB, "Opportunity", []workflow.FieldUpdate{amount, literal("next", "NextStep", "seen")},
		updating("Amount", `Description = "go"`, "amount", "next"), updating("Seen", `NextStep = "seen"`))
	check := recordWorkflow(t)
	r.update("Opportunity", opp, map[string]any{"Description": "go"})
	check("Amount")
	if got := r.text("SELECT amount::int::text||next_step FROM public.opportunities WHERE tenant_id=$1 AND id=$2", opp); got != "100seen" {
		t.Fatal(got)
	}
}
