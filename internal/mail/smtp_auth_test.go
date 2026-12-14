package mail

import (
	"crypto/tls"
	"errors"
	"net"
	"strings"
	"testing"

	"salescompel/internal/mail/mailtest"
)

func TestSMTPImplicitTLSAuthDelivers(t *testing.T) {
	sink := mailtest.Start(t, mailtest.WithImplicitTLS(), mailtest.WithAuth("relay-user", "s3cret-pw"))
	u := strings.Replace(sink.URL(), "smtps://", "smtps://relay-user@", 1)
	s, err := NewSMTP(u, "s3cret-pw", "")
	if err != nil {
		t.Fatal(err)
	}
	s.tlsConfig = &tls.Config{RootCAs: sink.CertPool()}
	if err := s.Send(t.Context(), goodMessage()); err != nil {
		t.Fatal(err)
	}
	if a := sink.Auths(); len(a) != 1 || a[0] != "relay-user:s3cret-pw" {
		t.Fatalf("auths %q", a)
	}
	if n := len(sink.Messages()); n != 1 {
		t.Fatalf("delivered %d", n)
	}
}

// smtp:// requires STARTTLS: a relay that doesn't offer it never sees AUTH.
func TestSMTPStartTLSRequiredBeforeAuth(t *testing.T) {
	sink := mailtest.Start(t, mailtest.WithAuth("relay-user", "s3cret-pw"))
	u := strings.Replace(strings.TrimSuffix(sink.URL(), "?tls=none"), "smtp://", "smtp://relay-user@", 1)
	s, err := NewSMTP(u, "s3cret-pw", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Send(t.Context(), goodMessage()); err == nil {
		t.Fatal("expected error")
	}
	if a := sink.Auths(); len(a) != 0 {
		t.Fatalf("AUTH sent without TLS: %d attempts", len(a))
	}
	if n := len(sink.Messages()); n != 0 {
		t.Fatalf("delivered %d", n)
	}
}

// Once the server accepted the DATA, a failed QUIT doesn't fail the send.
func TestSMTPQuitFailureAfterDataSucceeds(t *testing.T) {
	sink := mailtest.Start(t, mailtest.DropOnQuit())
	s, _ := NewSMTP(sink.URL(), "", "")
	if err := s.Send(t.Context(), goodMessage()); err != nil {
		t.Fatalf("got %v", err)
	}
	if n := len(sink.Messages()); n != 1 {
		t.Fatalf("delivered %d", n)
	}
}

func TestSMTPFailureCategories(t *testing.T) {
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedURL := "smtp://" + closed.Addr().String() + "?tls=none"
	closed.Close()
	rejecting := mailtest.Start(t, mailtest.RejectAll(550))
	authing := mailtest.Start(t, mailtest.WithAuth("relay-user", "right-pw"))
	noTLS := mailtest.Start(t)
	for _, c := range []struct{ url, pass, want string }{
		{closedURL, "", "cannot connect"},
		{rejecting.URL(), "", "recipient refused (550)"},
		{strings.Replace(authing.URL(), "smtp://", "smtp://relay-user@", 1), "wrong-pw", "authentication failed (535)"},
		{strings.TrimSuffix(noTLS.URL(), "?tls=none"), "", "STARTTLS not offered"},
	} {
		s, err := NewSMTP(c.url, c.pass, "")
		if err != nil {
			t.Fatal(err)
		}
		err = s.Send(t.Context(), goodMessage())
		var se *SendError
		if !errors.As(err, &se) || se.Category() != c.want || Category(err) != c.want {
			t.Errorf("%s: got %v, want category %q", c.want, err, c.want)
			continue
		}
		// The error carries no server text, host or credentials.
		for _, leak := range []string{"rejected", "Authentication failed", "127.0.0.1", "wrong-pw", "relay-user"} {
			if strings.Contains(err.Error(), leak) {
				t.Errorf("%s: error leaks %q: %v", c.want, leak, err)
			}
		}
	}
}
