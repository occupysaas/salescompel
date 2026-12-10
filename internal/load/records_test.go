package load

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bundle"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/records"
	"salescompel/internal/soql"
)

// stepCounts is the records step's counts for object.
func (tt *testTenant) stepCounts(l *Loader, object string) StepCounts {
	tt.t.Helper()
	var c StepCounts
	raw := tt.text("SELECT counts::text FROM sc_load.steps WHERE tenant_id=$1 AND run_id=$2 AND phase='records' AND object=$3 AND pass=1", l.run.ID, object)
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		tt.t.Fatal(err)
	}
	return c
}

// loadThrough runs the users and records phases.
func (tt *testTenant) loadThrough(l *Loader) {
	tt.t.Helper()
	tt.mustLoadUsers(l)
	if err := l.loadRecords(tt.ctx); err != nil {
		tt.t.Fatal(err)
	}
}

// query runs SOQL as the admin, outside load mode.
func (tt *testTenant) query(text string) []map[string]any {
	tt.t.Helper()
	var out []map[string]any
	p := policy.Principal{Tenant: tt.tenant, User: tt.admin, Username: tt.login}
	err := testBinder{tt.pool}.Within(tt.ctx, p, func(_ pgx.Tx, ops *records.Tx) error {
		res, err := ops.Query(tt.ctx, text, soql.Options{})
		out = res.Records
		return err
	})
	if err != nil {
		tt.t.Fatal(text, err)
	}
	return out
}

// create makes a record as the admin; load mode keeps an Id in data.
func (tt *testTenant) create(object string, data map[string]any, load bool) string {
	tt.t.Helper()
	var id string
	p := policy.Principal{Tenant: tt.tenant, User: tt.admin, Username: tt.login, Load: load}
	err := testBinder{tt.pool}.Within(tt.ctx, p, func(_ pgx.Tx, ops *records.Tx) error {
		var err error
		id, err = ops.Create(tt.ctx, object, data)
		return err
	})
	if err != nil {
		tt.t.Fatal(err)
	}
	return id
}

func (tt *testTenant) deleteRecord(object, id string) {
	tt.t.Helper()
	p := policy.Principal{Tenant: tt.tenant, User: tt.admin, Username: tt.login}
	if err := (testBinder{tt.pool}).Within(tt.ctx, p, func(_ pgx.Tx, ops *records.Tx) error {
		return ops.Delete(tt.ctx, object, id)
	}); err != nil {
		tt.t.Fatal(err)
	}
}

func (tt *testTenant) outcome(l *Loader, object string, row int) (string, string, string) {
	tt.t.Helper()
	var outcome, code string
	var fields []string
	err := tt.pool.QueryRow(tt.ctx, `SELECT outcome,coalesce(code,''),coalesce(fields,'{}') FROM sc_load.row_outcomes
		WHERE tenant_id=$1 AND run_id=$2 AND object=$3 AND row_no=$4`, tt.tenant, l.run.ID, object, row).Scan(&outcome, &code, &fields)
	if err != nil {
		tt.t.Fatalf("outcome %s row %d: %v", object, row, err)
	}
	return outcome, code, strings.Join(fields, ",")
}

func TestRecordsKeepSourceIDs(t *testing.T) {
	tt := newTestTenant(t)
	in, err := bundle.Open([]string{filepath.Join("testdata", "records")}, bundle.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { in.Close() })
	var progress strings.Builder
	l := tt.loader(in, "h", Options{Progress: &progress})
	tt.loadThrough(l)
	a1, a2 := "001000000000Ac1AAE", "001000000000Ac2AAE"
	rows := tt.query("SELECT Id,Name,CreatedDate,LastModifiedDate FROM Account ORDER BY Name")
	if len(rows) != 2 || rows[0]["Id"] != a1 || rows[1]["Id"] != a2 {
		t.Fatalf("accounts %v", rows)
	}
	if got := fmt.Sprint(rows[0]["CreatedDate"]); !strings.HasPrefix(got, "2024-01-02T03:04:05") {
		t.Fatalf("CreatedDate %s, want the source value", got)
	}
	contacts := tt.query("SELECT Id,AccountId FROM Contact ORDER BY FirstName")
	if len(contacts) != 3 || contacts[0]["Id"] != "003000000000Co1AAE" || contacts[0]["AccountId"] != a1 || contacts[1]["AccountId"] != a2 || contacts[2]["AccountId"] != nil {
		t.Fatalf("contacts %v", contacts)
	}
	if target, object := tt.mapped(l, a1); target != a1 || object != "Account" {
		t.Fatalf("map %s %s", target, object)
	}
	want := "records Account pass 1: 2 rows committed\nrecords Contact pass 1: 3 rows committed\n"
	if progress.String() != want {
		t.Fatalf("progress %q, want %q", progress.String(), want)
	}
	if l.run.Phase != "records" {
		t.Fatalf("phase %q", l.run.Phase)
	}
	if c := tt.stepCounts(l, "Contact"); c.Loaded != 3 || c.InputRows != 3 {
		t.Fatalf("contact counts %+v", c)
	}
}

func TestRecordsMixed15And18(t *testing.T) {
	tt := newTestTenant(t)
	acct := sfID("001000000000Mx1")
	con15 := "003000000000Mx1"
	in, _ := writeCSVs(t, map[string]string{
		"Account.csv": "Id,Name\n" + acct + ",Mixed\n",
		"Contact.csv": "Id,LastName,AccountId\n" + con15 + ",Fifteen," + acct[:15] + "\n",
	})
	l := tt.loader(in, "h", Options{})
	tt.loadThrough(l)
	rows := tt.query("SELECT Id,AccountId FROM Contact")
	if len(rows) != 1 || rows[0]["Id"] != sfID(con15) || rows[0]["AccountId"] != acct {
		t.Fatalf("contact %v", rows)
	}
}

func TestHeaderCase(t *testing.T) {
	tt := newTestTenant(t)
	owner, acct := sfID("005000000000Hc1"), sfID("001000000000Hc1")
	in, _ := writeCSVs(t, map[string]string{
		"Account.csv": "NAME,createddate,OWNERID,ID\nCased,2023-05-06T07:08:09.000Z," + owner + "," + acct + "\n",
	})
	l := tt.loader(in, "h", Options{})
	tt.loadThrough(l)
	rows := tt.query("SELECT Id,Name,OwnerId,CreatedDate FROM Account")
	if len(rows) != 1 || rows[0]["Id"] != acct || rows[0]["Name"] != "Cased" || rows[0]["OwnerId"] != owner {
		t.Fatalf("account %v", rows)
	}
	if got := fmt.Sprint(rows[0]["CreatedDate"]); !strings.HasPrefix(got, "2023-05-06T07:08:09") {
		t.Fatalf("CreatedDate %s", got)
	}
}

func TestRecordsRemapTaken(t *testing.T) {
	tt := newTestTenant(t)
	taken := sfID("001000000000Tk1")
	tt.create("Account", map[string]any{"Id": taken, "Name": "Already here"}, true)
	con := sfID("003000000000Tk1")
	in, _ := writeCSVs(t, map[string]string{
		"Account.csv": "Id,Name\n" + taken + ",Source\n",
		"Contact.csv": "Id,LastName,AccountId\n" + con + ",Ref," + taken + "\n",
	})
	l := tt.loader(in, "h", Options{})
	tt.loadThrough(l)
	newID, _ := tt.mapped(l, taken)
	if newID == taken || !strings.HasPrefix(newID, "001") {
		t.Fatalf("taken id mapped to %s", newID)
	}
	if rows := tt.query("SELECT AccountId FROM Contact"); len(rows) != 1 || rows[0]["AccountId"] != newID {
		t.Fatalf("contact %v, want AccountId %s", rows, newID)
	}
	c := tt.stepCounts(l, "Account")
	if c.Remapped["id-taken"] != 1 || !reflect.DeepEqual(c.FirstRows["id-remapped:id-taken"], []int64{1}) {
		t.Fatalf("counts %+v", c)
	}
}

func (tt *testTenant) customObject(name string) metadata.Object {
	tt.t.Helper()
	o, err := metadata.CreateObject(tt.ctx, tt.pool, tt.tenant, metadata.ObjectInput{Name: name, Label: "Widget", PluralLabel: "Widgets"})
	if err != nil {
		tt.t.Fatal(err)
	}
	return o
}

func widgetRows(prefix string, n int) string {
	var b strings.Builder
	b.WriteString("Id,Name\n")
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "%s,Widget %d\n", sfID(fmt.Sprintf("%s000000000W%02d", prefix, i)), i)
	}
	return b.String()
}

func TestCustomPrefixAdopted(t *testing.T) {
	tt := newTestTenant(t)
	tt.customObject("Widget__c")
	in, _ := writeCSVs(t, map[string]string{"Widget__c.csv": widgetRows("a0X", 2)})
	l := tt.loader(in, "h", Options{})
	tt.loadThrough(l)
	if p := tt.text("SELECT prefix FROM sc_catalog.objects WHERE tenant_id=$1 AND api_name='Widget__c'"); p != "a0X" {
		t.Fatalf("prefix %s, want a0X", p)
	}
	rows := tt.query("SELECT Id FROM Widget__c ORDER BY Name")
	if len(rows) != 2 || rows[0]["Id"] != sfID("a0X000000000W01") {
		t.Fatalf("widgets %v", rows)
	}
	if c := tt.stepCounts(l, "Widget__c"); c.Loaded != 2 || len(c.Remapped) != 0 || c.PrefixNotAdopted != "" {
		t.Fatalf("counts %+v", c)
	}
}

func TestCustomPrefixNotAdopted(t *testing.T) {
	tt := newTestTenant(t)
	o := tt.customObject("Widget__c")
	tt.create("Widget__c", map[string]any{"Name": "Existing"}, false)
	in, _ := writeCSVs(t, map[string]string{"Widget__c.csv": widgetRows("a0X", 2)})
	l := tt.loader(in, "h", Options{})
	tt.loadThrough(l)
	if p := tt.text("SELECT prefix FROM sc_catalog.objects WHERE tenant_id=$1 AND api_name='Widget__c'"); p != o.Prefix {
		t.Fatalf("prefix %s, want %s kept", p, o.Prefix)
	}
	c := tt.stepCounts(l, "Widget__c")
	if c.Loaded != 2 || c.PrefixNotAdopted != "object-has-records" || c.Warnings["prefix-not-adopted"] != 1 || c.Remapped["prefix-mismatch"] != 2 {
		t.Fatalf("counts %+v", c)
	}
	if got, _ := tt.mapped(l, sfID("a0X000000000W01")); !strings.HasPrefix(got, o.Prefix) {
		t.Fatalf("remapped to %s", got)
	}
}

func TestSelfReferenceNullInPass1(t *testing.T) {
	tt := newTestTenant(t)
	parent, child := sfID("701000000000Sp1"), sfID("701000000000Sc1")
	in, _ := writeCSVs(t, map[string]string{
		"Campaign.csv": "Id,Name,ParentId\n" + parent + ",Parent,\n" + child + ",Child," + parent + "\n",
	})
	l := tt.loader(in, "h", Options{})
	tt.loadThrough(l)
	rows := tt.query("SELECT Id,ParentId FROM Campaign WHERE Name='Child'")
	if len(rows) != 1 || rows[0]["Id"] != child || rows[0]["ParentId"] != nil {
		t.Fatalf("child %v", rows)
	}
	if c := tt.stepCounts(l, "Campaign"); c.Deferred["ParentId"] != 1 || c.Loaded != 2 {
		t.Fatalf("counts %+v", c)
	}
}

func TestValueRejectedFailsRow(t *testing.T) {
	tt := newTestTenant(t)
	in, _ := writeCSVs(t, map[string]string{
		"Contact.csv": "Id,LastName,Birthdate\n" + sfID("003000000000Vr1") + ",One,1990-01-02\n" +
			sfID("003000000000Vr2") + ",Two,not-a-date\n" + sfID("003000000000Vr3") + ",Three,\n",
	})
	l := tt.loader(in, "h", Options{})
	tt.loadThrough(l)
	if rows := tt.query("SELECT LastName FROM Contact ORDER BY LastName"); len(rows) != 2 {
		t.Fatalf("contacts %v", rows)
	}
	if outcome, code, fields := tt.outcome(l, "Contact", 2); outcome != "failed" || code != "INVALID_FIELD" || fields != "Birthdate" {
		t.Fatalf("row 2: %s %s %s", outcome, code, fields)
	}
	if c := tt.stepCounts(l, "Contact"); c.Loaded != 2 || c.Failed["INVALID_FIELD"] != 1 {
		t.Fatalf("counts %+v", c)
	}
}

func TestAlreadyLoadedSkipped(t *testing.T) {
	tt := newTestTenant(t)
	in, _ := writeCSVs(t, map[string]string{
		"Account.csv": "Id,Name\n" + sfID("001000000000Al1") + ",A\n" + sfID("001000000000Al2") + ",B\n",
	})
	l := tt.loader(in, "h", Options{})
	tt.loadThrough(l)
	tt.unlockAll()
	if err := Abandon(tt.ctx, tt.pool, tt.tenant); err != nil {
		t.Fatal(err)
	}
	again := tt.loader(in, "h2", Options{})
	tt.loadThrough(again)
	if c := tt.stepCounts(again, "Account"); c.Already != 2 || c.Loaded != 0 || c.InputRows != 2 {
		t.Fatalf("counts %+v", c)
	}
	if n := len(tt.query("SELECT Id FROM Account")); n != 2 {
		t.Fatalf("%d accounts after rerun", n)
	}
}

// cancelAfter cancels after n progress lines.
type cancelAfter struct {
	n      int
	cancel context.CancelFunc
	lines  []string
}

func (c *cancelAfter) Write(p []byte) (int, error) {
	c.lines = append(c.lines, strings.TrimSpace(string(p)))
	if len(c.lines) == c.n {
		c.cancel()
	}
	return len(p), nil
}

func TestCheckpointResume(t *testing.T) {
	tt := newTestTenant(t)
	var b strings.Builder
	b.WriteString("Id,Name\n")
	for i := 1; i <= 1000; i++ {
		fmt.Fprintf(&b, "%s,Account %d\n", sfID(fmt.Sprintf("001AA%010d", i)), i)
	}
	in, _ := writeCSVs(t, map[string]string{"Account.csv": b.String()})
	ctx, cancel := context.WithCancel(tt.ctx)
	defer cancel()
	stop := &cancelAfter{n: 2, cancel: cancel}
	l := tt.loader(in, "h", Options{Progress: stop})
	tt.mustLoadUsers(l)
	if err := l.loadRecords(ctx); err == nil {
		t.Fatal("canceled load returned nil")
	}
	if n := len(tt.query("SELECT Id FROM Account")); n != 400 {
		t.Fatalf("%d accounts after stop, want 400", n)
	}
	var progress strings.Builder
	l.opts.Progress = &progress
	if err := l.loadRecords(tt.ctx); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(progress.String(), "records Account pass 1: 600 rows committed\n") {
		t.Fatalf("resume progress %q", progress.String())
	}
	if n := len(tt.query("SELECT Id FROM Account")); n != 1000 {
		t.Fatalf("%d accounts, want 1000", n)
	}
	if c := tt.stepCounts(l, "Account"); c.Loaded != 1000 || c.InputRows != 1000 {
		t.Fatalf("counts %+v", c)
	}
}

func TestIdColumnMissingRefused(t *testing.T) {
	tt := newTestTenant(t)
	in, _ := writeCSVs(t, map[string]string{"Account.csv": "Name\nA\nB\n"})
	l := tt.loader(in, "h", Options{})
	tt.loadThrough(l)
	if n := len(tt.query("SELECT Id FROM Account")); n != 0 {
		t.Fatalf("%d accounts", n)
	}
	if c := tt.stepCounts(l, "Account"); c.Skipped["id-column-missing"] != 2 {
		t.Fatalf("counts %+v", c)
	}
	if outcome, code, _ := tt.outcome(l, "Account", 1); outcome != "skipped" || code != "id-column-missing" {
		t.Fatalf("row 1: %s %s", outcome, code)
	}
}

func TestSourceDeletedSkipped(t *testing.T) {
	tt := newTestTenant(t)
	in, _ := writeCSVs(t, map[string]string{
		"Account.csv": "Id,Name,IsDeleted\n" + sfID("001000000000Sd1") + ",Live,false\n" + sfID("001000000000Sd2") + ",Gone,true\n",
	})
	l := tt.loader(in, "h", Options{})
	tt.loadThrough(l)
	if rows := tt.query("SELECT Name FROM Account"); len(rows) != 1 || rows[0]["Name"] != "Live" {
		t.Fatalf("accounts %v", rows)
	}
	if outcome, code, _ := tt.outcome(l, "Account", 2); outcome != "skipped" || code != "source-deleted" {
		t.Fatalf("row 2: %s %s", outcome, code)
	}
}

func TestCountsAddUp(t *testing.T) {
	tt := newTestTenant(t)
	dup := sfID("001000000000Cu1")
	files := map[string]string{
		"Account.csv": "Id,Name,IsDeleted\n" + dup + ",A,false\n" + dup + ",A again,false\n" + sfID("001000000000Cu2") + ",Gone,true\n,No id,false\n",
		"Contact.csv": "Id,LastName,Birthdate,AccountId\n" + sfID("003000000000Cu1") + ",Ok,," + dup + "\n" +
			sfID("003000000000Cu2") + ",Bad,nope,\n" + sfID("003000000000Cu3") + ",,,\n" + sfID("003000000000Cu4") + ",Lost,," + sfID("001000000000Zz9") + "\n",
		"Campaign.csv": "Name\nNo id column\n",
	}
	in, dir := writeCSVs(t, files)
	l := tt.loader(in, "h", Options{})
	tt.loadThrough(l)
	for name := range files {
		object := strings.TrimSuffix(name, ".csv")
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		rows := int64(strings.Count(string(raw), "\n") - 1)
		c := tt.stepCounts(l, object)
		total := c.Loaded + c.Already
		for _, n := range c.Skipped {
			total += n
		}
		for _, n := range c.Failed {
			total += n
		}
		if total != rows || c.InputRows != rows {
			t.Errorf("%s: counts %+v add to %d, want %d", object, c, total, rows)
		}
	}
}

// Derived work a load defers is kept in the step's counts for the derived
// phase.
func TestDerivedTouchesRecorded(t *testing.T) {
	tt := newTestTenant(t)
	camp, con := sfID("701000000000Dt1"), sfID("003000000000Dt1")
	in, _ := writeCSVs(t, map[string]string{
		"Campaign.csv":             "Id,Name\n" + camp + ",Drive\n",
		"Contact.csv":              "Id,LastName\n" + con + ",Member\n",
		"CampaignMemberStatus.csv": "Id,CampaignId,Label,HasResponded,IsDefault\n" + sfID("01Y000000000Dt1") + "," + camp + ",Sent,false,true\n",
		"CampaignMember.csv":       "Id,CampaignId,ContactId,Status\n" + sfID("00v000000000Dt1") + "," + camp + "," + con + ",Sent\n",
	})
	l := tt.loader(in, "h", Options{})
	tt.loadThrough(l)
	c := tt.stepCounts(l, "CampaignMember")
	if c.Loaded != 1 || !reflect.DeepEqual(c.Derived, []DerivedParent{{"Campaign", camp}}) {
		t.Fatalf("counts %+v", c)
	}
}
