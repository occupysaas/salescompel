package mail

import (
	"crypto/tls"
	"strings"
	"testing"

	"salescompel/internal/mail/mailtest"
)

func TestSMTPSendsToSink(t *testing.T) {
	sink := mailtest.Start(t)
	s, err := NewSMTP(sink.URL(), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !s.Enabled() {
		t.Fatal("not enabled")
	}
	m := goodMessage()
	m.Subject = "Quarterly review"
	m.Text = ".leading dot line\nsecond"
	if err := s.Send(t.Context(), m); err != nil {
		t.Fatal(err)
	}
	got := sink.Messages()
	if len(got) != 1 {
		t.Fatalf("messages: %d", len(got))
	}
	if got[0].From != "rep@example.com" {
		t.Errorf("from %q", got[0].From)
	}
	if strings.Join(got[0].To, ",") != "a@example.com,c@example.com,b@example.com" {
		t.Errorf("to %v", got[0].To)
	}
	if !strings.Contains(string(got[0].Data), "Subject: Quarterly review") {
		t.Errorf("data: %s", got[0].Data)
	}
	if strings.Contains(strings.ToLower(string(got[0].Data)), "bcc:") {
		t.Error("bcc header in data")
	}
}

func TestSMTPEnvelopeFromOverride(t *testing.T) {
	sink := mailtest.Start(t)
	s, _ := NewSMTP(sink.URL(), "", "bounce@example.com")
	if err := s.Send(t.Context(), goodMessage()); err != nil {
		t.Fatal(err)
	}
	if f := sink.Messages()[0].From; f != "bounce@example.com" {
		t.Errorf("from %q", f)
	}
}

func TestSMTPStartTLSRequired(t *testing.T) {
	sink := mailtest.Start(t)
	plain := strings.TrimSuffix(sink.URL(), "?tls=none")
	s, err := NewSMTP(plain, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Send(t.Context(), goodMessage()); err == nil {
		t.Fatal("expected error")
	}
	if n := len(sink.Messages()); n != 0 {
		t.Fatalf("delivered %d", n)
	}
}

func TestSMTPStartTLSDelivers(t *testing.T) {
	sink := mailtest.Start(t, mailtest.WithTLS())
	s, err := NewSMTP(sink.URL(), "", "")
	if err != nil {
		t.Fatal(err)
	}
	s.tlsConfig = &tls.Config{RootCAs: sink.CertPool()}
	if err := s.Send(t.Context(), goodMessage()); err != nil {
		t.Fatal(err)
	}
	if n := len(sink.Messages()); n != 1 {
		t.Fatalf("delivered %d", n)
	}
}

func TestSMTPRejectSurfaces(t *testing.T) {
	sink := mailtest.Start(t, mailtest.RejectAll(550))
	s, _ := NewSMTP(sink.URL(), "", "")
	err := s.Send(t.Context(), goodMessage())
	if err == nil || !strings.Contains(err.Error(), "550") {
		t.Fatalf("got %v", err)
	}
	if strings.Contains(err.Error(), sink.URL()) {
		t.Error("error leaks URL")
	}
}

func TestNewSMTPRejectsBadURL(t *testing.T) {
	for _, u := range []string{"http://x:25", "smtp://", "smtp://%zz", ""} {
		_, err := NewSMTP(u, "pw", "")
		if err == nil {
			t.Errorf("%q: expected error", u)
		} else if strings.Contains(err.Error(), "%zz") {
			t.Errorf("leak: %v", err)
		}
	}
}
