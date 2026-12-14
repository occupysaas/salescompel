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
