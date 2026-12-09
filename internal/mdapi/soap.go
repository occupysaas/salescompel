package mdapi

import (
	"bytes"
	"encoding/xml"
	"errors"
)

const soapNS = "http://schemas.xmlsoap.org/soap/envelope/"

func ParseEnvelope(body []byte) (op, session string, payload *Node, err error) {
	// Allow for base64 padding and 64 KiB of surrounding SOAP XML.
	maxBytes := ((DefaultLimits.Compressed+2)/3)*4 + 64*1024
	return parseEnvelope(body, maxBytes, 3*DefaultLimits.Files+1000)
}

func parseEnvelope(body []byte, maxBytes int64, maxElements int) (op, session string, payload *Node, err error) {
	return parseEnvelopeIn(metadataNS, body, maxBytes, maxElements)
}

// PartnerNS is the namespace of the partner SOAP API.
const PartnerNS = "urn:partner.soap.sforce.com"

// ParsePartnerEnvelope reads a partner SOAP request of at most maxBytes: the
// operation name, the SessionHeader sessionId and the operation element.
func ParsePartnerEnvelope(body []byte, maxBytes int64) (op, session string, payload *Node, err error) {
	return parseEnvelopeIn(PartnerNS, body, maxBytes, 10000)
}

func parseEnvelopeIn(ns string, body []byte, maxBytes int64, maxElements int) (op, session string, payload *Node, err error) {
	malformed := errors.New("Malformed request")
	parent := ""
	check := func(depth int, name xml.Name) error {
		switch depth {
		case 0:
			if name != (xml.Name{Space: soapNS, Local: "Envelope"}) {
				return malformed
			}
		case 1:
			if name.Space != soapNS || (name.Local != "Body" && name.Local != "Header") {
				return malformed
			}
			parent = name.Local
		case 2:
			if (parent == "Body" || name.Local == "SessionHeader") && name.Space != ns {
				return malformed
			}
		case 3:
			if parent == "Header" && name.Local == "sessionId" && name.Space != ns {
				return malformed
			}
		}
		return nil
	}
	root, e := parseXML(body, maxBytes, &maxElements, check)
	if e != nil {
		return "", "", nil, e
	}
	var b, h *Node
	for _, n := range root.Children {
		switch n.Name {
		case "Header":
			if h != nil || b != nil {
				return "", "", nil, malformed
			}
			h = n
		case "Body":
			if b != nil {
				return "", "", nil, malformed
			}
			b = n
		}
	}
	if b == nil || len(b.Children) != 1 {
		return "", "", nil, malformed
	}
	if h != nil {
		if s := h.Child("SessionHeader"); s != nil {
			session = s.Value("sessionId")
		}
	}
	p := b.Children[0]
	return p.Name, session, p, nil
}

func escape(s string) string { var b bytes.Buffer; xml.EscapeText(&b, []byte(s)); return b.String() }

func envelope(body string) []byte {
	return []byte(xml.Header + `<soapenv:Envelope xmlns:soapenv="` + soapNS + `" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:sf="` + metadataNS + `" xmlns="` + metadataNS + `"><soapenv:Body>` + body + "</soapenv:Body></soapenv:Envelope>")
}

func Response(op string, result []byte) []byte {
	if !validOperation(op) {
		return Fault("sf:INVALID_XML", "Malformed request")
	}
	tag := op + "Response"
	return envelope("<" + tag + ">" + string(result) + "</" + tag + ">")
}

func validOperation(s string) bool {
	if s == "" {
		return false
	}
	for i, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || i > 0 && (c >= '0' && c <= '9' || c == '-' || c == '.')) {
			return false
		}
	}
	return true
}

func Fault(code, msg string) []byte {
	return envelope("<soapenv:Fault xmlns=\"\"><faultcode>" + escape(code) + "</faultcode><faultstring>" + escape(msg) + "</faultstring></soapenv:Fault>")
}
