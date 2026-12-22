package bounce

import (
	"strings"
	"testing"

	"salescompel/internal/mail/pop3"
)

const address, url, password = "SALESCOMPEL_BOUNCE_ADDRESS", "SALESCOMPEL_BOUNCE_MAILBOX_URL", "SALESCOMPEL_BOUNCE_MAILBOX_PASSWORD"

// from reads working settings with changes.
func from(changes map[string]string) (Base, *pop3.Server, error) {
	good := map[string]string{address: "bounces@example.com", url: "pop3s://box@mail.example.com", password: "hunter2"}
	return FromEnv(func(k string) string {
		if v, ok := changes[k]; ok {
			return v
		}
		return good[k]
	})
}

func TestBounceConfig(t *testing.T) {
	if base, mailbox, err := from(nil); err != nil || !base.Set() || mailbox == nil {
		t.Fatal(err)
	}
	if base, mailbox, err := from(map[string]string{address: "", url: "", password: ""}); err != nil || base.Set() || mailbox != nil {
		t.Fatal(err)
	}
	if _, _, err := from(map[string]string{url: "pop3s://box:hunter2@mail.example.com", password: ""}); err != nil {
		t.Fatal(err)
	}
}

func TestBounceConfigErrorsHideValues(t *testing.T) {
	for name, tc := range map[string]struct {
		changes map[string]string
		names   string
	}{
		"address alone":  {map[string]string{url: "", password: ""}, url},
		"URL alone":      {map[string]string{address: "", password: ""}, address},
		"password alone": {map[string]string{address: "", url: ""}, address},
		"no password":    {map[string]string{password: ""}, password},
		"bad address":    {map[string]string{address: "hunter2+x@example.com"}, address},
		"bad URL":        {map[string]string{url: "imap://hunter2@mail.example.com"}, url},
		"no user":        {map[string]string{url: "pop3s://hunter2.example.com"}, url},
	} {
		base, mailbox, err := from(tc.changes)
		if err == nil || base.Set() || mailbox != nil || !strings.HasPrefix(err.Error(), tc.names+" ") {
			t.Errorf("%s: %v", name, err)
			continue
		}
		for _, secret := range []string{"hunter2", "example.com"} {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("%s: the error holds a value", name)
			}
		}
	}
}
