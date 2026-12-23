package mail

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"net/textproto"
	"net/url"
	"time"
)

const sendDeadline = 30 * time.Second // hang guard

// slowestRelay is the transfer rate, in bytes a second, that a large message
// is given time for on top of sendDeadline.
const slowestRelay = 128 << 10

// sendLimit bounds one exchange that carries size bytes. The caller's context
// can end it sooner.
func sendLimit(size int) time.Duration {
	return sendDeadline + time.Duration(size/slowestRelay)*time.Second
}

// SMTP sends through an SMTP server.
type SMTP struct {
	addr, host   string
	implicitTLS  bool
	plain        bool
	user, pass   string
	envelopeFrom string
	tlsConfig    *tls.Config // tests only
}

// NewSMTP parses smtp://host:port (STARTTLS required, ?tls=none allows plain)
// or smtps://host:port (implicit TLS). The user comes from the URL; the
// password from the argument or the URL. Errors never include the URL.
func NewSMTP(rawURL, password, envelopeFrom string) (*SMTP, error) {
	bad := errors.New("invalid SMTP URL")
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" {
		return nil, bad
	}
	s := &SMTP{host: u.Hostname(), envelopeFrom: envelopeFrom, pass: password}
	port := u.Port()
	switch u.Scheme {
	case "smtp":
		s.plain = u.Query().Get("tls") == "none"
		if port == "" {
			port = "587"
		}
	case "smtps":
		s.implicitTLS = true
		if port == "" {
			port = "465"
		}
	default:
		return nil, bad
	}
	if u.User != nil {
		s.user = u.User.Username()
		if p, ok := u.User.Password(); ok && s.pass == "" {
			s.pass = p
		}
	}
	s.addr = net.JoinHostPort(s.host, port)
	return s, nil
}

// Enabled reports true.
func (s *SMTP) Enabled() bool { return true }

// EnvelopeFrom is the configured envelope sender, "" when none is set.
func (s *SMTP) EnvelopeFrom() string { return s.envelopeFrom }

func (s *SMTP) cfg() *tls.Config {
	if s.tlsConfig != nil {
		c := s.tlsConfig.Clone()
		if c.ServerName == "" {
			c.ServerName = s.host
		}
		return c
	}
	return &tls.Config{ServerName: s.host, MinVersion: tls.VersionTLS12}
}

// Send delivers m to To, Cc and Bcc recipients. Its errors are SendErrors
// whose text holds no address, host, credential or server reply text.
func (s *SMTP) Send(ctx context.Context, m Message) error {
	data, err := m.Bytes(time.Now())
	if err != nil {
		return &SendError{category: "invalid message"}
	}
	from := m.FromAddress
	switch {
	case m.EnvelopeFrom != "":
		from = m.EnvelopeFrom
	case s.envelopeFrom != "":
		from = s.envelopeFrom
	}
	var rcpts []string
	for _, l := range [][]string{m.To, m.Cc, m.Bcc} {
		for _, a := range l {
			p, _ := parseAddr(a)
			rcpts = append(rcpts, p.Address)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, sendLimit(len(data)))
	defer cancel()
	fail := func(stage string, err error) *SendError {
		var reply *textproto.Error
		switch {
		case ctx.Err() != nil:
			return &SendError{category: stage + ": timed out or cancelled"}
		case errors.As(err, &reply):
			return &SendError{category: fmt.Sprintf("%s (%d)", stage, reply.Code)}
		}
		return &SendError{category: stage}
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", s.addr)
	if err != nil {
		return fail("cannot connect", err)
	}
	defer conn.Close()
	dl, _ := ctx.Deadline()
	_ = conn.SetDeadline(dl)
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	if s.implicitTLS {
		tc := tls.Client(conn, s.cfg())
		if err := tc.HandshakeContext(ctx); err != nil {
			return fail("TLS handshake failed", err)
		}
		conn = tc
	}
	c, err := smtp.NewClient(conn, s.host)
	if err != nil {
		return fail("server greeting failed", err)
	}
	defer c.Close()
	if err := c.Hello("localhost"); err != nil {
		return fail("EHLO refused", err)
	}
	if !s.implicitTLS && !s.plain {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return &SendError{category: "STARTTLS not offered"}
		}
		if err := c.StartTLS(s.cfg()); err != nil {
			return fail("STARTTLS failed", err)
		}
	}
	if s.user != "" {
		if err := c.Auth(smtp.PlainAuth("", s.user, s.pass, s.host)); err != nil {
			return fail("authentication failed", err)
		}
	}
	if err := c.Mail(from); err != nil {
		return fail("sender refused", err)
	}
	for _, r := range rcpts {
		if err := c.Rcpt(r); err != nil {
			return fail("recipient refused", err)
		}
	}
	w, err := c.Data()
	if err != nil {
		return fail("DATA refused", err)
	}
	if _, err := w.Write(data); err != nil {
		return fail("message transfer failed", err)
	}
	// Close sends the end of the message. From here on only a 4xx or 5xx reply
	// says that the server didn't take it.
	if err := w.Close(); err != nil {
		failed := fail("message refused", err)
		var reply *textproto.Error
		failed.uncertain = !errors.As(err, &reply) || reply.Code < 400
		return failed
	}
	// The server accepted the message: a failed QUIT doesn't unsend it.
	_ = c.Quit()
	return nil
}
