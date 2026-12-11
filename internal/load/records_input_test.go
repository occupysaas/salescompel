package load

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/metadata"
)

// Stored fields a load-mode insert can't take (an auto-number Name) are
// listed for the report; system columns and computed names are not.
func TestIgnoredColumnsListed(t *testing.T) {
	tt := newTestTenant(t)
	if _, err := metadata.CreateObject(tt.ctx, tt.pool, tt.tenant, metadata.ObjectInput{Name: "Ticket__c", Label: "Ticket", PluralLabel: "Tickets",
		NameType: "AutoNumber", DisplayFormat: "T-{0000}", StartingNumber: 1}); err != nil {
		t.Fatal(err)
	}
	in, _ := writeCSVs(t, map[string]string{
		"Ticket__c.csv": "Id,Name,SystemModstamp\n" + sfID("a0T000000000Ig1") + ",T-0042,2024-01-01T00:00:00.000Z\n",
		"Contact.csv":   "Id,FirstName,LastName,Name\n" + sfID("003000000000Ig1") + ",Ann,Example,Ann Example\n",
	})
	l := tt.loader(in, "h", Options{})
	tt.loadThrough(l)
	if c := tt.stepCounts(l, "Ticket__c"); c.Loaded != 1 || !reflect.DeepEqual(c.IgnoredColumns, []string{"Name"}) {
		t.Fatalf("ticket counts %+v", c)
	}
	if c := tt.stepCounts(l, "Contact"); c.Loaded != 1 || len(c.IgnoredColumns) != 0 {
		t.Fatalf("contact counts %+v", c)
	}
}

// A malformed record stops the step: the rows after it would have no
// outcome, so the step isn't marked done and the phase doesn't complete.
func TestInputProblemStopsStep(t *testing.T) {
	tt := newTestTenant(t)
	in, _ := writeCSVs(t, map[string]string{
		"Account.csv": "Id,Name\n" + sfID("001000000000Ip1") + ",One\n" + sfID("001000000000Ip2") + ",Two\n" +
			sfID("001000000000Ip3") + ",Three,extra\n" + sfID("001000000000Ip4") + ",Four\n",
	})
	l := tt.loader(in, "h", Options{})
	// The users phase reads every file's owner columns, so it stops too.
	if err := l.loadUsers(tt.ctx); !errors.Is(err, ErrInputProblem) {
		t.Fatalf("users phase: %v", err)
	}
	tt.inTx(func(tx pgx.Tx) {
		if err := l.run.CompletePhase(tt.ctx, tx, "users"); err != nil {
			t.Fatal(err)
		}
	})
	err := l.loadRecords(tt.ctx)
	if !errors.Is(err, ErrInputProblem) || !strings.Contains(err.Error(), "csv-malformed") || !strings.Contains(err.Error(), "row 3") {
		t.Fatalf("err %v", err)
	}
	if n := tt.count("SELECT count(*) FROM sc_load.steps WHERE tenant_id=$1 AND run_id=$2 AND phase='records' AND done", l.run.ID); n != 0 {
		t.Fatalf("%d done steps", n)
	}
	if l.run.Phase == "records" {
		t.Fatal("records phase completed")
	}
}

func TestEachRowProblem(t *testing.T) {
	in, _ := writeCSVs(t, map[string]string{"User.csv": "Id,Username\na,b\nc,d,e\n"})
	var seen int
	err := eachRow(objectFile(in, "User"), func(int, map[string]string) error { seen++; return nil })
	if !errors.Is(err, ErrInputProblem) || seen != 1 {
		t.Fatalf("err %v after %d rows", err, seen)
	}
}

// A row whose insert fails inside SQL (a unique violation) rolls back to its
// savepoint alone; its neighbors in the chunk load.
func TestDuplicateRowRollsBack(t *testing.T) {
	tt := newTestTenant(t)
	camp, con1, con2 := sfID("701000000000Dr1"), sfID("003000000000Dr1"), sfID("003000000000Dr2")
	in, _ := writeCSVs(t, map[string]string{
		"Campaign.csv":             "Id,Name\n" + camp + ",Drive\n",
		"Contact.csv":              "Id,LastName\n" + con1 + ",One\n" + con2 + ",Two\n",
		"CampaignMemberStatus.csv": "Id,CampaignId,Label,HasResponded,IsDefault\n" + sfID("01Y000000000Dr1") + "," + camp + ",Sent,false,true\n",
		"CampaignMember.csv": "Id,CampaignId,ContactId,Status\n" + sfID("00v000000000Dr1") + "," + camp + "," + con1 + ",Sent\n" +
			sfID("00v000000000Dr2") + "," + camp + "," + con1 + ",Sent\n" + sfID("00v000000000Dr3") + "," + camp + "," + con2 + ",Sent\n",
	})
	l := tt.loader(in, "h", Options{})
	tt.loadThrough(l)
	if outcome, code, _ := tt.outcome(l, "CampaignMember", 2); outcome != "failed" || code != "DUPLICATE_VALUE" {
		t.Fatalf("row 2: %s %s", outcome, code)
	}
	c := tt.stepCounts(l, "CampaignMember")
	if c.Loaded != 2 || c.Failed["DUPLICATE_VALUE"] != 1 || c.InputRows != 3 {
		t.Fatalf("counts %+v", c)
	}
	if n := len(tt.query("SELECT Id FROM CampaignMember")); n != 2 {
		t.Fatalf("%d members", n)
	}
	if n := tt.count("SELECT count(*) FROM sc_load.id_map WHERE tenant_id=$1 AND object='CampaignMember'"); n != 2 {
		t.Fatalf("%d member map rows, want 2", n)
	}
}
