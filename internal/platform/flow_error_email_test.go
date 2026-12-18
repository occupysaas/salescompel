package platform

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"salescompel/internal/flow/runlog"
	"salescompel/internal/mail"
	"salescompel/internal/records"
)

type errorMailFixture struct {
	emailFixture
	definition, version string
	runner              string // runs the flows, so the deployer can be inactive
}

// newErrorMailFixture has one deployed flow, X, whose deployer is the
// fixture's admin with the address admin@example.com.
func newErrorMailFixture(t *testing.T) errorMailFixture {
	t.Helper()
	f := queueFixture(t)
	d, vs := deployFlowVersions(t, f.readFixture, "X", "one")
	e := errorMailFixture{f, d, vs[0], sharingUser(t, f.writeFixture, "runner", "System Administrator")}
	e.exec("UPDATE sc_setup.users SET email='admin@example.com' WHERE tenant_id=$1 AND id=$2", f.tenant, f.user)
	return e
}

func (f errorMailFixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.s.pool.Exec(f.t.Context(), sql, args...); err != nil {
		f.t.Fatal(sql, err)
	}
}

func (f errorMailFixture) recipients(list ...string) {
	f.t.Helper()
	f.exec("INSERT INTO sc_flow.settings(tenant_id,error_recipients) VALUES($1,$2) ON CONFLICT(tenant_id) DO UPDATE SET error_recipients=excluded.error_recipients", f.tenant, list)
}

func (f errorMailFixture) envelope(address string) {
	f.t.Helper()
	m, err := mail.NewSMTP(f.sink.URL(), "", address)
	if err != nil {
		f.t.Fatal(err)
	}
	f.s.SetMailer(m)
}

func (f errorMailFixture) failure(at time.Time) records.FlowFailure {
	return records.FlowFailure{DefinitionID: f.definition, VersionID: f.version, FlowName: "X", Version: 1, Element: "Step", ElementKind: "recordCreates",
		Code: "REQUIRED_FIELD_MISSING", Message: "Last name is required", Source: "api", RecordID: f.account, RunAs: f.user, InterviewGUID: "guid", At: at}
}

// flush ends a transaction that failed with the failures fs.
func (f errorMailFixture) flush(fs ...records.FlowFailure) {
	f.t.Helper()
	ctx := f.t.Context()
	err := f.s.within(ctx, Principal{Tenant: f.tenant, User: f.runner}, func(s *Store, p Principal) error {
		tx := s.recordTx(p)
		for _, x := range fs {
			tx.AddFlowFailure(x)
		}
		return nil
	})
	if err != nil {
		f.t.Fatal(err)
	}
}

// statuses is how many log entries have each email status.
func (f errorMailFixture) statuses() map[string]int {
	f.t.Helper()
	rows, err := f.s.pool.Query(f.t.Context(), "SELECT coalesce(email_status,'none'),count(*) FROM sc_flow.interview_failures WHERE tenant_id=$1 GROUP BY 1", f.tenant)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var s string
		var n int
		if err := rows.Scan(&s, &n); err != nil {
			f.t.Fatal(err)
		}
		out[s] = n
	}
	if rows.Err() != nil {
		f.t.Fatal(rows.Err())
	}
	return out
}

func (f errorMailFixture) errorMails() []mail.Message {
	f.t.Helper()
	rows, err := f.s.pool.Query(f.t.Context(), "SELECT message FROM sc_flow.email_outbox WHERE tenant_id=$1 AND kind='error' AND state='pending' ORDER BY created_at,id", f.tenant)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var out []mail.Message
	for rows.Next() {
		var raw []byte
		var m mail.Message
		if err := rows.Scan(&raw); err != nil {
			f.t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &m); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, m)
	}
	if rows.Err() != nil {
		f.t.Fatal(rows.Err())
	}
	return out
}

func TestFlowErrorEmailRecipients(t *testing.T) {
	inactive := func(f errorMailFixture) {
		f.exec("UPDATE sc_setup.users SET is_active=false WHERE tenant_id=$1 AND id=$2", f.tenant, f.user)
	}
	unknown := func(f errorMailFixture) {
		f.exec("UPDATE sc_catalog.flow_versions SET deployed_by='gone' WHERE tenant_id=$1 AND id=$2", f.tenant, f.version)
	}
	list := []string{"ops@example.com", "team@example.com"}
	for _, tc := range []struct {
		name     string
		setup    func(errorMailFixture)
		envelope string
		list     []string
		from     string
		to       []string
	}{
		{"last modifier", nil, "", nil, "admin@example.com", []string{"admin@example.com"}},
		{"last modifier with envelope", nil, "relay@example.com", nil, "relay@example.com", []string{"admin@example.com"}},
		{"configured", nil, "", list, "admin@example.com", list},
		{"configured with envelope", unknown, "relay@example.com", list, "relay@example.com", list},
		{"configured without a sender", unknown, "", list, "", nil},
		{"inactive", inactive, "relay@example.com", nil, "", nil},
		{"unknown", unknown, "relay@example.com", nil, "", nil},
		{"no address", func(f errorMailFixture) {
			f.exec("UPDATE sc_setup.users SET email='' WHERE tenant_id=$1 AND id=$2", f.tenant, f.user)
		}, "relay@example.com", nil, "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newErrorMailFixture(t)
			f.envelope(tc.envelope)
			if tc.list != nil {
				f.recipients(tc.list...)
			}
			if tc.setup != nil {
				tc.setup(f)
			}
			f.flush(f.failure(time.Now()))
			got := f.errorMails()
			if tc.to == nil {
				if len(got) != 0 || f.statuses()["no-recipient"] != 1 {
					t.Fatal(got, f.statuses())
				}
				return
			}
			if len(got) != 1 || f.statuses()["queued"] != 1 {
				t.Fatal(got, f.statuses())
			}
			if m := got[0]; m.FromAddress != tc.from || m.FromName != "SalesCompel flow errors" || !slices.Equal(m.To, tc.to) || m.MessageID == "" || m.Validate() != nil {
				t.Fatalf("%+v", m)
			}
		})
	}
}

func TestFlowErrorEmailGroupsAndCaps(t *testing.T) {
	f := newErrorMailFixture(t)
	f.exec("UPDATE sc_catalog.settings SET time_zone_sid_key='America/New_York' WHERE tenant_id=$1", f.tenant)
	f.exec("UPDATE sc_setup.users SET first_name='Ada',last_name='Admin' WHERE tenant_id=$1 AND id=$2", f.tenant, f.user)
	start := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	fs := make([]records.FlowFailure, 200)
	for i := range fs {
		fs[i] = f.failure(start)
		fs[i].Message = fmt.Sprintf("failure number %d.", i+1)
	}
	f.flush(fs...)
	got := f.errorMails()
	if len(got) != 1 || f.statuses()["queued"] != 200 {
		t.Fatal(len(got), f.statuses())
	}
	m := got[0]
	if m.Subject != "Error in flow X" || m.HTML != "" {
		t.Fatalf("%+v", m)
	}
	for _, want := range []string{"Flow: X", "Version: 1", "2026-07-01 08:00:00 EDT", "America/New_York", "Step", "REQUIRED_FIELD_MISSING: failure number 1.", "failure number 50.", f.account, "Ada Admin (" + f.user + ")", "and 150 more; see Setup"} {
		if !strings.Contains(m.Text, want) {
			t.Errorf("body lacks %q:\n%s", want, m.Text)
		}
	}
	if strings.Contains(m.Text, "failure number 51.") {
		t.Error("more than 50 failures listed")
	}
	for i := 1; i < 10; i++ {
		f.flush(f.failure(start.Add(time.Duration(i) * time.Minute)))
	}
	// Sent and failed emails count against the cap like pending ones.
	f.exec("UPDATE sc_flow.email_outbox SET state='sent' WHERE tenant_id=$1", f.tenant)
	f.flush(f.failure(start.Add(30 * time.Minute)))
	if s := f.statuses(); s["queued"] != 209 || s["capped"] != 1 || len(f.errorMails()) != 0 {
		t.Fatal(s)
	}
	// Another version has its own cap.
	other, vs := deployFlowVersions(t, f.readFixture, "Y", "one")
	y := f.failure(start.Add(30 * time.Minute))
	y.DefinitionID, y.VersionID, y.FlowName = other, vs[0], "Y"
	f.flush(y, f.failure(start.Add(30*time.Minute)))
	if s := f.statuses(); s["queued"] != 210 || s["capped"] != 2 {
		t.Fatal(s)
	}
	if got := f.errorMails(); len(got) != 1 || got[0].Subject != "Error in flow Y" {
		t.Fatal(got)
	}
	f.flush(f.failure(start.Add(time.Hour)))
	if s := f.statuses(); s["queued"] != 211 || s["capped"] != 2 {
		t.Fatal(s)
	}
}

// A flush waits for another one of the same version, so together they keep
// to the hourly cap.
func TestFlowErrorEmailCapConcurrent(t *testing.T) {
	f := newErrorMailFixture(t)
	ctx, now := t.Context(), time.Now()
	for range 9 {
		f.flush(f.failure(now))
	}
	first, err := f.s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Rollback(ctx)
	var pid int
	if err := first.QueryRow(ctx, "SELECT pg_backend_pid() FROM set_config('salescompel.tenant_id',$1,true)", f.tenant).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if err := runlog.Record(ctx, first, f.tenant, []records.FlowFailure{f.failure(now)}, f.s.errorMail()); err != nil {
		t.Fatal(err)
	}
	second := make(chan error, 1)
	go func() {
		second <- f.s.within(ctx, Principal{Tenant: f.tenant, User: f.runner}, func(s *Store, p Principal) error {
			s.recordTx(p).AddFlowFailure(f.failure(now))
			return nil
		})
	}()
	deadline := time.Now().Add(time.Minute) // hang guard
	for waiting := false; !waiting; time.Sleep(10 * time.Millisecond) {
		select {
		case err := <-second:
			t.Fatal("the second flush didn't wait for the first", err)
		default:
		}
		f.sqlScan(&waiting, "SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)))", pid)
		if time.Now().After(deadline) {
			t.Fatal("the second flush never waited")
		}
	}
	if err := first.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-second; err != nil {
		t.Fatal(err)
	}
	if s := f.statuses(); s["queued"] != 10 || s["capped"] != 1 {
		t.Fatal(s)
	}
}

func TestFlowErrorEmailNotCharged(t *testing.T) {
	f := newErrorMailFixture(t)
	f.emailMax(1)
	installAfterSaveFlow(t, f.readFixture, "Opportunity", missingContact)
	for range 2 {
		if code, _ := f.do("POST", "sobjects/Opportunity", f.oppBody("fault"), false); code != 400 {
			t.Fatal(code)
		}
	}
	if got := f.errorMails(); len(got) != 2 || got[0].Subject != "Error in flow AfterWrite" || !strings.Contains(got[0].Text, "Record: none") {
		t.Fatal(got)
	}
	if used := f.emailUsed(time.Now()); used != 0 {
		t.Fatal(used)
	}
}

func TestFlowErrorEmailOff(t *testing.T) {
	f := newErrorMailFixture(t)
	f.s.SetMailer(nil)
	f.flush(f.failure(time.Now()))
	if len(f.errorMails()) != 0 || f.statuses()["off"] != 1 {
		t.Fatal(f.statuses())
	}
}

func TestFlowErrorEmailSkipsDelivery(t *testing.T) {
	f := newErrorMailFixture(t)
	sent := f.failure(time.Now())
	sent.Source = "email-delivery"
	f.flush(sent)
	if len(f.errorMails()) != 0 || f.statuses()["none"] != 1 {
		t.Fatal(f.statuses())
	}
	f.flush(sent, f.failure(time.Now()))
	if s := f.statuses(); len(f.errorMails()) != 1 || s["none"] != 2 || s["queued"] != 1 {
		t.Fatal(s)
	}
}

func TestFlowErrorEmailDeletedFlow(t *testing.T) {
	f := newErrorMailFixture(t)
	f.recipients("ops@example.com")
	gone := f.failure(time.Now())
	gone.DefinitionID, gone.VersionID = "gone", "gone-version"
	f.flush(gone, f.failure(time.Now()))
	if s := f.statuses(); len(f.errorMails()) != 1 || s["queued"] != 1 || len(s) != 1 {
		t.Fatal(s, f.errorMails())
	}
}

func TestFlowErrorEmailHeaderInjection(t *testing.T) {
	f := newErrorMailFixture(t)
	f.exec("UPDATE sc_setup.users SET last_name=E'Eve\\r\\nBcc: user@evil.example' WHERE tenant_id=$1 AND id=$2", f.tenant, f.user)
	x := f.failure(time.Now())
	x.FlowName = "Bad\r\nBcc: flow@evil.example\x00\u2028" + strings.Repeat("é", 300)
	x.Element = "Step\nBcc: element@evil.example"
	x.Message = "no\r\n\r\nBcc: message@evil.example"
	f.flush(x)
	got := f.errorMails()
	if len(got) != 1 {
		t.Fatal(got)
	}
	m := got[0]
	if strings.ContainsAny(m.Subject, "\r\n\u2028") || len([]rune(m.Subject)) != 200 || !strings.HasPrefix(m.Subject, "Error in flow Bad") {
		t.Fatalf("%q", m.Subject)
	}
	raw, err := m.Bytes(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	head, _, _ := strings.Cut(string(raw), "\r\n\r\n")
	for _, line := range strings.Split(head+"\n"+m.Text, "\n") {
		if strings.HasPrefix(line, "Bcc:") {
			t.Errorf("added line %q", line)
		}
	}
}

// A flow that can't start is logged in the scheduler's own transaction.
func TestFlowErrorEmailScheduledStart(t *testing.T) {
	f := newErrorMailFixture(t)
	now := time.Now().UTC().Truncate(time.Second)
	start := fmt.Sprintf("<start><triggerType>Scheduled</triggerType><schedule><frequency>Once</frequency><startDate>%s</startDate><startTime>%sZ</startTime></schedule><connector><targetReference>Step</targetReference></connector></start>", now.Format(time.DateOnly), now.Format(time.TimeOnly))
	f.exec("UPDATE sc_catalog.settings SET time_zone_sid_key='UTC' WHERE tenant_id=$1", f.tenant)
	seedAction(t, f.readFixture, "Clock", strings.Replace(actionXML, "<start/>", start+missingContact, 1), true)
	f.exec("UPDATE sc_setup.users SET is_active=false WHERE tenant_id=$1", f.tenant)
	f.recipients("ops@example.com")
	s, err := OpenSchedulerWorker(t.Context(), os.Getenv("TEST_RECORDS_URL"), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m, err := mail.NewSMTP(f.sink.URL(), "", "relay@example.com")
	if err != nil {
		t.Fatal(err)
	}
	s.SetMailer(m)
	w := s.schedulerWorker(0)
	w.Now = func() time.Time { return now }
	w.TenantScope = f.tenant
	if did, err := w.RunOnce(t.Context()); err != nil || !did {
		t.Fatal(did, err)
	}
	if got := f.errorMails(); len(got) != 1 || !strings.Contains(got[0].Text, "deployer is not available") || f.statuses()["queued"] != 1 {
		t.Fatal(got, f.statuses())
	}
}
