package mail

import (
	"bytes"
	"io"
	"mime"
	"net/mail"
	"strings"
	"testing"
	"time"
)

func goodMessage() Message {
	return Message{
		FromName: "Sales Rep", FromAddress: "rep@example.com",
		To: []string{"a@example.com"}, Cc: []string{"c@example.com"}, Bcc: []string{"b@example.com"},
		Subject: "Hello", Text: "Body text", MessageID: "<id1@example.com>",
	}
}

func TestMessageRefusesHeaderInjection(t *testing.T) {
	if err := goodMessage().Validate(); err != nil {
		t.Fatalf("good message: %v", err)
	}
	evil := "a\r\nBcc: x@example.com"
	cases := map[string]func(*Message){
		"subject":   func(m *Message) { m.Subject = evil },
		"fromName":  func(m *Message) { m.FromName = evil },
		"from":      func(m *Message) { m.FromAddress = "x@example.com\r\nBcc: y@example.com" },
		"to":        func(m *Message) { m.To = []string{"x@example.com\nBcc: y@example.com"} },
		"cc":        func(m *Message) { m.Cc = []string{"x@example.com\r\n"} },
		"bcc":       func(m *Message) { m.Bcc = []string{"x@example.com\rfoo"} },
		"msgid":     func(m *Message) { m.MessageID = "<a>\r\nX: y" },
		"fromName2": func(m *Message) { m.FromAddress = "Name <rep@example.com>" },
		"fromSpace": func(m *Message) { m.FromAddress = " rep@example.com" },
		"badaddr":   func(m *Message) { m.To = []string{"not an address"} },
	}
	for name, mut := range cases {
		m := goodMessage()
		mut(&m)
		if err := m.Validate(); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestMessageEncodesNonASCIIHeaders(t *testing.T) {
	m := goodMessage()
	m.Subject = "שלום – café"
	raw, err := m.Bytes(time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	got, err := new(mime.WordDecoder).DecodeHeader(parsed.Header.Get("Subject"))
	if err != nil || got != m.Subject {
		t.Fatalf("subject %q err %v", got, err)
	}
	if parsed.Header.Get("Message-Id") != "<id1@example.com>" {
		t.Errorf("message id: %q", parsed.Header.Get("Message-Id"))
	}
	if parsed.Header.Get("Date") == "" {
		t.Error("no date")
	}
}

func TestMessageBccNotInHeaders(t *testing.T) {
	raw, err := goodMessage().Bytes(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "b@example.com") || strings.Contains(strings.ToLower(string(raw)), "bcc:") {
		t.Fatalf("bcc leaked:\n%s", raw)
	}
	parsed, _ := mail.ReadMessage(bytes.NewReader(raw))
	if !strings.Contains(parsed.Header.Get("Cc"), "c@example.com") {
		t.Errorf("cc missing")
	}
	body, _ := io.ReadAll(parsed.Body)
	if !strings.Contains(string(body), "Body text") {
		t.Errorf("body: %q", body)
	}
	if ct := parsed.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/plain; charset=utf-8") {
		t.Errorf("content type %q", ct)
	}
}

func TestMessageMultipartWhenHTML(t *testing.T) {
	m := goodMessage()
	m.HTML = "<p>Hi</p>"
	raw, err := m.Bytes(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	parsed, _ := mail.ReadMessage(bytes.NewReader(raw))
	mt, params, err := mime.ParseMediaType(parsed.Header.Get("Content-Type"))
	if err != nil || mt != "multipart/alternative" || params["boundary"] == "" {
		t.Fatalf("content type %q %v", mt, err)
	}
	s := string(raw)
	if !strings.Contains(s, "text/plain") || !strings.Contains(s, "text/html") || !strings.Contains(s, "<p>Hi</p>") {
		t.Errorf("parts missing:\n%s", s)
	}
}
