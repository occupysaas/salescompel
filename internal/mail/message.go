// Package mail sends outbound email over SMTP. Sending is off unless
// SALESCOMPEL_SMTP_URL is set.
package mail

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"time"
)

// Message is one outbound email.
type Message struct {
	FromName, FromAddress string
	To, Cc, Bcc           []string
	Subject, Text, HTML   string
	MessageID             string
	// EnvelopeFrom, when set, is where delivery reports go. It names one
	// message, so it is never stored: the outbox keeps messages as JSON.
	EnvelopeFrom string `json:"-"`
	// Attachments, when present, make the message multipart/mixed.
	Attachments []Attachment
}

// Sender sends messages.
type Sender interface {
	Send(ctx context.Context, m Message) error
	Enabled() bool
}

// ErrDisabled is returned when no SMTP server is configured.
var ErrDisabled = errors.New("email sending is not turned on")

// Disabled is the Sender used when email is not configured.
type Disabled struct{}

// Enabled reports false.
func (Disabled) Enabled() bool { return false }

// Send always returns ErrDisabled.
func (Disabled) Send(context.Context, Message) error { return ErrDisabled }

func hasCRLF(s string) bool { return strings.ContainsAny(s, "\r\n") }

// Validate refuses header injection and malformed addresses.
func (m Message) Validate() error {
	for name, v := range map[string]string{"from name": m.FromName, "subject": m.Subject, "message id": m.MessageID} {
		if hasCRLF(v) {
			return fmt.Errorf("%s contains a line break", name)
		}
	}
	if p, err := parseAddr(m.FromAddress); err != nil {
		return fmt.Errorf("from address: %w", err)
	} else if p.Name != "" || p.Address != m.FromAddress {
		return errors.New("from address must be a bare address")
	}
	if m.EnvelopeFrom != "" && !bareAddress(m.EnvelopeFrom) {
		return errors.New("envelope sender must be a bare address")
	}
	if len(m.To)+len(m.Cc)+len(m.Bcc) == 0 {
		return errors.New("no recipients")
	}
	for _, l := range [][]string{m.To, m.Cc, m.Bcc} {
		for _, a := range l {
			if _, err := parseAddr(a); err != nil {
				return fmt.Errorf("recipient address: %w", err)
			}
		}
	}
	return validateAttachments(m.Attachments)
}

func parseAddr(a string) (*mail.Address, error) {
	if hasCRLF(a) {
		return nil, errors.New("address contains a line break")
	}
	p, err := mail.ParseAddress(a)
	if err != nil {
		return nil, errors.New("invalid address")
	}
	return p, nil
}

func addrList(l []string) string {
	out := make([]string, 0, len(l))
	for _, a := range l {
		p, _ := parseAddr(a)
		out = append(out, p.String())
	}
	return strings.Join(out, ", ")
}

// Bytes renders the message as RFC 5322 text. Bcc is never written.
func (m Message) Bytes(now time.Time) ([]byte, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	var b bytes.Buffer
	from := (&mail.Address{Name: m.FromName, Address: m.FromAddress}).String()
	h := func(k, v string) { fmt.Fprintf(&b, "%s: %s\r\n", k, v) }
	h("From", from)
	if len(m.To) > 0 {
		h("To", addrList(m.To))
	}
	if len(m.Cc) > 0 {
		h("Cc", addrList(m.Cc))
	}
	h("Subject", mime.QEncoding.Encode("utf-8", m.Subject))
	h("Date", now.Format(time.RFC1123Z))
	if m.MessageID != "" {
		h("Message-ID", m.MessageID)
	}
	h("MIME-Version", "1.0")
	if len(m.Attachments) > 0 {
		if err := m.writeMixed(&b); err != nil {
			return nil, err
		}
		return b.Bytes(), nil
	}
	if m.HTML == "" {
		h("Content-Type", "text/plain; charset=utf-8")
		h("Content-Transfer-Encoding", "quoted-printable")
		b.WriteString("\r\n")
		if err := writeQP(&b, m.Text); err != nil {
			return nil, err
		}
		return b.Bytes(), nil
	}
	mw := multipart.NewWriter(&b)
	h("Content-Type", "multipart/alternative; boundary="+mw.Boundary())
	b.WriteString("\r\n")
	if err := writeAlternative(mw, m.Text, m.HTML); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func writeQP(w interface{ Write([]byte) (int, error) }, s string) error {
	qp := quotedprintable.NewWriter(w)
	if _, err := qp.Write([]byte(s)); err != nil {
		return err
	}
	return qp.Close()
}
