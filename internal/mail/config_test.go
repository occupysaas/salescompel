package mail

import (
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestFromEnvDisabledByDefault(t *testing.T) {
	s, err := FromEnv(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if s.Enabled() {
		t.Fatal("should be disabled")
	}
	if err := s.Send(t.Context(), Message{}); err != ErrDisabled {
		t.Fatalf("got %v", err)
	}
}

func TestFromEnvBadURLHidesValue(t *testing.T) {
	bad := "http://user:hunter2@secret-host:25"
	_, err := FromEnv(env(map[string]string{"SALESCOMPEL_SMTP_URL": bad, "SALESCOMPEL_SMTP_PASSWORD": "pw-secret"}))
	if err == nil {
		t.Fatal("expected error")
	}
	for _, leak := range []string{"hunter2", "secret-host", "pw-secret", bad} {
		if strings.Contains(err.Error(), leak) {
			t.Errorf("error leaks %q: %v", leak, err)
		}
	}
	if !strings.Contains(err.Error(), "SALESCOMPEL_SMTP_URL") {
		t.Errorf("error should name variable: %v", err)
	}
	_, err = FromEnv(env(map[string]string{"SALESCOMPEL_SMTP_URL": "smtp://%zz"}))
	if err == nil || strings.Contains(err.Error(), "%zz") {
		t.Errorf("unparseable URL: %v", err)
	}
}

func TestFromEnvEnabled(t *testing.T) {
	s, err := FromEnv(env(map[string]string{"SALESCOMPEL_SMTP_URL": "smtp://mail.example.com:587"}))
	if err != nil || !s.Enabled() {
		t.Fatalf("%v %v", s, err)
	}
}

func TestFromEnvEnvelopeFromValidated(t *testing.T) {
	base := map[string]string{"SALESCOMPEL_SMTP_URL": "smtp://mail.example.com:587"}
	for _, bad := range []string{"not-an-address", "a@example.com\r\nBcc: x@example.com", "Bounce <bounce@example.com>", "a@example.com\n"} {
		e := map[string]string{"SALESCOMPEL_SMTP_ENVELOPE_FROM": bad}
		for k, v := range base {
			e[k] = v
		}
		_, err := FromEnv(env(e))
		if err == nil || err.Error() != "SALESCOMPEL_SMTP_ENVELOPE_FROM is not a valid email address" {
			t.Errorf("%q: got %v", bad, err)
		}
	}
	base["SALESCOMPEL_SMTP_ENVELOPE_FROM"] = "bounce@example.com"
	if s, err := FromEnv(env(base)); err != nil || !s.Enabled() {
		t.Fatalf("%v %v", s, err)
	}
}
