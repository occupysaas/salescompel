package mdapi

import (
	"strings"
	"testing"
)

func TestEnvelope(t *testing.T) {
	for op, body := range map[string]string{
		"deploy":              "<zipFile>AA==</zipFile><DeployOptions/>",
		"checkDeployStatus":   "<asyncProcessId/>",
		"retrieve":            "<request/>",
		"checkRetrieveStatus": "<asyncProcessId/>",
		"describeMetadata":    "<asOfVersion>65.0</asOfVersion>",
		"listMetadata":        "<queries/>",
	} {
		raw := `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Header xmlns="http://soap.sforce.com/2006/04/metadata"><SessionHeader><sessionId>example</sessionId></SessionHeader><CallOptions><client>example</client></CallOptions></s:Header><s:Body xmlns="http://soap.sforce.com/2006/04/metadata"><` + op + ">" + body + "</" + op + "></s:Body></s:Envelope>"
		got, s, p, e := ParseEnvelope([]byte(raw))
		if e != nil || got != op || s != "example" || p.Name != op {
			t.Fatal(got, s, p, e)
		}
		if !strings.Contains(string(Response(op, []byte("<result/>"))), "<"+op+"Response") {
			t.Fatal(op)
		}
	}
	if !strings.Contains(string(Fault("sf:INVALID_XML", "a<b")), "a&lt;b") {
		t.Fatal("escaping")
	}
}
