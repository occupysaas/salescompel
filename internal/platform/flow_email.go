package platform

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/mail"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
)

func (s *Store) SetMailer(m mail.Sender) {
	if m == nil {
		m = mail.Disabled{}
	}
	s.mailer = m
}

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
	in, ae := parseEmailInput(m.Inputs)
	if ae != nil {
		return ae
	}
	n := len(in.To) + len(in.Cc) + len(in.Bcc)
	if n > emailMaxAddresses {
		return &actionError{"INVALID_INPUT", "You can send an email to at most 150 addresses in each of To, Cc and Bcc."}
	}
	scoped := *s
	scoped.tx = tx
	msg, err := scoped.emailMessage(ctx, user, in)
	if err != nil {
		return err
	}
	if in.Log {
		if err := scoped.checkFlowLogTarget(ctx, writer, in); err != nil {
			return err
		}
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
		reserved, err := reserveEmails(ctx, side, user.Tenant, n-credit, now)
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
		if err := scoped.logEmail(ctx, writer, in, msg, now); err != nil {
			return err
		}
	}
	f := m.Failure
	_, err = tx.Exec(ctx, `INSERT INTO sc_flow.email_outbox(tenant_id,id,kind,message,recipients,definition_id,version_id,version_number,flow_name,element,element_kind,record_id,run_as,interview_guid,due_at,created_at,updated_at)
 VALUES($1,$2,'action',$3,$4,$5,$6,$7,$8,$9,$10,nullif($11,''),$12,$13,$14,$14,$14)`, user.Tenant, id, msg, n, f.DefinitionID, f.VersionID, f.Version, f.FlowName, f.Element, f.ElementKind, f.RecordID, user.User, f.InterviewGUID, now)
	return err
}

// A bad log target must leave the allowance available to the next interview
// in this attempt. Plan 52 also checks these targets when it writes the log.
func (s *Store) checkFlowLogTarget(ctx context.Context, p Principal, in emailInput) error {
	if in.RelatedID == "" {
		return nil
	}
	if recipient, _ := objectOf(p, in.RecipientID); recipient == "Lead" {
		return &actionError{"UNKNOWN_EXCEPTION", "WhatId is not available with saveAsActivity for sending emails to Leads."}
	}
	related, err := readableObject(ctx, s.recordTx(p), p, in.RelatedID)
	if err != nil {
		return err
	}
	if related == "" {
		return &actionError{"INVALID_CROSS_REFERENCE_KEY", "invalid cross reference id"}
	}
	what, err := p.Catalog.Field("Task", "WhatId")
	if err != nil {
		return err
	}
	if _, ok := p.Catalog.ReferenceTarget(what, in.RelatedID); !ok {
		return &actionError{"UNKNOWN_EXCEPTION", "SaveAsActivity is not allowed with whatId that is not supported as a task whatId."}
	}
	return nil
}
