package platform

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

func leadData() map[string]any {
	return map[string]any{"LastName": "Prospect", "Company": "Acme"}
}

// markConverted sets the state that only lead conversion can set.
func markConverted(t *testing.T, f writeFixture, id string) {
	t.Helper()
	tag, e := f.s.pool.Exec(context.Background(), "UPDATE leads SET is_converted=true,converted_date='2026-12-03',status='Qualified' WHERE tenant_id=$1 AND id=$2", f.tenant, id)
	if e != nil || tag.RowsAffected() != 1 {
		t.Fatal(tag, e)
	}
}

func leadStatus(t *testing.T, f writeFixture, id string) string {
	t.Helper()
	var status string
	if e := f.s.pool.QueryRow(context.Background(), "SELECT status FROM leads WHERE tenant_id=$1 AND id=$2", f.tenant, id).Scan(&status); e != nil {
		t.Fatal(e)
	}
	return status
}

func TestLeadStatusRules(t *testing.T) {
	f := newWriteFixture(t)
	id := mustCreate(t, f, f.user, "Lead", leadData())
	if got := leadStatus(t, f, id); got != "Open" {
		t.Fatalf("default status %q", got)
	}
	// Open statuses and values outside the list are ordinary writes.
	for _, status := range []string{"Contacted", "Unqualified", "Waiting for budget"} {
		if e := updateAs(t, f, f.user, "Lead", id, map[string]any{"Status": status}); e != nil || leadStatus(t, f, id) != status {
			t.Fatal(status, e)
		}
	}
	// The list is matched exactly, as for opportunity stages. IsConverted, not
	// the text, says whether a lead is converted.
	if e := updateAs(t, f, f.user, "Lead", id, map[string]any{"Status": "qualified"}); e != nil {
		t.Fatal(e)
	}
	if e := updateAs(t, f, f.user, "Lead", id, map[string]any{"Status": "Waiting for budget"}); e != nil {
		t.Fatal(e)
	}
	// A converted status never converts a lead, so it is refused.
	wantCode(t, "update to a converted status", updateAs(t, f, f.user, "Lead", id, map[string]any{"status": "Qualified"}), "FIELD_INTEGRITY_EXCEPTION")
	if got := leadStatus(t, f, id); got != "Waiting for budget" {
		t.Fatalf("refused update changed the status to %q", got)
	}
	data := leadData()
	data["Status"] = "Qualified"
	_, e := createAs(t, f, f.user, "Lead", data)
	wantCode(t, "create with a converted status", e, "FIELD_INTEGRITY_EXCEPTION")
	for _, bad := range []any{nil, ""} {
		if e := updateAs(t, f, f.user, "Lead", id, map[string]any{"Status": bad}); e == nil {
			t.Errorf("status %v accepted", bad)
		}
	}
}

func TestLeadConversionFieldsAreSystemWritten(t *testing.T) {
	f := newWriteFixture(t)
	id := mustCreate(t, f, f.user, "Lead", leadData())
	for field, value := range map[string]any{
		"IsConverted": true, "ConvertedDate": "2026-12-03", "ConvertedAccountId": f.account,
		"ConvertedContactId": "003000000000001AAA", "ConvertedOpportunityId": "006000000000001AAA",
	} {
		wantCode(t, "update "+field, updateAs(t, f, f.user, "Lead", id, map[string]any{field: value}), "INVALID_FIELD_FOR_INSERT_UPDATE")
		data := leadData()
		data[field] = value
		_, e := createAs(t, f, f.user, "Lead", data)
		wantCode(t, "create with "+field, e, "INVALID_FIELD_FOR_INSERT_UPDATE")
	}
}

// A converted lead is read-only on every write path, also for an
// administrator and also for a transfer, and it stays readable.
func TestConvertedLeadIsReadOnly(t *testing.T) {
	f := newWriteFixture(t)
	other := sharingUser(t, f, "lead-other", "Standard User")
	id := mustCreate(t, f, f.user, "Lead", leadData())
	markConverted(t, f, id)
	for _, data := range []map[string]any{{"Title": "CEO"}, {"Status": "Open"}, {"OwnerId": other}, {}} {
		wantCode(t, fmt.Sprint("update ", data), updateAs(t, f, f.user, "Lead", id, data), "CANNOT_UPDATE_CONVERTED_LEAD")
	}
	const code = "CANNOT_UPDATE_CONVERTED_LEAD"
	if status, body := f.do("PATCH", "sobjects/Lead/"+id, `{"Title":"CEO"}`, false); status != 400 || !strings.Contains(fmt.Sprint(body), code) {
		t.Error("REST", status, body)
	}
	if _, body := f.do("PATCH", "composite/sobjects", `{"allOrNone":false,"records":[{"attributes":{"type":"Lead"},"Id":"`+id+`","Title":"CEO"}]}`, false); !strings.Contains(fmt.Sprint(body), code) {
		t.Error("Collections", body)
	}
	if _, body := f.do("POST", "composite", `{"allOrNone":true,"compositeRequest":[{"method":"PATCH","url":"/services/data/v65.0/sobjects/Lead/`+id+`","referenceId":"a","body":{"Title":"CEO"}}]}`, false); !strings.Contains(fmt.Sprint(body), code) {
		t.Error("Composite", body)
	}
	r := queryAs(t, f, f.user, "SELECT Id, Title, OwnerId, IsConverted FROM Lead WHERE IsConverted = true")
	if r.TotalSize != 1 || r.Records[0]["Title"] != nil || r.Records[0]["OwnerId"] != f.user {
		t.Fatal(r.Records)
	}
	// Deleting a converted lead stays possible.
	if e := deleteAs(t, f, f.user, "Lead", id); e != nil {
		t.Fatal(e)
	}
}

// An update that waits behind a conversion must see its result.
func TestLeadUpdateWaitsForConversion(t *testing.T) {
	f := newWriteFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	id := mustCreate(t, f, f.user, "Lead", leadData())
	tx, e := f.s.pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(context.Background())
	var blocker int
	if e = tx.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&blocker); e != nil {
		t.Fatal(e)
	}
	if _, e = tx.Exec(ctx, "UPDATE leads SET is_converted=true,status='Qualified' WHERE tenant_id=$1 AND id=$2", f.tenant, id); e != nil {
		t.Fatal(e)
	}
	done := make(chan error, 1)
	go func() {
		done <- f.s.Update(ctx, Principal{Tenant: f.tenant, User: f.user}, "Lead", id, map[string]any{"Title": "CEO"})
	}()
	for waiting := false; !waiting; {
		select {
		case e := <-done:
			t.Fatal("the update did not wait:", e)
		case <-time.After(10 * time.Millisecond):
		}
		if e = f.s.pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)))", blocker).Scan(&waiting); e != nil {
			t.Fatal(e)
		}
	}
	if e = tx.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	wantCode(t, "update behind a conversion", <-done, "CANNOT_UPDATE_CONVERTED_LEAD")
	if r := queryAs(t, f, f.user, "SELECT Title FROM Lead WHERE Id = '"+id+"'"); r.TotalSize != 1 || r.Records[0]["Title"] != nil {
		t.Fatal(r.Records)
	}
}
