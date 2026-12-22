package bounce

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"regexp"
	"strings"
	"unicode"
)

const (
	// maxReport is how much of a message is read. A report returns the original
	// message after its status, so what is cut off isn't needed.
	maxReport = 256 << 10
	// maxHeader bounds the header block of a message and the status of a report.
	maxHeader = 64 << 10
	maxParts  = 20
	maxText   = 255 // characters, the length of EmailBouncedReason
)

// Kind is what a report says about the address.
type Kind int

const (
	None Kind = iota // not a failure, or not a report
	Soft             // a failure that may pass or may not be the address's fault
	Hard             // the address doesn't take mail
)

// Report is one message from the bounce mailbox. OrgKey and Token are "" when
// it didn't come to exactly one return address. Recipient is the address that
// failed, "" if the report doesn't say: another one than the mail went to when
// its server forwarded it. Recipient and Reason are a remote server's text:
// untrusted and not for a log, but one line of valid UTF-8 without control
// characters.
type Report struct {
	OrgKey, Token     string
	Kind              Kind
	Recipient, Reason string
}

// ErrMalformed is a message that can't be read. It never holds any of its text.
var ErrMalformed = errors.New("malformed delivery report")

// hardStatus are the RFC 3463 codes that blame the recipient's address or
// mailbox (D80-10). Every other failure is soft: a hard one stops mail to a
// person, so a fault that can be ours must not cause it.
var hardStatus = map[string]bool{"5.1.1": true, "5.1.2": true, "5.1.3": true, "5.1.6": true, "5.1.10": true, "5.2.1": true}

var (
	blankLine = regexp.MustCompile(`\n\r?\n`)
	valueType = regexp.MustCompile(`^[A-Za-z0-9-]+\s*;`) // "smtp;" or "rfc822;"
)

// ParseReport reads a message (RFC 3462 and 3464). It never looks at the
// returned original. With ErrMalformed the report still has the key and token
// if they were found.
func ParseReport(r io.Reader, base Base) (Report, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxReport))
	if err != nil {
		return Report{}, err
	}
	if len(data) > maxHeader && !blankLine.Match(data[:maxHeader]) {
		return Report{}, ErrMalformed
	}
	m, err := mail.ReadMessage(bytes.NewReader(data))
	if err != nil {
		return Report{}, ErrMalformed
	}
	var rep Report
	var ok bool
	if rep.OrgKey, rep.Token, ok = base.recipient(m.Header); !ok {
		return Report{}, nil
	}
	media, params, _ := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if media != "multipart/report" || !strings.EqualFold(params["report-type"], "delivery-status") {
		return rep, nil
	}
	if params["boundary"] == "" {
		return rep, ErrMalformed
	}
	status, err := statusPart(multipart.NewReader(m.Body, params["boundary"]))
	if err != nil || status == nil {
		return rep, err
	}
	return rep, rep.firstFailure(status)
}

// recipient finds the one return address a message was sent to. Two different
// ones can't come from one bounce, so they count as none.
func (b Base) recipient(h mail.Header) (orgKey, token string, ok bool) {
	for _, name := range []string{"To", "Delivered-To", "X-Original-To"} {
		for _, value := range h[name] {
			for _, word := range strings.FieldsFunc(value, func(r rune) bool { return strings.ContainsRune("<>,;:()\"\t ", r) }) {
				k, t, found := b.Parse(word)
				if !found {
					continue
				}
				if ok && (k != orgKey || t != token) {
					return "", "", false
				}
				orgKey, token, ok = k, t, true
			}
		}
	}
	return orgKey, token, ok
}

// statusPart is the report's delivery status, nil when it has none. Only the
// report's own parts are looked at, so nested ones are skipped unread. The
// global type is that of a report on SMTPUTF8 mail (RFC 6533), which net/smtp
// asks for whenever the relay offers it.
func statusPart(parts *multipart.Reader) ([]byte, error) {
	for range maxParts {
		p, err := parts.NextPart()
		if err == io.EOF {
			return nil, nil
		}
		if err != nil {
			return nil, ErrMalformed
		}
		if media, _, _ := mime.ParseMediaType(p.Header.Get("Content-Type")); media != "message/delivery-status" && media != "message/global-delivery-status" {
			continue
		}
		var body io.Reader = p
		// The multipart reader has already decoded quoted-printable.
		if strings.EqualFold(strings.TrimSpace(p.Header.Get("Content-Transfer-Encoding")), "base64") {
			body = base64.NewDecoder(base64.StdEncoding, p)
		}
		status, err := io.ReadAll(io.LimitReader(body, maxHeader+1))
		if err != nil || len(status) > maxHeader {
			return nil, ErrMalformed
		}
		return status, nil
	}
	return nil, ErrMalformed
}

// firstFailure reads the groups of fields up to the first with a failed
// recipient. The group about the message itself has no Action.
func (rep *Report) firstFailure(status []byte) error {
	// ReadMessage reads one group and, as it finds a bufio.Reader, nothing
	// beyond it.
	groups := bufio.NewReader(bytes.NewReader(status))
	for {
		g, err := mail.ReadMessage(groups)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return ErrMalformed
		}
		if !strings.EqualFold(withoutComment(g.Header.Get("Action")), "failed") {
			continue
		}
		code := withoutComment(g.Header.Get("Status"))
		rep.Kind = Soft
		if hardStatus[code] {
			rep.Kind = Hard
		}
		rep.Recipient = cleanText(strings.Trim(withoutType(g.Header.Get("Final-Recipient")), "<> \t"))
		if rep.Recipient == "" {
			// Hard is only for the address the mail went to; a group that
			// names no recipient doesn't say which one failed (D80-10).
			rep.Kind = Soft
		}
		if rep.Reason = cleanText(withoutType(g.Header.Get("Diagnostic-Code"))); rep.Reason == "" {
			rep.Reason = cleanText(code)
		}
		return nil
	}
}

// withoutType cuts the type in front of a value: "smtp; 550 no such user".
func withoutType(s string) string { return s[len(valueType.FindString(s)):] }

// withoutComment cuts the comment that may follow a value: "5.1.1 (unknown)".
func withoutComment(s string) string {
	s, _, _ = strings.Cut(s, "(")
	return strings.TrimSpace(s)
}

// cleanText makes a remote server's text one line that the database takes.
// Format characters (bidirectional overrides, zero-width marks) become spaces
// like control characters, so the text shows as it reads.
func cleanText(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, "\uFFFD"))
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > maxText {
		s = strings.TrimSpace(string(r[:maxText]))
	}
	return s
}
