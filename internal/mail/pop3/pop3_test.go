package pop3

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"salescompel/internal/mail/mailtest"
	"salescompel/internal/mail/pop3/pop3test"
)

func parse(t *testing.T, url, password string) *Server {
	t.Helper()
	s, err := Parse(url, password)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func dial(t *testing.T, s *Server) *Conn {
	t.Helper()
	c, err := s.Dial(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func TestPOP3Parse(t *testing.T) {
	for url, addr := range map[string]string{
		"pop3s://u@mail.example.com": "mail.example.com:995", "pop3://u@mail.example.com": "mail.example.com:110", "pop3s://u:p@mail.example.com:99": "mail.example.com:99",
	} {
		if s := parse(t, url, ""); s.addr != addr || s.plain || s.implicitTLS != strings.HasPrefix(url, "pop3s") || s.HasPassword() != strings.Contains(url, ":p@") {
			t.Errorf("%s: %+v", url, s)
		}
	}
	for _, bad := range []string{"", "mail.example.com", "http://u@h", "pop3://h", "pop3://@h", "pop3://u@", "pop3://u%0d%0aDELE@h", "pop3://u:secret@h:port"} {
		if _, err := Parse(bad, "secret"); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if _, err := Parse("pop3://u@h", "a\nb"); err == nil {
		t.Error("a password with a line break was accepted")
	}
}

func TestPOP3Session(t *testing.T) {
	box := (&pop3test.Server{STLS: true}).Start(t)
	long := "X: " + strings.Repeat("x", 3*maxLine)
	one := box.Add(long + "\n\n.dot\n..\n.\nlast\n")
	two := box.Add("Subject: two\n\nbody\n")
	s := parse(t, box.URL(), pop3test.Password)
	s.TLS = &tls.Config{RootCAs: box.CertPool(), ServerName: "127.0.0.1"}
	c := dial(t, s)
	n, err := c.Count()
	if err != nil || n != 2 {
		t.Fatal(n, err)
	}
	list, err := c.List(n)
	if err != nil || !slices.Equal(list, []Message{{1, one}, {2, two}}) {
		t.Fatal(list, err)
	}
	text, err := c.Retrieve(1, 1<<20)
	if err != nil || string(text) != strings.ReplaceAll(long+"\n\n.dot\n..\n.\nlast\n", "\n", "\r\n") {
		t.Fatalf("%d octets, %v", len(text), err)
	}
	if text, err = c.Retrieve(1, 5000); err != nil || string(text) != long[:5000] {
		t.Fatalf("cut: %d octets, %v", len(text), err)
	}
	if text, err = c.Top(1, 1, 1<<20); err != nil || !strings.HasSuffix(string(text), "x\r\n\r\n.dot\r\n") {
		t.Fatalf("TOP: %d octets, %v", len(text), err)
	}
	if _, err = c.Retrieve(3, 10); !errors.Is(err, ErrRefused) || c.Broken() {
		t.Fatal(err)
	}
	if err = c.Delete(1); err != nil {
		t.Fatal(err)
	}
	c.Close()
	if len(box.UIDs()) != 2 {
		t.Fatal("deleted without QUIT")
	}
	c = dial(t, s)
	if err = errors.Join(c.Delete(1), c.Quit()); err != nil || !slices.Equal(box.UIDs(), []string{two}) {
		t.Fatal(err, box.UIDs())
	}
	if _, err = c.Count(); err == nil {
		t.Fatal("a command after QUIT")
	}
}

func TestPOP3SignIn(t *testing.T) {
	box := (&pop3test.Server{NoTop: true}).Start(t)
	box.Add("A: b\n\n")
	if _, err := parse(t, box.URL(), "wrong").Dial(t.Context()); !errors.Is(err, ErrRefused) || strings.Contains(err.Error(), "wrong") {
		t.Fatal(err)
	}
	c := dial(t, parse(t, box.URL(), pop3test.Password))
	if _, err := c.Top(1, 0, 10); !errors.Is(err, ErrRefused) || c.HasTop() || c.Broken() {
		t.Fatal(err)
	}
	box.Do(func() { box.InUse = true })
	if _, err := parse(t, box.URL(), pop3test.Password).Dial(t.Context()); !errors.Is(err, ErrInUse) {
		t.Fatal(err)
	}
}

// script is a server that answers each command with the next reply, and the
// greeting with the first. It returns the URL and what it received.
func script(t *testing.T, replies ...string) (string, func() []string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	received := make(chan []string, 1)
	go func() {
		var got []string
		defer func() { received <- got }()
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(time.Minute))
		r := bufio.NewReader(conn)
		for i, reply := range replies {
			if i > 0 {
				line, err := r.ReadString('\n')
				if err != nil {
					return
				}
				got = append(got, strings.TrimSpace(line))
			}
			if reply == "endless" {
				for chunk := strings.Repeat("x", 1<<16); ; {
					if _, err := io.WriteString(conn, chunk); err != nil {
						return
					}
				}
			}
			if _, err := io.WriteString(conn, reply); err != nil {
				return
			}
		}
		// Nothing more is answered.
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			got = append(got, strings.TrimSpace(line))
		}
	}()
	return "pop3://user@" + ln.Addr().String(), func() []string { return <-received }
}

func TestPOP3NeedsTLS(t *testing.T) {
	for name, replies := range map[string][]string{
		"not offered": {"+OK\r\n", "-ERR no\r\n"}, "data before the handshake": {"+OK\r\n", "+OK\r\n+OK\r\n+OK\r\n"},
	} {
		url, received := script(t, replies...)
		if _, err := parse(t, url, "secret").Dial(t.Context()); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: %v", name, err)
		}
		if got := received(); !slices.Equal(got, []string{"STLS"}) {
			t.Errorf("%s: the server received %d commands", name, len(got))
		}
	}
	// A certificate nobody trusts, with STLS and with TLS from the start.
	box := (&pop3test.Server{STLS: true}).Start(t)
	if _, err := parse(t, box.URL(), pop3test.Password).Dial(t.Context()); err == nil || slices.Contains(box.Commands(), "USER") {
		t.Errorf("untrusted certificate: %v, %v", err, box.Commands())
	}
	cert, pool := mailtest.Cert(t)
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				for r := bufio.NewReader(conn); ; {
					if _, err := io.WriteString(conn, "+OK\r\n"); err != nil {
						return
					}
					if _, err := r.ReadString('\n'); err != nil {
						return
					}
				}
			}()
		}
	}()
	s := parse(t, "pop3s://user@"+ln.Addr().String(), "secret")
	if _, err = s.Dial(t.Context()); err == nil {
		t.Error("pop3s: an untrusted certificate was accepted")
	}
	s.TLS = &tls.Config{RootCAs: pool}
	s.TLS.ServerName = "127.0.0.1"
	dial(t, s)
}

func TestPOP3Bounds(t *testing.T) {
	const ok = "+OK\r\n"
	signedIn := []string{ok, ok, ok}
	list := func(c *Conn) error {
		n, err := c.Count()
		if err == nil {
			_, err = c.List(n)
		}
		return err
	}
	read := func(c *Conn) error { _, err := c.Retrieve(1, 100); return err }
	for name, tc := range map[string]struct {
		replies []string
		do      func(*Conn) error
	}{
		"endless reply":        {[]string{"endless"}, list},
		"not a reply":          {[]string{"* OK IMAP\r\n"}, list},
		"STAT without number":  {[]string{"+OK many\r\n"}, list},
		"STAT below zero":      {[]string{"+OK -1 0\r\n"}, list},
		"more than STAT says":  {[]string{"+OK 1 9\r\n", "+OK\r\n1 a\r\n2 b\r\n.\r\n"}, list},
		"fewer than STAT says": {[]string{"+OK 3 9\r\n", "+OK\r\n1 a\r\n2 b\r\n.\r\n"}, list},
		"number twice":         {[]string{"+OK 2 9\r\n", "+OK\r\n1 a\r\n1 b\r\n.\r\n"}, list},
		"UID twice":            {[]string{"+OK 3 9\r\n", "+OK\r\n1 a\r\n2 b\r\n3 a\r\n.\r\n"}, list},
		"no UID":               {[]string{"+OK 1 9\r\n", "+OK\r\n1\r\n.\r\n"}, list},
		"long UID":             {[]string{"+OK 1 9\r\n", "+OK\r\n1 " + strings.Repeat("a", 71) + "\r\n.\r\n"}, list},
		"UID with a space":     {[]string{"+OK 1 9\r\n", "+OK\r\n1 a b\r\n.\r\n"}, list},
		"endless list line":    {[]string{"+OK 1 9\r\n", "endless"}, list},
		"endless message":      {[]string{"endless"}, read},
		"endless message line": {[]string{"+OK\r\n" + strings.Repeat("y", 2<<20)}, read},
		"message without end":  {[]string{"+OK\r\nA: b\r\n"}, read},
		"bare LF in a list":    {[]string{"+OK 1 9\r\n", "+OK\r\n1 a\n.\r\n"}, list},
		"answers to nothing":   {[]string{"+OK 1 9\r\n+OK\r\n1 a\r\n.\r\n"}, list},
		"no answer":            {nil, list},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			url, _ := script(t, slices.Concat(signedIn, tc.replies)...)
			s := parse(t, url+"?tls=none", "secret")
			s.Bytes = 1 << 20
			c := dial(t, s)
			// Shorter only now: a slow sign-in must not fail the test.
			c.timeout = 2 * time.Second
			if err := tc.do(c); err == nil || !c.Broken() {
				t.Fatalf("%v, broken %v", err, c.Broken())
			}
		})
	}
	// A server that passes on a bare LF: the dot after it isn't the end, and the
	// text behind it answers no command.
	t.Run("dot after a bare LF", func(t *testing.T) {
		text := "A: b\r\n\r\nx\n.\r\n+OK\r\ny\r\n"
		url, _ := script(t, slices.Concat(signedIn, []string{"+OK\r\n" + text + ".\r\n", "-ERR no\r\n"})...)
		c := dial(t, parse(t, url+"?tls=none", "secret"))
		if got, err := c.Retrieve(1, 1000); err != nil || string(got) != text {
			t.Fatalf("%q, %v", got, err)
		}
		if err := c.Delete(1); !errors.Is(err, ErrRefused) {
			t.Fatal(err)
		}
	})
	// CR and LF in two pieces of the buffer, then the end or a dot of the text.
	t.Run("line end across pieces", func(t *testing.T) {
		for pad := maxLine - 8; pad < maxLine+8; pad++ {
			long := strings.Repeat("x", pad)
			url, _ := script(t, slices.Concat(signedIn, []string{"+OK\r\n" + long + "\r\n..\r\n" + long + "\r\n.\r\n"})...)
			if got, err := dial(t, parse(t, url+"?tls=none", "secret")).Retrieve(1, 1<<20); err != nil || string(got) != long+"\r\n.\r\n"+long+"\r\n" {
				t.Fatalf("%d: %d octets, %v", pad, len(got), err)
			}
		}
	})
	t.Run("cancelled", func(t *testing.T) {
		url, _ := script(t, signedIn...)
		ctx, cancel := context.WithCancel(t.Context())
		c, err := parse(t, url+"?tls=none", "secret").Dial(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		cancel()
		if _, err := c.Count(); err == nil {
			t.Fatal("a command after the context ended")
		}
	})
	t.Run("long list", func(t *testing.T) {
		var b strings.Builder
		for i := range 20000 {
			fmt.Fprintf(&b, "%d uid-%d\r\n", i+1, i)
		}
		url, _ := script(t, slices.Concat(signedIn, []string{"+OK 20000 1\r\n", "+OK\r\n" + b.String() + ".\r\n"})...)
		if err := list(dial(t, parse(t, url+"?tls=none", "secret"))); err != nil {
			t.Fatal(err)
		}
	})
}
