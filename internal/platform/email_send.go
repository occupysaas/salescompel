package platform

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"html"
	"log"
	"slices"
	"strings"
	"time"

	"salescompel/internal/mail"
	"salescompel/internal/mail/gate"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
	soqleng "salescompel/internal/soql"
)

var (
	errEmailOff = &actionError{"UNKNOWN_EXCEPTION", "Email sending is not turned on for this SalesCompel deployment."}
	// errEmailLevel is the documented code for a sender who may not send; its
	// use for the access level is D80-05.
	errEmailLevel      = &actionError{"NO_MASS_MAIL_PERMISSION", "This organization's email access level doesn't allow this email."}
	errEmailPermission = &actionError{"INSUFFICIENT_ACCESS", "You don't have permission to send email."}
	errEmailAllowance  = &actionError{"EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR", "Probably Limit Exceeded or 0 recipients"}
	// errEmailNotSent never carries the transport's error text.
	errEmailNotSent = &actionError{"UNKNOWN_EXCEPTION", "The email could not be sent."}
	// errEmailUnlogged: the relay accepted the mail but the log's commit
	// failed. The allowance stays charged; a retry would send it again.
	errEmailUnlogged = &actionError{"UNKNOWN_EXCEPTION", "The email was sent, but it could not be logged."}
)

// emailCommitBound bounds the commit after a send, which runs detached from
// the request so a client that leaves after the send can't stop it; a
// variable so tests can shorten it.
var emailCommitBound = 10 * time.Second

// testHookEmailSent, when set, runs in the logging transaction after a
// successful send; an error stands for a failed commit.
var testHookEmailSent func() error

// testHookAttachmentsRead, when set, runs after the attachment bodies are
// read and before the send transaction checks them again.
var testHookAttachmentsRead func()

// SendEmail sends one emailSimple input and, with Log, records it, in the
// spec's order: transport, access level, permission, allowance, then one
// records transaction that checks the log targets, writes the log, makes the
// return address, checks the access level again, sends and commits. Any
// failure before the send completes rolls the log back and refunds the
// allowance; a failure after it reports errEmailUnlogged. An email with more
// than emailQueueBytes of files is queued in that transaction instead, and a
// mail worker sends it (issue 178).
func (s *Store) SendEmail(ctx context.Context, p Principal, sender mail.Sender, in emailInput, now time.Time) *actionError {
	if sender == nil || !sender.Enabled() {
		return errEmailOff
	}
	// Checked here so that a refusal takes no allowance, and again right before
	// the send.
	if err := s.within(ctx, p, func(s *Store, resolved Principal) error {
		if p.Location == nil {
			// Operator code and tests pass an unresolved principal.
			p = resolved
		}
		return gate.Check(ctx, s.tx, p.Tenant, gate.User)
	}); err != nil {
		return asActionError(err)
	}
	if !p.Perms.System().EmailSingle {
		return errEmailPermission
	}
	if in.TemplateID != "" {
		var refused *actionError
		if in, refused = s.addTemplateRecipient(ctx, p, in); refused != nil {
			return refused
		}
	}
	var checked []emailFile
	var bodies []mail.Attachment
	if len(in.Attachments) > 0 {
		// Read as p (D79-11) before the allowance is taken, with no
		// transaction held while the bodies are read.
		var err error
		if checked, bodies, err = s.readEmailAttachments(ctx, p, in.Attachments); err != nil {
			return asActionError(err)
		}
		if testHookAttachmentsRead != nil {
			testHookAttachmentsRead()
		}
	}
	queued := attachedBytes(bodies) > emailQueueBytes
	n := len(in.To) + len(in.Cc) + len(in.Bcc)
	reserved, err := reserveEmails(ctx, s, p.Tenant, n, now)
	if err != nil {
		return asActionError(err)
	}
	if !reserved {
		return errEmailAllowance
	}
	// Until the send starts, the transaction ends with the request, so a
	// lock wait stays bounded by it. From the send on it is detached: the
	// send itself still ends with the request, and the commit after it gets
	// emailCommitBound from the moment the send returns.
	txCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	stopRequest := context.AfterFunc(ctx, cancel)
	defer stopRequest()
	var commitTimer *time.Timer
	defer func() {
		if commitTimer != nil {
			commitTimer.Stop()
		}
	}()
	sent := false
	err = s.within(txCtx, p, func(s *Store, p Principal) error {
		msg, err := s.emailMessage(txCtx, p, in)
		if err != nil {
			return err
		}
		var files []emailFile
		if len(in.Attachments) > 0 {
			// Checked again as p in this transaction, so what is sent and
			// linked is what p reads now; a refusal rolls back and refunds
			// below.
			if files, err = emailAttachmentRefs(txCtx, s.recordTx(p), p, in.Attachments); err != nil {
				return err
			}
			if !sameAttachments(files, checked) {
				return errAttachmentRefused
			}
			msg.Attachments = bodies
			if msg.Validate() != nil {
				return errEmailNotSent
			}
		}
		message := ""
		if in.Log {
			if message, err = s.logEmail(txCtx, p, in, msg, files, now); err != nil {
				return err
			}
		}
		if queued {
			// The access level is checked again right before the delivery.
			if err := gate.Check(txCtx, s.tx, p.Tenant, gate.User); err != nil {
				return err
			}
			return s.queueEmail(txCtx, p, in, msg, message, n, now)
		}
		if msg.EnvelopeFrom, err = s.returnAddress(txCtx, p, in, msg, message); err != nil {
			return err
		}
		permit, err := gate.New(sender).Authorize(txCtx, s.tx, p.Tenant, gate.User)
		if err != nil {
			return err
		}
		stopRequest()
		err = permit.Deliver(ctx, msg)
		commitTimer = time.AfterFunc(emailCommitBound, cancel)
		// A lost final reply may mean delivery. Keep the log, token and charge to avoid a duplicate retry.
		if mail.Uncertain(err) {
			log.Printf("email: uncertain delivery: %s", mail.Category(err))
			err = nil
		}
		if err != nil {
			// Only the category: never the relay, addresses or reply text.
			log.Printf("email: send failed: %s", mail.Category(err))
			return errEmailNotSent
		}
		sent = true
		if testHookEmailSent != nil {
			return testHookEmailSent()
		}
		return nil
	})
	switch {
	case err == nil:
		return nil
	case sent:
		// The mail went out: keep it counted and say so, so the caller
		// doesn't retry as if nothing was sent.
		return errEmailUnlogged
	}
	_ = refundEmails(context.WithoutCancel(ctx), s, p.Tenant, n, now)
	return asActionError(err)
}

// emailMessage builds the outgoing message from the caller's user row and
// refuses header injection before anything is written.
func (s *Store) emailMessage(ctx context.Context, p Principal, in emailInput) (mail.Message, error) {
	m := mail.Message{To: in.To, Cc: in.Cc, Bcc: in.Bcc, Subject: in.Subject, Text: in.Body, MessageID: newMessageID()}
	if in.Rich {
		m.Text, m.HTML = stripTags(in.Body), "<html>"+in.Body+"</html>"
	}
	if in.TemplateID != "" {
		merged, refused := s.mergeTemplate(ctx, p, in.TemplateID, in.RecipientID, in.RelatedID)
		if refused != nil {
			return m, refused
		}
		m.Subject, m.Text, m.HTML = merged.Subject, merged.Text, merged.HTML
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

// addTemplateRecipient adds the recipient's Email, read as p with its
// field-level security, to the To addresses when no address list holds it
// in any case, then applies D52-03's counts (D79-06). A hidden, blank or
// unreadable email adds nothing.
func (s *Store) addTemplateRecipient(ctx context.Context, p Principal, in emailInput) (emailInput, *actionError) {
	address := ""
	err := s.within(ctx, p, func(s *Store, p Principal) error {
		var err error
		address, err = recipientAddress(ctx, s.recordTx(p), p, in.RecipientID)
		return err
	})
	if err != nil {
		return in, asActionError(err)
	}
	listed := slices.ContainsFunc(slices.Concat(in.To, in.Cc, in.Bcc), func(a string) bool { return strings.EqualFold(a, address) })
	if address != "" && !listed {
		in.To = append(slices.Clone(in.To), address)
	}
	if len(in.To) > emailMaxAddresses {
		return in, &actionError{"INVALID_INPUT", "You can send an email to at most 150 addresses in each of To, Cc and Bcc."}
	}
	if len(in.To)+len(in.Cc)+len(in.Bcc) == 0 {
		return in, &actionError{"EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR", "0 recipients"}
	}
	return in, nil
}

// recipientAddress is the Email of record id as p reads it through SOQL,
// "" when the ID is malformed, the field is hidden or blank, or p can't
// read the record.
func recipientAddress(ctx context.Context, tx *records.Tx, p Principal, id string) (string, error) {
	object, ok := objectOf(p, id)
	n, err := recordid.Normalize("", id)
	if err != nil || !ok {
		return "", nil
	}
	f, err := p.Catalog.Field(object, "Email")
	if err != nil || !p.Perms.FieldRead(object, f) {
		return "", nil
	}
	res, err := tx.Query(ctx, "SELECT Email FROM "+object+" WHERE Id = '"+n+"'", soqleng.Options{})
	if err != nil {
		var api *APIError
		if errors.As(err, &api) && api.Status < 500 {
			return "", nil
		}
		return "", err
	}
	if len(res.Records) != 1 {
		return "", nil
	}
	address, _ := res.Records[0]["Email"].(string)
	if !bareAddress(address) {
		return "", nil
	}
	return address, nil
}

// newMessageID is the MessageIdentifier and Message-ID of a sent email.
func newMessageID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return "<" + hex.EncodeToString(b) + "@salescompel>"
}

// stripTags is the text of an HTML body: tags removed, entities decoded
// (D52-14). Comments and the contents of style, script and title elements are
// dropped first, so a style block never becomes text (review of #167).
func stripTags(s string) string {
	s = dropHiddenHTML(s)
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
	if errors.Is(err, gate.ErrBlocked) {
		return errEmailLevel
	}
	var api *APIError
	if errors.As(err, &api) && api.Status < 500 {
		return &actionError{api.Code, api.Message}
	}
	return errEmailNotSent
}

// hiddenElements hold text that is never shown as the body.
var hiddenElements = []string{"style", "script", "title"}

// dropHiddenHTML removes HTML comments and every style, script and title
// element with its contents, matching names in any ASCII case. An unclosed
// comment or element runs to the end of s.
func dropHiddenHTML(s string) string {
	lower := asciiLower(s)
	var b strings.Builder
	for i := 0; i < len(s); {
		if strings.HasPrefix(lower[i:], "<!--") {
			end := strings.Index(lower[i+4:], "-->")
			if end < 0 {
				break
			}
			i += 4 + end + 3
			continue
		}
		if name := hiddenElementAt(lower[i:]); name != "" {
			end := strings.Index(lower[i:], "</"+name)
			if end < 0 {
				break
			}
			close := strings.IndexByte(lower[i+end:], '>')
			if close < 0 {
				break
			}
			i += end + close + 1
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// hiddenElementAt is the name of the hidden element whose start tag begins s,
// or "".
func hiddenElementAt(s string) string {
	for _, name := range hiddenElements {
		if !strings.HasPrefix(s, "<"+name) {
			continue
		}
		if rest := s[1+len(name):]; rest == "" || strings.IndexByte(">/ \t\r\n\f", rest[0]) >= 0 {
			return name
		}
	}
	return ""
}

// asciiLower lowers A-Z only, so byte offsets stay those of s.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}
