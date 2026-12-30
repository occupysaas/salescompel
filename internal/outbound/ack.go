package outbound

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"strings"
)

const (
	// MaxAckBytes is how much of an answer is read. A longer one is no
	// acknowledgment.
	MaxAckBytes    = 1 << 20
	maxAckDepth    = 32
	maxAckElements = 1000
)

var ackPath = []xml.Name{
	{Space: soapNS, Local: "Envelope"},
	{Space: soapNS, Local: "Body"},
	{Space: outboundNS, Local: "notificationsResponse"},
	{Space: outboundNS, Local: "Ack"},
}

var soapHeader = xml.Name{Space: soapNS, Local: "Header"}

// ReadAck reports whether an answer acknowledges the notifications: a SOAP 1.1
// envelope whose one body holds one notificationsResponse, and that one Ack of
// "true" or "1", with no other element beside them. The answer comes from
// outside, so anything else counts as no acknowledgment.
func ReadAck(answer []byte) bool {
	if len(answer) > MaxAckBytes {
		return false
	}
	d := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(answer, []byte("\ufeff"))))
	d.CharsetReader = asciiCharset
	// depth counts the open elements, and matched those of them that lie on
	// ackPath, from the root down. found is how much of the path was seen.
	depth, matched, found, elements := 0, 0, 0, 0
	var text strings.Builder
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return false
		}
		switch t := tok.(type) {
		case xml.Directive:
			return false
		case xml.StartElement:
			if elements++; elements > maxAckElements || depth >= maxAckDepth {
				return false
			}
			switch {
			case depth == 1 && found == 1 && t.Name == soapHeader:
				// Skipped with all it holds.
			case matched == depth:
				// The next element of the path, once. Everything else at
				// these places is a fault, a second answer or a stranger.
				if depth >= len(ackPath) || found != depth || t.Name != ackPath[depth] {
					return false
				}
				matched++
				found++
			}
			depth++
		case xml.CharData:
			if matched == len(ackPath) {
				text.Write(t)
			} else if depth == 0 && len(bytes.TrimSpace(t)) > 0 {
				return false
			}
		case xml.EndElement:
			if matched == depth {
				matched--
			}
			depth--
		}
	}
	value := strings.TrimSpace(text.String())
	return found == len(ackPath) && (value == "true" || value == "1")
}

// asciiCharset reads the two declared character sets besides UTF-8 that a
// listener may well name: US-ASCII, and ISO-8859-1, where each byte is the code
// point. Under US-ASCII only bytes that are no UTF-8 are refused.
func asciiCharset(name string, input io.Reader) (io.Reader, error) {
	switch strings.ToLower(name) {
	case "us-ascii":
		return input, nil // The decoder refuses what is no UTF-8.
	case "iso-8859-1":
		raw, err := io.ReadAll(input)
		if err != nil {
			return nil, err
		}
		text := make([]rune, len(raw))
		for i, c := range raw {
			text[i] = rune(c)
		}
		return strings.NewReader(string(text)), nil
	}
	return nil, errors.New("unsupported character set")
}
