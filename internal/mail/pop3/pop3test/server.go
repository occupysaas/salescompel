// Package pop3test is an in-process POP3 server for tests.
package pop3test

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"salescompel/internal/mail/mailtest"
)

// User and Password are what the server accepts.
const (
	User     = "bounces"
	Password = "mailbox-secret"
)

// Server holds one mailbox. Set its fields before Start or under Do.
type Server struct {
	STLS     bool   // offer STLS and refuse to sign in before it
	NoTop    bool   // refuse TOP
	InUse    bool   // answer PASS with [IN-USE]
	DropQuit bool   // close the connection on QUIT and delete nothing
	Broken   string // the UID of a message whose reading ends the connection

	BrokenDelete string // the UID of a message whose deletion ends the connection

	mu       sync.Mutex
	ln       net.Listener
	cert     tls.Certificate
	pool     *x509.CertPool
	messages []message
	next     int
	reads    map[string]int
	sessions int
	commands []string
}

type message struct{ uid, text string }

// Start listens on 127.0.0.1 until the test ends.
func (s *Server) Start(t testing.TB) *Server {
	t.Helper()
	s.reads = map[string]int{}
	s.cert, s.pool = mailtest.Cert(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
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

// URL is the mailbox's URL without the password.
func (s *Server) URL() string {
	u := "pop3://" + User + "@" + s.ln.Addr().String()
	if !s.STLS {
		u += "?tls=none"
	}
	return u
}

// CertPool trusts the server's certificate.
func (s *Server) CertPool() *x509.CertPool { return s.pool }

// Do changes the server while it runs.
func (s *Server) Do(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f()
}

// Add puts a message at the end of the mailbox and returns its UID.
func (s *Server) Add(text string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	uid := fmt.Sprintf("uid-%d", s.next)
	s.messages = append(s.messages, message{uid, text})
	return uid
}

// Replace gives the message uid another text.
func (s *Server) Replace(uid, text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.messages {
		if s.messages[i].uid == uid {
			s.messages[i].text = text
		}
	}
}

// UIDs are the messages in the mailbox.
func (s *Server) UIDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []string{}
	for _, m := range s.messages {
		out = append(out, m.uid)
	}
	return out
}

// Reads is how often a message was read beyond its header.
func (s *Server) Reads(uid string) int { return s.read(uid) }

// Headers is how often only the header of a message was read.
func (s *Server) Headers(uid string) int { return s.read("header " + uid) }

func (s *Server) read(key string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reads[key]
}

// Commands are the verbs received, in order.
func (s *Server) Commands() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.commands...)
}

func (s *Server) serve(conn net.Conn) {
	defer func() { conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(time.Minute))
	tp := textproto.NewConn(conn)
	say := func(f string, a ...any) { _ = tp.PrintfLine(f, a...) }
	say("+OK ready")
	secure, user := false, false
	var box []message // the snapshot of the session, nil before it signed in
	deleted := map[int]bool{}
	for {
		line, err := tp.ReadLine()
		if err != nil {
			return
		}
		verb, rest, _ := strings.Cut(line, " ")
		s.mu.Lock()
		s.commands = append(s.commands, verb)
		stls, noTop, inUse, dropQuit, broken, brokenDelete := s.STLS, s.NoTop, s.InUse, s.DropQuit, s.Broken, s.BrokenDelete
		s.mu.Unlock()
		number, argument, _ := strings.Cut(rest, " ")
		n, _ := strconv.Atoi(number)
		if verb == "TOP" || verb == "RETR" || verb == "DELE" {
			if n < 1 || n > len(box) || deleted[n] {
				say("-ERR no such message")
				continue
			}
		}
		switch {
		case verb == "STLS" && stls && !secure:
			say("+OK")
			tc := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{s.cert}})
			if tc.Handshake() != nil {
				return
			}
			conn, tp, secure = tc, textproto.NewConn(tc), true
		case verb == "USER" && (secure || !stls):
			user = rest == User
			say("+OK")
		case verb == "PASS" && user && inUse:
			say("-ERR [IN-USE] locked")
		case verb == "PASS" && user && rest == Password:
			s.mu.Lock()
			box = append([]message{}, s.messages...)
			s.sessions++
			s.mu.Unlock()
			say("+OK")
		case box == nil && verb != "QUIT":
			say("-ERR not signed in")
		case verb == "STAT":
			say("+OK %d 0", len(box))
		case verb == "UIDL":
			say("+OK")
			for i, m := range box {
				say("%d %s", i+1, m.uid)
			}
			say(".")
		case verb == "TOP" && !noTop, verb == "RETR":
			m := box[n-1]
			key := m.uid
			if verb == "TOP" && argument == "0" {
				key = "header " + key
			}
			s.mu.Lock()
			s.reads[key]++
			s.mu.Unlock()
			if m.uid == broken {
				return
			}
			text := strings.ReplaceAll(m.text, "\r\n", "\n")
			if verb == "TOP" {
				head, body, _ := strings.Cut(text, "\n\n")
				lines, _ := strconv.Atoi(argument)
				parts := strings.SplitAfter(body, "\n")
				text = head + "\n\n" + strings.Join(parts[:min(lines, len(parts))], "")
			}
			say("+OK")
			w := tp.DotWriter()
			_, _ = w.Write([]byte(text))
			_ = w.Close()
		case verb == "DELE" && box[n-1].uid == brokenDelete:
			return
		case verb == "DELE":
			deleted[n] = true
			say("+OK")
		case verb == "QUIT":
			if dropQuit {
				return
			}
			gone := map[string]bool{}
			for n := range deleted {
				gone[box[n-1].uid] = true
			}
			s.mu.Lock()
			kept := []message{}
			for _, m := range s.messages {
				if !gone[m.uid] {
					kept = append(kept, m)
				}
			}
			s.messages = kept
			s.mu.Unlock()
			say("+OK")
			return
		default:
			say("-ERR unknown command")
		}
	}
}
