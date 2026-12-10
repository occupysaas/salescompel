package load

import (
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

func TestChooseID(t *testing.T) {
	tt := newTestTenant(t)
	taken := sfID("001000000000Ci1")
	tt.create("Account", map[string]any{"Id": taken, "Name": "Taken"}, true)
	bad := sfID("001000000000Ci3")
	bad = bad[:15] + "ZZZ"
	cases := []struct{ source, id, reason string }{
		{sfID("001000000000Ci9"), sfID("001000000000Ci9"), ""},
		{"001000000000Ci9", sfID("001000000000Ci9"), ""},
		{sfID("003000000000Ci1"), "", "prefix-mismatch"},
		{taken, "", "id-taken"},
		{taken[:15], "", "id-taken"},
		{bad, "", "id-malformed"},
		{"", "", "id-malformed"},
		{"001short", "", "id-malformed"},
	}
	tt.inTx(func(tx pgx.Tx) {
		cat, err := metadata.Load(tt.ctx, tx, tt.tenant)
		if err != nil {
			t.Fatal(err)
		}
		o, err := cat.Object("Account")
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cases {
			id, reason, err := chooseID(tt.ctx, tx, o, c.source)
			if err != nil || id != c.id || reason != c.reason {
				t.Errorf("chooseID(%q) = %q %q %v, want %q %q", c.source, id, reason, err, c.id, c.reason)
			}
		}
	})
}

// An ID held by a deleted record (the recycle bin) is taken too.
func TestChooseIDRecycleBin(t *testing.T) {
	tt := newTestTenant(t)
	id := sfID("001000000000Rb1")
	tt.create("Account", map[string]any{"Id": id, "Name": "Deleted"}, true)
	tt.deleteRecord("Account", id)
	tt.inTx(func(tx pgx.Tx) {
		cat, err := metadata.Load(tt.ctx, tx, tt.tenant)
		if err != nil {
			t.Fatal(err)
		}
		o, _ := cat.Object("Account")
		if _, reason, err := chooseID(tt.ctx, tx, o, id); err != nil || reason != "id-taken" {
			t.Fatalf("binned id: %q %v", reason, err)
		}
	})
}

func TestUnresolvedNillableNulled(t *testing.T) {
	tt := newTestTenant(t)
	var b strings.Builder
	b.WriteString("Id,LastName,AccountId\n")
	for i := 1; i <= 7; i++ {
		b.WriteString(sfID("003000000000Un"+string(rune('0'+i))) + ",Lost," + sfID("001000000000Un"+string(rune('0'+i))) + "\n")
	}
	in, _ := writeCSVs(t, map[string]string{"Contact.csv": b.String()})
	l := tt.loader(in, "h", Options{})
	tt.loadThrough(l)
	rows := tt.query("SELECT AccountId FROM Contact")
	if len(rows) != 7 {
		t.Fatalf("contacts %d", len(rows))
	}
	for _, r := range rows {
		if r["AccountId"] != nil {
			t.Fatalf("AccountId %v, want null", r["AccountId"])
		}
	}
	c := tt.stepCounts(l, "Contact")
	if c.Unresolved["AccountId"] != 7 || !reflect.DeepEqual(c.FirstRows["reference-unresolved:AccountId"], []int64{1, 2, 3, 4, 5}) {
		t.Fatalf("counts %+v", c)
	}
}

func TestUnresolvedRequiredFails(t *testing.T) {
	tt := newTestTenant(t)
	opp, con := sfID("006000000000Ur1"), sfID("003000000000Ur1")
	in, _ := writeCSVs(t, map[string]string{
		"Opportunity.csv":            "Id,Name,StageName,CloseDate\n" + opp + ",Deal,Prospecting,2025-01-31\n",
		"Contact.csv":                "Id,LastName\n" + con + ",Role\n",
		"OpportunityContactRole.csv": "Id,OpportunityId,ContactId\n" + sfID("00K000000000Ur1") + "," + opp + "," + con + "\n" + sfID("00K000000000Ur2") + "," + opp + "," + sfID("003000000000Ur9") + "\n",
	})
	l := tt.loader(in, "h", Options{})
	tt.loadThrough(l)
	if rows := tt.query("SELECT Id FROM OpportunityContactRole"); len(rows) != 1 {
		t.Fatalf("roles %v", rows)
	}
	if outcome, code, fields := tt.outcome(l, "OpportunityContactRole", 2); outcome != "failed" || code != "INVALID_CROSS_REFERENCE_KEY" || fields != "ContactId" {
		t.Fatalf("row 2: %s %s %s", outcome, code, fields)
	}
	if c := tt.stepCounts(l, "OpportunityContactRole"); c.Loaded != 1 || c.Failed["INVALID_CROSS_REFERENCE_KEY"] != 1 {
		t.Fatalf("counts %+v", c)
	}
}

// An owner who can't read the object is accepted in load mode and counted
// as an owner-no-read warning.
func TestOwnerNoReadWarned(t *testing.T) {
	tt := newTestTenant(t)
	owner := sfID("005000000000Nr1")
	tt.addUser(owner, tt.tenant+".min@example.invalid", tt.tenant+".min@example.invalid", "Minimum Access", true)
	in, _ := writeCSVs(t, map[string]string{
		"User.csv":    userHeader + userRow(owner, tt.tenant+".min@example.invalid", tt.tenant+".min@example.invalid", ""),
		"Account.csv": "Id,Name,OwnerId\n" + sfID("001000000000Nr1") + ",Unread," + owner + "\n" + sfID("001000000000Nr2") + ",Mine,\n",
	})
	l := tt.loader(in, "h", Options{})
	tt.loadThrough(l)
	if rows := tt.query("SELECT OwnerId FROM Account WHERE Name='Unread'"); len(rows) != 1 || rows[0]["OwnerId"] != owner {
		t.Fatalf("account %v", rows)
	}
	c := tt.stepCounts(l, "Account")
	if c.Loaded != 2 || c.Warnings["owner-no-read"] != 1 || !reflect.DeepEqual(c.FirstRows["owner-no-read"], []int64{1}) {
		t.Fatalf("counts %+v", c)
	}
}
