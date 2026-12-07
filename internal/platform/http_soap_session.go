package platform

import (
	"bytes"
	"encoding/xml"
	"io"
	"strings"
)

// soapPrefixLimit is how much of a SOAP request is read before the session is
// checked. The SessionHeader precedes the Body, so a client that has a session
// sends it well inside this. Anything else is refused without reading on.
const soapPrefixLimit = 64 * 1024

const soapSessionMax = 4096

// readSOAPPrefix reads at most soapPrefixLimit bytes.
func readSOAPPrefix(r io.Reader) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r, soapPrefixLimit))
}

// soapSession returns the SessionHeader sessionId found in the prefix of a
// request, or "" when the prefix has none before the Body, is not XML, or the
// id is implausibly long. It scans tokens and builds no tree.
func soapSession(prefix []byte) string {
	d := xml.NewDecoder(bytes.NewReader(prefix))
	var stack []string
	var id strings.Builder
	collecting := false
	for {
		tok, err := d.Token()
		if err != nil {
			return ""
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name := t.Name.Local
			if len(stack) == 1 && name == "Body" {
				return ""
			}
			if name == "sessionId" && len(stack) > 0 && stack[len(stack)-1] == "SessionHeader" {
				collecting = true
			}
			stack = append(stack, name)
		case xml.CharData:
			if collecting {
				id.Write(t)
				if id.Len() > soapSessionMax {
					return ""
				}
			}
		case xml.EndElement:
			if collecting {
				return strings.TrimSpace(id.String())
			}
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
}
