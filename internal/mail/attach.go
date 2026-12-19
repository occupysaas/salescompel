package mail

import (
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/textproto"
	"path"
	"strings"
)

// Attachment is one file sent with a message (D79-11).
type Attachment struct {
	Name, ContentType string
	Data              []byte
}

// base64Line is the longest line of an encoded attachment body (RFC 2045).
const base64Line = 76

// ContentTypeFor is the media type of name's extension, else
// application/octet-stream.
func ContentTypeFor(name string) string {
	if ext := path.Ext(name); ext != "" {
		if t := mime.TypeByExtension(ext); t != "" {
			return t
		}
	}
	return "application/octet-stream"
}

// validateAttachments refuses a name or a content type that could break the
// part's headers (Review Focus 4).
func validateAttachments(list []Attachment) error {
	for _, a := range list {
		switch {
		case a.Name == "":
			return errors.New("attachment has no name")
		case hasCRLF(a.Name):
			return errors.New("attachment name contains a line break")
		case hasCRLF(a.ContentType):
			return errors.New("attachment content type contains a line break")
		}
	}
	return nil
}

// writeMixed writes the Content-Type header, the blank line and a
// multipart/mixed body: first the body Bytes writes without attachments (the
// text part, or the text and HTML alternatives as one nested part), then one
// base64 part per attachment, in order.
func (m Message) writeMixed(b *bytes.Buffer) error {
	mixed := multipart.NewWriter(b)
	b.WriteString("Content-Type: multipart/mixed; boundary=" + mixed.Boundary() + "\r\n\r\n")
	if m.HTML == "" {
		pw, err := mixed.CreatePart(textPartHeader("text/plain"))
		if err != nil {
			return err
		}
		if err := writeQP(pw, m.Text); err != nil {
			return err
		}
	} else {
		var inner bytes.Buffer
		alt := multipart.NewWriter(&inner)
		if err := writeAlternative(alt, m.Text, m.HTML); err != nil {
			return err
		}
		pw, err := mixed.CreatePart(textproto.MIMEHeader{"Content-Type": {"multipart/alternative; boundary=" + alt.Boundary()}})
		if err != nil {
			return err
		}
		if _, err := pw.Write(inner.Bytes()); err != nil {
			return err
		}
	}
	for _, a := range m.Attachments {
		// FormatMediaType quotes the name, or encodes it per RFC 2231 when it
		// holds non-ASCII or control characters.
		disposition := dispositionFor(a.Name)
		if disposition == "" {
			return errors.New("attachment name can't be written")
		}
		contentType := a.ContentType
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		pw, err := mixed.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {contentType},
			"Content-Transfer-Encoding": {"base64"},
			"Content-Disposition":       {disposition},
		})
		if err != nil {
			return err
		}
		if err := writeBase64(pw, a.Data); err != nil {
			return err
		}
	}
	return mixed.Close()
}

// maxDisposition keeps the Content-Disposition line well under RFC 5322's
// 998 octets: FormatMediaType doesn't fold a long name into RFC 2231
// continuations.
const maxDisposition = 900

// dispositionFor is the attachment's Content-Disposition value. A name too
// long for one line loses characters from the end of its base, keeping a
// short extension, until it fits.
func dispositionFor(name string) string {
	ext := path.Ext(name)
	if len(ext) > 16 {
		ext = ""
	}
	base := []rune(strings.TrimSuffix(name, ext))
	for {
		d := mime.FormatMediaType("attachment", map[string]string{"filename": string(base) + ext})
		if len(d) <= maxDisposition || len(base) == 0 {
			return d
		}
		base = base[:len(base)-1]
	}
}

// textPartHeader is the header of a quoted-printable UTF-8 text part.
func textPartHeader(typ string) textproto.MIMEHeader {
	return textproto.MIMEHeader{
		"Content-Type":              {typ + "; charset=utf-8"},
		"Content-Transfer-Encoding": {"quoted-printable"},
	}
}

// writeAlternative writes the text and HTML parts and closes mw.
func writeAlternative(mw *multipart.Writer, text, html string) error {
	for _, p := range []struct{ typ, body string }{{"text/plain", text}, {"text/html", html}} {
		pw, err := mw.CreatePart(textPartHeader(p.typ))
		if err != nil {
			return err
		}
		if err := writeQP(pw, p.body); err != nil {
			return err
		}
	}
	return mw.Close()
}

// writeBase64 writes data base64-encoded in CRLF-separated lines of at most
// base64Line characters.
func writeBase64(w io.Writer, data []byte) error {
	enc := base64.StdEncoding.EncodeToString(data)
	for len(enc) > 0 {
		n := min(base64Line, len(enc))
		line := enc[:n]
		if enc = enc[n:]; enc != "" {
			line += "\r\n"
		}
		if _, err := io.WriteString(w, line); err != nil {
			return err
		}
	}
	return nil
}
