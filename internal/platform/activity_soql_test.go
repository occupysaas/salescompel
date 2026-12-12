package platform

import (
	"context"
	"fmt"
	"testing"

	"salescompel/internal/metadata"
	soqlpkg "salescompel/internal/soql"
)

func linkedTask(t *testing.T, f writeFixture, what string) string {
	t.Helper()
	who := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Walker"})
	return mustCreate(t, f, f.user, "Task", map[string]any{"WhoId": who, "WhatId": what})
}

func dealTask(t *testing.T) (writeFixture, string) {
	t.Helper()
	f := newWriteFixture(t)
	return f, linkedTask(t, f, mustCreate(t, f, f.user, "Opportunity", opportunityData()))
}

func TestWhoWhatNameAndType(t *testing.T) {
	f, id := dealTask(t)
	r := queryAs(t, f, f.user, "SELECT Who.Name, Who.Type, What.Name, What.Type FROM Task WHERE Id='"+id+"'").Records[0]
	who := r["Who"].(map[string]any)
	what := r["What"].(map[string]any)
	if who["Name"] != "Walker" || who["Type"] != "Contact" || what["Name"] != "Deal" || what["Type"] != "Opportunity" {
		t.Fatal(r)
	}
}

func TestWhereWhatType(t *testing.T) {
	f, id := dealTask(t)
	linkedTask(t, f, f.account)
	if got := names(queryAs(t, f, f.user, "SELECT Id FROM Task WHERE What.Type='Opportunity'"), "Id"); got != id {
		t.Fatal(got)
	}
}

func TestWhereWhoName(t *testing.T) {
	f, id := dealTask(t)
	mustCreate(t, f, f.user, "Task", map[string]any{"Subject": "Unlinked"})
	if got := names(queryAs(t, f, f.user, "SELECT Id FROM Task WHERE Who.Name='Walker'"), "Id"); got != id {
		t.Fatal(got)
	}
}

func TestGroupByWhatName(t *testing.T) {
	f := newWriteFixture(t)
	linkedTask(t, f, f.account)
	linkedTask(t, f, f.account)
	r := queryAs(t, f, f.user, "SELECT What.Name, COUNT(Id) n FROM Task GROUP BY What.Name").Records
	if len(r) != 1 || fmt.Sprint(r[0]["n"]) != "2" {
		t.Fatal(r)
	}
}

func TestOrderByWhatName(t *testing.T) {
	f, deal := dealTask(t)
	account := linkedTask(t, f, f.account)
	r := queryAs(t, f, f.user, "SELECT Id FROM Task ORDER BY What.Name DESC").Records
	if len(r) != 2 || r[0]["Id"] != account || r[1]["Id"] != deal {
		t.Fatal(r)
	}
}

func hiddenWhatTask(t *testing.T) (activityAccessFixture, string) {
	t.Helper()
	f := newActivityAccessFixture(t)
	id := mustCreate(t, f.writeFixture, f.user, "Task", map[string]any{"OwnerId": f.peer, "WhatId": f.parent})
	return f, id
}

func TestWhatNameHiddenWithoutAccess(t *testing.T) {
	f, id := hiddenWhatTask(t)
	r := queryAs(t, f.writeFixture, f.peer, "SELECT What.Name FROM Task WHERE Id='"+id+"'").Records
	if len(r) != 1 || r[0]["What"] != nil {
		t.Fatal(r)
	}
}

func TestWhereWhatNameNoLeak(t *testing.T) {
	f, id := hiddenWhatTask(t)
	f.visible(t, f.peer, "Task", id, true)
	q := "SELECT Id FROM Task WHERE What.Name='Private account'"
	if r := queryAs(t, f.writeFixture, f.peer, q); r.TotalSize != 0 {
		t.Fatal(r)
	}
	f.share(t, "Read")
	if got := names(queryAs(t, f.writeFixture, f.peer, q), "Id"); got != id {
		t.Fatal(got)
	}
}

func TestWhatNameCustomObject(t *testing.T) {
	f := newWriteFixture(t)
	o, err := metadata.CreateObject(t.Context(), f.s.pool, f.tenant, metadata.ObjectInput{Name: "Widget__c", Label: "Widget", PluralLabel: "Widgets"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.s.pool.Exec(context.Background(), "DROP TABLE IF EXISTS "+o.TableSQL()+" CASCADE") })
	id := linkedTask(t, f, mustCreate(t, f, f.user, o.Name, map[string]any{"Name": "Custom target"}))
	r := queryAs(t, f, f.user, "SELECT What.Name,What.Type FROM Task WHERE Id='"+id+"'").Records[0]["What"].(map[string]any)
	if r["Name"] != "Custom target" || r["Type"] != o.Name {
		t.Fatal(r)
	}
}

func TestNoteParentName(t *testing.T) {
	f := newWriteFixture(t)
	id := mustCreate(t, f, f.user, "Note", map[string]any{"Title": "Memo", "ParentId": f.account})
	r := queryAs(t, f, f.user, "SELECT Parent.Name FROM Note WHERE Id='"+id+"'").Records[0]
	if r["Parent"].(map[string]any)["Name"] != "Write fixture" {
		t.Fatal(r)
	}
}

func TestTypeofStillRefused(t *testing.T) {
	f := newWriteFixture(t)
	err := as(t, f, f.user, func(s *Store, p Principal) error {
		_, err := s.recordTx(p).Query(t.Context(), "SELECT TYPEOF What WHEN Account THEN Name END FROM Task", soqlpkg.Options{})
		return err
	})
	wantCode(t, "TYPEOF", err, "MALFORMED_QUERY")
}
