package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/flow"
	"salescompel/internal/flow/run"
	"salescompel/internal/records"
)

func TestFlowEmailParameterNames(t *testing.T) {
	var want []string
	for _, p := range emailParams {
		want = append(want, p.name)
	}
	got := flow.EmailInputNames()
	slices.Sort(got)
	slices.Sort(want)
	if len(got) != 20 || !slices.Equal(got, want) {
		t.Fatal(got, want)
	}
}

func mailParam(name, kind, v string) string {
	return fmt.Sprintf("<inputParameters><name>%s</name><value><%s>%s</%s></value></inputParameters>", name, kind, v, kind)
}

func mailStep(address, extra, connector string) string {
	return "<actionCalls><name>Step</name><actionName>emailSimple</actionName><actionType>emailSimple</actionType>" + mailParam("emailSubject", "stringValue", "Hello") + mailParam("emailBody", "stringValue", "Body") + mailParam("emailAddresses", "stringValue", address) + extra + connector + "</actionCalls>"
}

func queueFixture(t *testing.T) emailFixture {
	f := newEmailFixture(t)
	f.s.SetMailer(f.mailer)
	return f
}

func (f emailFixture) queued(n int) {
	f.t.Helper()
	var rows int
	f.sqlScan(&rows, "SELECT count(*) FROM sc_flow.email_outbox WHERE tenant_id=$1", f.tenant)
	if rows != n || len(f.sink.Messages()) != 0 {
		f.t.Fatal(rows, len(f.sink.Messages()))
	}
}

func TestFlowEmailQueuedWithSave(t *testing.T) {
	f := queueFixture(t)
	installAfterSaveFlow(t, f.readFixture, "Opportunity", mailStep("a@example.com,b@example.com", "", ""))
	f.created("Opportunity", f.oppBody("queued"))
	f.queued(1)
	if used := f.emailUsed(time.Now()); used != 2 {
		t.Fatal(used)
	}
}

const nextContact = "<connector><targetReference>Contact</targetReference></connector>"

func TestFlowEmailRolledBack(t *testing.T) {
	f := queueFixture(t)
	nodes := mailStep("a@example.com", mailParam("logEmailOnSend", "booleanValue", "true"), nextContact) + strings.NewReplacer("<name>Step", "<name>Contact", "FirstName", "LastName", "<stringValue>only</stringValue>", "<elementReference>$Record.Description</elementReference>").Replace(missingContact)
	installAfterSaveFlow(t, f.readFixture, "Opportunity", nodes)
	code, _ := f.do("POST", "sobjects/Opportunity", f.oppBody("rolled back"), false)
	if code != 400 {
		t.Fatal(code)
	}
	f.queued(0)
	f.wantNothing(t)
	good := f.oppRow("ok")
	good["Description"] = "Smith"
	collectionRows(t, f.readFixture, "POST", []map[string]any{good, f.oppRow("bad")})
	f.queued(1)
	m, _, _ := f.counts()
	if m != 1 || f.emailUsed(time.Now()) != 1 {
		t.Fatal(m)
	}
}

func TestFlowEmailLogged(t *testing.T) {
	f := queueFixture(t)
	installAfterSaveFlow(t, f.readFixture, "Opportunity", mailStep("a@example.com", mailParam("relatedRecordId", "stringValue", f.account)+mailParam("logEmailOnSend", "booleanValue", "true"), ""))
	f.created("Opportunity", f.oppBody("logged"))
	f.queued(1)
	if f.row("SELECT Status FROM Task")["Status"] != "Completed" || f.row("SELECT Subject FROM EmailMessage")["Subject"] != "Hello" {
		t.Fatal("missing activity")
	}
}

func TestFlowEmailLogRecursionStops(t *testing.T) {
	f := queueFixture(t)
	installAfterSaveFlow(t, f.readFixture, "Task", mailStep("a@example.com", mailParam("relatedRecordId", "stringValue", f.account)+mailParam("logEmailOnSend", "booleanValue", "true"), ""))
	code, body := f.do("POST", "sobjects/Task", `{"Subject":"recursive"}`, false)
	if code != 400 || !strings.Contains(fmt.Sprint(body), "Limit") {
		t.Fatal(code, body)
	}
	f.queued(0)
	f.wantNothing(t)
}

func TestFlowEmailOnOneConnection(t *testing.T) {
	f := queueFixture(t)
	cfg := f.s.pool.Config()
	cfg.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	s := &Store{pool: pool, sidePool: new(sidePool)}
	defer s.Close()
	s.SetMailer(f.mailer)
	installAfterSaveFlow(t, f.readFixture, "Opportunity", mailStep("a@example.com", "", ""))
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	_, err = s.Create(ctx, Principal{Tenant: f.tenant, User: f.user}, "Opportunity", map[string]any{"Name": "one", "StageName": "Prospecting", "CloseDate": "2027-01-01"})
	if err != nil {
		t.Fatal(err)
	}
	f.queued(1)
}

func TestFlowEmailRefundSkipsSent(t *testing.T) {
	f := queueFixture(t)
	now := emailDay
	err := f.s.within(t.Context(), Principal{Tenant: f.tenant, User: f.user}, func(s *Store, p Principal) error {
		ctx, a := s.recordTx(p).Automation(t.Context())
		err := a.QueueEmail(ctx, records.ModeUser, records.FlowEmail{Inputs: rawInput(t, `{"emailAddresses":"a@example.com","emailSubject":"Hello","emailBody":"Body"}`)}, now)
		if err != nil {
			return err
		}
		_, err = s.tx.Exec(ctx, "UPDATE sc_flow.email_outbox SET state='sent' WHERE tenant_id=$1", p.Tenant)
		return err
	})
	if err != nil || f.emailUsed(now) != 1 {
		t.Fatal(err)
	}
	f.queued(1)
}

const mailFault = "<faultConnector><targetReference>Catch</targetReference></faultConnector>"
const mailCatch = "<variables><name>errorText</name><dataType>String</dataType><isOutput>true</isOutput></variables><assignments><name>Catch</name><assignmentItems><assignToReference>errorText</assignToReference><operator>Assign</operator><value><elementReference>$Flow.FaultMessage</elementReference></value></assignmentItems></assignments>"

func mailActionXML(nodes string) string {
	return strings.Replace(actionXML, "<start/>", "<start><connector><targetReference>Step</targetReference></connector></start>"+nodes, 1)
}

func TestFlowEmailFaults(t *testing.T) {
	f := queueFixture(t)
	reader := sharingUser(t, f.writeFixture, "reader", "Read Only")
	for _, tc := range []struct {
		name, address, user, msg string
		off                      bool
	}{
		{"off", "a@example.com", f.user, errEmailOff.Message, true},
		{"permission", "a@example.com", reader, errEmailPermission.Message, false},
		{"address", "bad", f.user, "Probably Limit Exceeded or 0 recipients. Possible invalid email addresses: bad\n", false},
		{"empty", " ", f.user, "0 recipients", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.s.SetMailer(f.mailer)
			if tc.off {
				f.s.SetMailer(nil)
			}
			ctx := t.Context()
			err := f.s.within(ctx, Principal{Tenant: f.tenant, User: tc.user}, func(s *Store, p Principal) error {
				g, report := flow.Compile(p.Catalog, []byte(mailActionXML(mailStep(tc.address, "", mailFault)+mailCatch)))
				if !report.Supported {
					t.Fatal(report)
				}
				out, err := run.Run(ctx, s.recordTx(p), g, run.Origin{}, []map[string]json.RawMessage{nil}, emailDay)
				if err == nil && (!out[0].OK || out[0].Outputs["errorText"] != tc.msg) {
					t.Fatal(out)
				}
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			f.queued(0)
		})
	}
}

func TestFlowEmailAllowanceExhausted(t *testing.T) {
	for _, mode := range []string{"handled", "unhandled", "later failure"} {
		t.Run(mode, func(t *testing.T) {
			f := queueFixture(t)
			f.emailMax(3)
			connector, extra := "", ""
			if mode != "unhandled" {
				connector = mailFault
				extra = mailCatch
			}
			if mode == "later failure" {
				connector += nextContact
				extra += strings.NewReplacer("<name>Step", "<name>Contact", "FirstName", "LastName", "<stringValue>only</stringValue>", "<elementReference>last</elementReference>").Replace(missingContact)
				extra += "<variables><name>last</name><dataType>String</dataType><isInput>true</isInput></variables>"
			}
			seedAction(t, f.readFixture, "Mail", mailActionXML(mailStep("a@example.com", "", connector)+extra), true)
			inputs := `{},{},{},{},{}`
			if mode == "later failure" {
				inputs = `{"last":"A"},{},{"last":"B"},{"last":"C"},{"last":"D"}`
			}
			code, res := f.do("POST", flowActionsPath+"/Mail", `{"inputs":[`+inputs+`]}`, false)
			if code != 200 {
				t.Fatal(code, res)
			}
			var faults int
			for _, raw := range res.([]any) {
				row := raw.(map[string]any)
				if row["isSuccess"] != true || row["outputValues"].(map[string]any)["errorText"] == errEmailAllowance.Message {
					faults++
				}
			}
			if faults != 2 {
				t.Fatal(res)
			}
			f.queued(3)
			if used := f.emailUsed(time.Now()); used != 3 {
				t.Fatal(used)
			}
		})
	}
}

func TestFlowEmailChecksLogTargetBeforeReservation(t *testing.T) {
	f := queueFixture(t)
	f.emailMax(1)
	ctx := t.Context()
	err := f.s.within(ctx, Principal{Tenant: f.tenant, User: f.user}, func(s *Store, p Principal) error {
		ctx, a := s.recordTx(p).Automation(ctx)
		inputs := rawInput(t, `{"emailAddresses":"a@example.com","emailSubject":"hello","emailBody":"body","logEmailOnSend":true,"relatedRecordId":"bogus"}`)
		send := func() error { return a.QueueEmail(ctx, records.ModeUser, records.FlowEmail{Inputs: inputs}, emailDay) }
		var api *APIError
		if err := send(); !errors.As(err, &api) || api.Code != "INVALID_CROSS_REFERENCE_KEY" {
			t.Fatalf("invalid target: %v", err)
		}
		delete(inputs, "relatedRecordId")
		return send()
	})
	if err != nil {
		t.Fatal(err)
	}
	f.queued(1)
}

func TestFlowEmailRefundAfterCanceledSave(t *testing.T) {
	f := queueFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := f.s.within(ctx, Principal{Tenant: f.tenant, User: f.user}, func(s *Store, p Principal) error {
		ctx, a := s.recordTx(p).Automation(ctx)
		if err := a.QueueEmail(ctx, records.ModeUser, records.FlowEmail{Inputs: rawInput(t, `{"emailAddresses":"a@example.com","emailSubject":"hello","emailBody":"body"}`)}, emailDay); err != nil {
			return err
		}
		cancel()
		return ctx.Err()
	})
	if !errors.Is(err, context.Canceled) || f.emailUsed(emailDay) != 0 {
		t.Fatal(err)
	}
	f.queued(0)
}
