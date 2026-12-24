// Package mailtest is an in-process SMTP server for tests.
package mailtest

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"math/big"
	"net"
	"net/textproto"
	"strings"
	"sync"
	"testing"
	"time"
)

// Received is one accepted message.
type Received struct {
	From string
	To   []string
	Data []byte
}

// Option configures a Sink.
type Option func(*Sink)

// WithTLS offers STARTTLS with a generated test certificate.
func WithTLS() Option { return func(s *Sink) { s.useTLS = true } }

// WithImplicitTLS serves TLS from the first byte (smtps://).
func WithImplicitTLS() Option { return func(s *Sink) { s.implicitTLS = true } }

// WithAuth offers AUTH PLAIN and accepts only user and pass.
func WithAuth(user, pass string) Option {
	return func(s *Sink) { s.authUser, s.authPass = user, pass }
}

// DropOnQuit closes the connection on QUIT without a reply.
func DropOnQuit() Option { return func(s *Sink) { s.dropQuit = true } }

// RejectAll makes every RCPT fail with the given SMTP code.
func RejectAll(code int) Option { return func(s *Sink) { s.reject = code } }

// ReplyToMessage answers the end of a message with code and drops it.
func ReplyToMessage(code int) Option { return func(s *Sink) { s.endCode = code } }

// DropAfterMessage accepts a message and closes the connection without the
// reply.
func DropAfterMessage() Option { return func(s *Sink) { s.dropEnd = true } }

// DropInMessage closes the connection when the message should begin.
func DropInMessage() Option { return func(s *Sink) { s.dropData = true } }

// Sink is a minimal SMTP server.
type Sink struct {
	ln                 net.Listener
	useTLS             bool
	implicitTLS        bool
	authUser, authPass string
	dropQuit           bool
	reject             int
	endCode            int
	dropEnd, dropData  bool
	cert               tls.Certificate
	pool               *x509.CertPool
	mu                 sync.Mutex
	msgs               []Received
	auths              []string
}

// Start listens on 127.0.0.1:0 and stops on cleanup.
func Start(t testing.TB, opts ...Option) *Sink {
	t.Helper()
	s := &Sink{}
	for _, o := range opts {
		o(s)
	}
	if s.useTLS || s.implicitTLS {
		s.cert, s.pool = Cert(t)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if s.implicitTLS {
		ln = tls.NewListener(ln, &tls.Config{Certificates: []tls.Certificate{s.cert}})
	}
	s.ln = ln
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return s
}

// URL is the smtp:// (smtps:// with WithImplicitTLS) URL for the sink.
func (s *Sink) URL() string {
	if s.implicitTLS {
		return "smtps://" + s.ln.Addr().String()
	}
	u := "smtp://" + s.ln.Addr().String()
	if !s.useTLS {
		u += "?tls=none"
	}
	return u
}

// CertPool trusts the sink's test certificate (nil without WithTLS or
// WithImplicitTLS).
func (s *Sink) CertPool() *x509.CertPool { return s.pool }

// Messages returns the accepted messages.
func (s *Sink) Messages() []Received {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Received(nil), s.msgs...)
}

// Auths returns each AUTH PLAIN attempt as "user:password".
func (s *Sink) Auths() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.auths...)
}

// auth checks one AUTH PLAIN line with its initial response.
func (s *Sink) auth(line string) bool {
	f := strings.Fields(line)
	if len(f) != 3 || !strings.EqualFold(f[1], "PLAIN") {
		return false
	}
	raw, err := base64.StdEncoding.DecodeString(f[2])
	parts := bytes.Split(raw, []byte{0})
	if err != nil || len(parts) != 3 {
		return false
	}
	user, pass := string(parts[1]), string(parts[2])
	s.mu.Lock()
	s.auths = append(s.auths, user+":"+pass)
	s.mu.Unlock()
	return s.authUser != "" && user == s.authUser && pass == s.authPass
}

// Cert is a certificate for 127.0.0.1 and the pool that trusts it.
func Cert(t testing.TB) (tls.Certificate, *x509.CertPool) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "127.0.0.1"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, DNSNames: []string{"localhost"},
		BasicConstraintsValid: true, IsCA: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pool
}

func (s *Sink) serve(conn net.Conn) {
	defer func() { conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(time.Minute))
	tp := textproto.NewConn(conn)
	say := func(f string, a ...any) { _ = tp.PrintfLine(f, a...) }
	say("220 sink ESMTP ready")
	var cur Received
	upgraded := false
	for {
		line, err := tp.ReadLine()
		if err != nil {
			return
		}
		verb := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(verb, "EHLO"):
			lines := []string{"sink"}
			if s.useTLS && !upgraded {
				lines = append(lines, "STARTTLS")
			}
			if s.authUser != "" {
				lines = append(lines, "AUTH PLAIN")
			}
			for i, l := range lines {
				sep := "-"
				if i == len(lines)-1 {
					sep = " "
				}
				say("250%s%s", sep, l)
			}
		case strings.HasPrefix(verb, "AUTH "):
			if s.auth(line) {
				say("235 Authentication successful")
			} else {
				say("535 Authentication failed")
			}
		case strings.HasPrefix(verb, "HELO"):
			say("250 sink")
		case strings.HasPrefix(verb, "STARTTLS") && s.useTLS && !upgraded:
			say("220 Ready to start TLS")
			tc := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{s.cert}})
			if err := tc.Handshake(); err != nil {
				return
			}
			conn = tc
			tp = textproto.NewConn(tc)
			upgraded = true
		case strings.HasPrefix(verb, "MAIL FROM:"):
			cur = Received{From: angle(line)}
			say("250 OK")
		case strings.HasPrefix(verb, "RCPT TO:"):
			if s.reject != 0 {
				say("%d rejected", s.reject)
				continue
			}
			cur.To = append(cur.To, angle(line))
			say("250 OK")
		case verb == "DATA":
			say("354 End data with <CR><LF>.<CR><LF>")
			if s.dropData {
				return
			}
			data, err := tp.ReadDotBytes()
			if err != nil {
				return
			}
			if s.endCode != 0 {
				say("%d not taken", s.endCode)
				cur = Received{}
				continue
			}
			cur.Data = data
			s.mu.Lock()
			s.msgs = append(s.msgs, cur)
			s.mu.Unlock()
			cur = Received{}
			if s.dropEnd {
				return
			}
			say("250 OK queued")
		case verb == "RSET":
			cur = Received{}
			say("250 OK")
		case verb == "NOOP":
			say("250 OK")
		case verb == "QUIT":
			if s.dropQuit {
				return
			}
			say("221 Bye")
			return
		default:
			say("502 command not implemented")
		}
	}
}

func angle(line string) string {
	i, j := strings.Index(line, "<"), strings.LastIndex(line, ">")
	if i < 0 || j < i {
		return strings.TrimSpace(line[strings.Index(line, ":")+1:])
	}
	return line[i+1 : j]
}
