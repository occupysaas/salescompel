package mail

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"
	"time"
)

// decodedPart is one part of a multipart body: its Content-Type, its file
// name and its decoded bytes (multipart.Reader already undoes
// quoted-printable; base64 is undone here).
type decodedPart struct {
	contentType, filename string
	body                  []byte
}

func readParts(t *testing.T, r io.Reader, boundary string) []decodedPart {
	t.Helper()
	var out []decodedPart
	mr := multipart.NewReader(r, boundary)
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		var body io.Reader = p
		if strings.EqualFold(p.Header.Get("Content-Transfer-Encoding"), "base64") {
			body = base64.NewDecoder(base64.StdEncoding, p)
		}
		b, err := io.ReadAll(body)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, decodedPart{p.Header.Get("Content-Type"), p.FileName(), b})
	}
}

// topParts parses raw and returns its top-level media type and parts.
func topParts(t *testing.T, raw []byte) (string, []decodedPart) {
	t.Helper()
	parsed, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	media, params, err := mime.ParseMediaType(parsed.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(media, "multipart/") {
		return media, nil
	}
	return media, readParts(t, parsed.Body, params["boundary"])
}

func TestMessageWithAttachments(t *testing.T) {
	all := make([]byte, 256)
	for i := range all {
		all[i] = byte(i)
	}
	m := goodMessage()
	m.HTML = "<p>Hi</p>"
	m.Attachments = []Attachment{{Name: "a.txt", ContentType: "text/plain", Data: []byte("alpha")}, {Name: "b.bin", Data: all}}
	raw, err := m.Bytes(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	media, parts := topParts(t, raw)
	if media != "multipart/mixed" || len(parts) != 3 {
		t.Fatalf("top %q with %d parts:\n%s", media, len(parts), raw)
	}
	altType, params, err := mime.ParseMediaType(parts[0].contentType)
	if err != nil || altType != "multipart/alternative" {
		t.Fatalf("first part %q %v", parts[0].contentType, err)
	}
	alt := readParts(t, bytes.NewReader(parts[0].body), params["boundary"])
	if len(alt) != 2 || !strings.HasPrefix(alt[0].contentType, "text/plain") || string(alt[0].body) != "Body text" ||
		!strings.HasPrefix(alt[1].contentType, "text/html") || string(alt[1].body) != "<p>Hi</p>" {
		t.Fatalf("alternative parts %+v", alt)
	}
	if parts[1].filename != "a.txt" || parts[1].contentType != "text/plain" || string(parts[1].body) != "alpha" {
		t.Errorf("first attachment %q %q %q", parts[1].filename, parts[1].contentType, parts[1].body)
	}
	if parts[2].filename != "b.bin" || parts[2].contentType != "application/octet-stream" || !bytes.Equal(parts[2].body, all) {
		t.Errorf("second attachment %q %q %x", parts[2].filename, parts[2].contentType, parts[2].body)
	}
	// Base64 lines of at most 76 characters, CRLF-separated.
	enc := base64.StdEncoding.EncodeToString(all)
	var lines []string
	for len(enc) > 76 {
		lines, enc = append(lines, enc[:76]), enc[76:]
	}
	if wrapped := strings.Join(append(lines, enc), "\r\n"); !bytes.Contains(raw, []byte(wrapped)) {
		t.Errorf("base64 body not in 76-character lines:\n%s", raw)
	}
}

func TestMessageWithAttachmentsTextOnly(t *testing.T) {
	m := goodMessage()
	m.Attachments = []Attachment{{Name: "a.txt", ContentType: "text/plain", Data: []byte("alpha")}}
	raw, err := m.Bytes(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	media, parts := topParts(t, raw)
	if media != "multipart/mixed" || len(parts) != 2 || !strings.HasPrefix(parts[0].contentType, "text/plain; charset=utf-8") ||
		string(parts[0].body) != "Body text" || parts[0].filename != "" || parts[1].filename != "a.txt" || string(parts[1].body) != "alpha" {
		t.Fatalf("%q %+v", media, parts)
	}
}

func TestMessageWithoutAttachmentsUnchanged(t *testing.T) {
	raw, err := goodMessage().Bytes(time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	want := "From: \"Sales Rep\" <rep@example.com>\r\nTo: <a@example.com>\r\nCc: <c@example.com>\r\nSubject: Hello\r\n" +
		"Date: Mon, 14 Dec 2026 10:00:00 +0000\r\nMessage-ID: <id1@example.com>\r\nMIME-Version: 1.0\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\nBody text"
	if string(raw) != want {
		t.Errorf("text-only bytes changed:\n%q\nwant\n%q", raw, want)
	}
	m := goodMessage()
	m.HTML = "<p>Hi</p>"
	raw, err = m.Bytes(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if media, parts := topParts(t, raw); media != "multipart/alternative" || len(parts) != 2 || bytes.Contains(raw, []byte("multipart/mixed")) {
		t.Fatalf("html message %q with %d parts:\n%s", media, len(parts), raw)
	}
}

// TestAttachmentHeaderSafe (Review Focus 4): quotes and non-ASCII names
// round-trip; a name with a line break can't add a header.
func TestAttachmentHeaderSafe(t *testing.T) {
	for _, name := range []string{`say "hi".txt`, "Grüße.pdf"} {
		m := goodMessage()
		m.Attachments = []Attachment{{Name: name, ContentType: ContentTypeFor(name), Data: []byte("x")}}
		raw, err := m.Bytes(time.Now())
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		media, parts := topParts(t, raw)
		if media != "multipart/mixed" || len(parts) != 2 || parts[1].filename != name || string(parts[1].body) != "x" {
			t.Errorf("%s: %q %+v", name, media, parts)
		}
	}
	for what, a := range map[string]Attachment{
		"crlf name":   {Name: "a.txt\r\nBcc: x@example.com", Data: []byte("x")},
		"lf name":     {Name: "a\n.txt", Data: []byte("x")},
		"empty name":  {Name: "", Data: []byte("x")},
		"crlf type":   {Name: "a.txt", ContentType: "text/plain\r\nBcc: x@example.com", Data: []byte("x")},
		"second file": {Name: "b\r.txt"},
	} {
		m := goodMessage()
		m.Attachments = []Attachment{{Name: "ok.txt", Data: []byte("ok")}, a}
		if what != "second file" {
			m.Attachments = m.Attachments[1:]
		}
		if err := m.Validate(); err == nil {
			t.Errorf("%s: Validate accepted it", what)
		}
		if raw, err := m.Bytes(time.Now()); err == nil {
			t.Errorf("%s: Bytes wrote it:\n%s", what, raw)
		}
	}
}

func TestContentTypeFor(t *testing.T) {
	for name, want := range map[string]string{"x.pdf": "application/pdf", "x.unknownext": "application/octet-stream", "x": "application/octet-stream"} {
		if got := ContentTypeFor(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

// TestAttachmentLongNameFits: a long non-ASCII name is shortened, keeping
// its extension, so no line passes RFC 5322's 998 octets.
func TestAttachmentLongNameFits(t *testing.T) {
	m := goodMessage()
	long := strings.Repeat("é", 255) + ".pdf"
	m.Attachments = []Attachment{{Name: long, ContentType: "application/pdf", Data: []byte("x")}}
	raw, err := m.Bytes(time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(raw), "\r\n") {
		if len(line) > 998 {
			t.Fatalf("line of %d octets: %.60q", len(line), line)
		}
	}
	if !strings.Contains(string(raw), ".pdf") {
		t.Fatal("extension lost")
	}
}
