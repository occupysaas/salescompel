package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/mail"
	"salescompel/internal/mail/gate"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
)

// SetMailer configures the transport used to decide whether flows can queue email.
func (s *Store) SetMailer(m mail.Sender) {
	if m == nil {
		m = mail.Disabled{}
	}
	s.mailer = m
}

// errFlowEmailTemplate refuses an email template or attachment in a flow's
// Send Email action, which flows don't support yet (G71-15).
var errFlowEmailTemplate = &actionError{"INVALID_INPUT", "Email templates and attachments aren't supported in flows yet."}

// QueueFlowEmail reserves recipient allowance independently and queues the message with the save.
func (s *Store) QueueFlowEmail(ctx context.Context, tx pgx.Tx, user, writer Principal, m records.FlowEmail, now time.Time) (err error) {
	defer func() {
		var ae *actionError
		if errors.As(err, &ae) {
			err = &APIError{Status: 400, Code: ae.StatusCode, Message: ae.Message}
		}
	}()
	if s.mailer == nil || !s.mailer.Enabled() {
		return errEmailOff
	}
	if !user.Perms.System().EmailSingle {
		return errEmailPermission
	}
	// Decode only candidate strings so a literal backslash followed by u0000 is allowed.
	for _, raw := range m.Inputs {
		if !bytes.Contains(raw, []byte(`\u0000`)) {
			continue
		}
		var value string
		var list []string
		if json.Unmarshal(raw, &value) == nil {
			list = []string{value}
		} else if json.Unmarshal(raw, &list) != nil {
			continue
		}
		for _, text := range list {
			if strings.ContainsRune(text, 0) {
				return &actionError{"INVALID_INPUT", "The email can't contain null characters."}
			}
		}
	}
	in, ae := parseEmailInput(m.Inputs)
	if ae != nil {
		if strings.HasPrefix(ae.Message, "Probably Limit Exceeded or 0 recipients. Possible invalid email addresses: ") {
			return &actionError{ae.StatusCode, ae.Message + "\n"}
		}
		return ae
	}
	// Flow activation refuses these inputs (G71-15); a queued message is
	// never merged or given files, so refuse them here too (fail closed).
	if in.TemplateID != "" || len(in.Attachments) > 0 {
		return errFlowEmailTemplate
	}
	n := len(in.To) + len(in.Cc) + len(in.Bcc)
	if n > emailMaxAddresses {
		return &actionError{"INVALID_INPUT", "You can send an email to at most 150 addresses in To, Cc and Bcc together."}
	}
	// Checked again right before each delivery (D80-04).
	if err := gate.Check(ctx, tx, user.Tenant, gate.User); errors.Is(err, gate.ErrBlocked) {
		return errEmailLevel
	} else if err != nil {
		return err
	}
	scoped := *s
	scoped.tx = tx
	msg, err := scoped.emailMessage(ctx, user, in)
	if err != nil {
		return err
	}
	id, err := recordid.New("0EO")
	if err != nil {
		return err
	}
	side, err := s.side(ctx)
	if err != nil {
		return err
	}
	credit := records.TakeEmailCredit(tx, now, n)
	if credit < n {
		reserveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		reserved, err := reserveEmails(reserveCtx, side, user.Tenant, n-credit, now)
		cancel()
		if err != nil || !reserved {
			records.GiveEmailCredit(tx, now, credit)
			if err != nil {
				return err
			}
			return errEmailAllowance
		}
	}
	records.AddEmailReservation(tx, records.EmailReservation{OutboxID: id, Count: n, At: now})
	if in.Log {
		if _, err := scoped.logEmail(ctx, writer, in, msg, nil, now); err != nil {
			return err
		}
	}
	f := m.Failure
	_, err = tx.Exec(ctx, `INSERT INTO sc_flow.email_outbox(tenant_id,id,kind,message,recipients,definition_id,version_id,version_number,flow_name,element,element_kind,record_id,run_as,interview_guid,due_at,created_at,updated_at)
 VALUES($1,$2,'action',$3,$4,$5,$6,$7,$8,$9,$10,nullif($11,''),$12,$13,$14,$14,$14)`, user.Tenant, id, msg, n, f.DefinitionID, f.VersionID, f.Version, f.FlowName, f.Element, f.ElementKind, f.RecordID, user.User, f.InterviewGUID, now)
	return err
}
