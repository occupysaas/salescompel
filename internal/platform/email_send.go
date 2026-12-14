package platform

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"html"
	"strings"
	"time"

	"salescompel/internal/mail"
)

var (
	errEmailOff        = &actionError{"UNKNOWN_EXCEPTION", "Email sending is not turned on for this SalesCompel deployment."}
	errEmailPermission = &actionError{"INSUFFICIENT_ACCESS", "You don't have permission to send email."}
	errEmailAllowance  = &actionError{"EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR", "Probably Limit Exceeded or 0 recipients"}
	// errEmailNotSent never carries the transport's error text.
	errEmailNotSent = &actionError{"UNKNOWN_EXCEPTION", "The email could not be sent."}
)

// SendEmail sends one emailSimple input and, with Log, records it, in the
// spec's order: transport, permission, allowance, then one records
// transaction that checks the log targets, writes the log, sends and
// commits. Any failure before the send completes rolls the log back and
// refunds the allowance.
func (s *Store) SendEmail(ctx context.Context, p Principal, sender mail.Sender, in emailInput, now time.Time) *actionError {
	if sender == nil || !sender.Enabled() {
		return errEmailOff
	}
	if p.Location == nil {
		// Operator code and tests pass an unresolved principal.
		if err := s.within(ctx, p, func(_ *Store, resolved Principal) error { p = resolved; return nil }); err != nil {
			return asActionError(err)
		}
	}
	if !p.Perms.System().EmailSingle {
		return errEmailPermission
	}
	n := len(in.To) + len(in.Cc) + len(in.Bcc)
	reserved, err := reserveEmails(ctx, s, p.Tenant, n, now)
	if err != nil {
		return asActionError(err)
	}
	if !reserved {
		return errEmailAllowance
	}
	sent := false
	err = s.within(ctx, p, func(s *Store, p Principal) error {
		msg, err := s.emailMessage(ctx, p, in)
		if err != nil {
			return err
		}
		if in.Log {
			if err = s.logEmail(ctx, p, in, msg, now); err != nil {
				return err
			}
		}
		if err = sender.Send(ctx, msg); err != nil {
			return errEmailNotSent
		}
		sent = true
		return nil
	})
	if err == nil {
		return nil
	}
	// A commit that fails after the send leaves the mail counted.
	if !sent {
		_ = refundEmails(context.WithoutCancel(ctx), s, p.Tenant, n, now)
	}
	return asActionError(err)
}

// emailMessage builds the outgoing message from the caller's user row and
// refuses header injection before anything is written.
func (s *Store) emailMessage(ctx context.Context, p Principal, in emailInput) (mail.Message, error) {
	m := mail.Message{To: in.To, Cc: in.Cc, Bcc: in.Bcc, Subject: in.Subject, Text: in.Body, MessageID: newMessageID()}
	if in.Rich {
		m.Text, m.HTML = stripTags(in.Body), "<html>"+in.Body+"</html>"
	}
	err := s.tx.QueryRow(ctx, "SELECT coalesce(name,username),email FROM sc_setup.users WHERE tenant_id=$1 AND id=$2", p.Tenant, p.User).Scan(&m.FromName, &m.FromAddress)
	if err != nil {
		return m, errEmailNotSent
	}
	if m.Validate() != nil {
		return m, errEmailNotSent
	}
	return m, nil
}

// newMessageID is the MessageIdentifier and Message-ID of a sent email.
func newMessageID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return "<" + hex.EncodeToString(b) + "@salescompel>"
}

// stripTags is the text of an HTML body: tags removed, entities decoded
// (D52-14).
func stripTags(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>' && inTag:
			inTag = false
		case !inTag:
			b.WriteRune(r)
		}
	}
	return html.UnescapeString(b.String())
}

// asActionError maps a failure to its result entry. Storage failures get
// the generic not-sent message.
func asActionError(err error) *actionError {
	var action *actionError
	if errors.As(err, &action) {
		return action
	}
	var api *APIError
	if errors.As(err, &api) && api.Status < 500 {
		return &actionError{api.Code, api.Message}
	}
	return errEmailNotSent
}
