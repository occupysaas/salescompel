package mail

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"salescompel/internal/mail/mailtest"
)

func TestEnvelopePrecedence(t *testing.T) {
	for _, tc := range []struct{ message, variable, want string }{
		{"bounces+1@example.com", "relay@example.com", "bounces+1@example.com"},
		{"bounces+1@example.com", "", "bounces+1@example.com"},
		{"", "relay@example.com", "relay@example.com"},
		{"", "", "rep@example.com"},
	} {
		sink := mailtest.Start(t)
		s, err := NewSMTP(sink.URL(), "", tc.variable)
		if err != nil {
			t.Fatal(err)
		}
		m := goodMessage()
		m.EnvelopeFrom = tc.message
		if err := s.Send(t.Context(), m); err != nil {
			t.Fatal(err)
		}
		got := sink.Messages()
		if len(got) != 1 || got[0].From != tc.want {
			t.Errorf("message %v, variable %v: %d messages or the wrong sender", tc.message != "", tc.variable != "", len(got))
		}
		if tc.message != "" && strings.Contains(string(got[0].Data), tc.message) {
			t.Error("the message text holds its return address")
		}
	}
	for _, bad := range []string{"x", "a@example.com\r\nRCPT TO:<b@example.com>", "A <a@example.com>", "<a@example.com>"} {
		m := goodMessage()
		m.EnvelopeFrom = bad
		if err := m.Validate(); err == nil || strings.Contains(err.Error(), bad) {
			t.Errorf("a bad envelope sender was accepted or named in the error")
		}
	}
}

func TestMessageJSONHasNoEnvelope(t *testing.T) {
	m := goodMessage()
	m.EnvelopeFrom = "bounces+token@example.com"
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "EnvelopeFrom") || strings.Contains(string(raw), "token") {
		t.Fatal("the JSON holds the envelope sender")
	}
}

func TestSendUncertain(t *testing.T) {
	// Far more than the connection buffers, so the close is noticed before
	// the end of the message is sent.
	large := strings.Repeat(strings.Repeat("x", 70)+"\n", 1<<18)
	for _, tc := range []struct {
		name   string
		option mailtest.Option
		text   string
		want   bool
	}{
		{"no reply to the message", mailtest.DropAfterMessage(), "x", true},
		{"a reply that is neither yes nor no", mailtest.ReplyToMessage(354), "x", true},
		{"451 to the message", mailtest.ReplyToMessage(451), "x", false},
		{"554 to the message", mailtest.ReplyToMessage(554), "x", false},
		{"550 for the recipient", mailtest.RejectAll(550), "x", false},
		{"closed within the message", mailtest.DropInMessage(), large, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := NewSMTP(mailtest.Start(t, tc.option).URL(), "", "")
			if err != nil {
				t.Fatal(err)
			}
			m := goodMessage()
			m.Text = tc.text
			err = s.Send(t.Context(), m)
			var se *SendError
			if !errors.As(err, &se) || se.Uncertain() != tc.want || Uncertain(err) != tc.want {
				t.Fatalf("%v: uncertain %v", err, Uncertain(err))
			}
		})
	}
	if Uncertain(nil) || !Uncertain(errors.New("panic")) {
		t.Error("only an unknown error is uncertain")
	}
}
