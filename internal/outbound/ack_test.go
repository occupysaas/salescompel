package outbound

import (
	"strings"
	"testing"
	"time"
)

const (
	ackStart = `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/">`
	ackBody  = `<s:Body><notificationsResponse xmlns="http://soap.sforce.com/2005/09/outbound"><Ack>true</Ack></notificationsResponse></s:Body>`
	ackEnd   = `</s:Envelope>`
	ackTrue  = ackStart + ackBody + ackEnd
)

func TestAckReader(t *testing.T) {
	t.Parallel()
	in := func(old, new string) string {
		if !strings.Contains(ackTrue, old) {
			t.Fatalf("%q is not in the answer", old)
		}
		return strings.Replace(ackTrue, old, new, 1)
	}
	ack := func(value string) string { return in("true", value) }
	accented := ackStart + "<s:Header>\xe9</s:Header>" + ackBody + ackEnd // é in ISO-8859-1.
	padded := func(size int) string { return ackTrue + strings.Repeat(" ", size-len(ackTrue)) }
	for _, tt := range []struct {
		name, answer string
		want         bool
	}{
		{"true", ackTrue, true},
		{"1", ack("1"), true},
		{"spaces around", ack("\n true "), true},
		{"declaration and byte order mark", "\ufeff" + `<?xml version="1.0" encoding="utf-8"?>` + "\n" + ackTrue + "\n", true},
		{"prefixed", ackStart + `<s:Body><o:notificationsResponse xmlns:o="http://soap.sforce.com/2005/09/outbound"><o:Ack>true</o:Ack></o:notificationsResponse></s:Body>` + ackEnd, true},
		{"header", ackStart + `<s:Header><a><Ack>false</Ack></a></s:Header>` + ackBody + ackEnd, true},
		{"1 MiB", padded(MaxAckBytes), true},
		{"US-ASCII", `<?xml version="1.0" encoding="us-ascii"?>` + ackTrue, true},
		{"ISO-8859-1", `<?xml version="1.0" encoding="ISO-8859-1"?>` + accented, true},

		{"1 MiB and a byte", padded(MaxAckBytes + 1), false},
		{"false", ack("false"), false}, {"0", ack("0"), false}, {"empty", ack(""), false},
		{"another case", ack("TRUE"), false}, {"two words", ack("true true"), false},
		{"element in Ack", ack("true<b/>"), false}, {"split by an element", ack("tr<b/>ue"), false},
		{"nothing", "", false}, {"text", "true", false}, {"HTML", "<html><body>OK</body></html>", false},
		{"cut", ackTrue[:len(ackTrue)-1], false}, {"wrong nesting", in("</Ack></notificationsResponse>", "</notificationsResponse></Ack>"), false},
		{"entity declaration", `<!DOCTYPE a [<!ENTITY t "true">]>` + ack("&t;"), false},
		{"document type", `<!DOCTYPE a>` + ackTrue, false}, {"unknown entity", ack("&t;"), false},
		{"cut after Ack", ackTrue[:strings.Index(ackTrue, "</notificationsResponse>")], false},
		{"cut after the body", ackStart + ackBody, false},
		{"US-ASCII with another byte", `<?xml version="1.0" encoding="us-ascii"?>` + accented, false},
		{"ISO-8859-1, not true", `<?xml version="1.0" encoding="iso-8859-1"?>` + ack("tru\xe9"), false},
		{"another character set", `<?xml version="1.0" encoding="utf-16"?>` + ackTrue, false},
		{"SOAP 1.2", in("http://schemas.xmlsoap.org/soap/envelope/", "http://www.w3.org/2003/05/soap-envelope"), false},
		{"another namespace", in("2005/09/outbound", "2005/09/other"), false},
		{"Ack without a namespace", in("<Ack>", `<Ack xmlns="">`), false},
		{"two Acks", in("</Ack>", "</Ack><Ack>true</Ack>"), false},
		{"true, then false", in("</Ack>", "</Ack><Ack>false</Ack>"), false},
		{"two answers", ackStart + strings.Replace(ackBody, "</s:Body>", ackBody[len("<s:Body>"):], 1) + ackEnd, false},
		{"two bodies", ackStart + ackBody + ackBody + ackEnd, false}, {"two envelopes", ackTrue + ackTrue, false},
		{"text after the envelope", ackTrue + "x", false},
		{"fault", ackStart + `<s:Body><s:Fault><faultcode>s:Server</faultcode></s:Fault></s:Body>` + ackEnd, false},
		{"fault before the answer", in("<s:Body>", "<s:Body><s:Fault/>"), false},
		{"fault after the answer", in("</s:Body>", "<s:Fault/></s:Body>"), false},
		{"Ack in the header", ackStart + strings.ReplaceAll(ackBody, "s:Body", "s:Header") + "<s:Body/>" + ackEnd, false},
		{"Ack outside the body", ackStart + ackBody[len("<s:Body>"):len(ackBody)-len("</s:Body>")] + ackEnd, false},
		{"Ack outside the answer", ackStart + `<s:Body><Ack xmlns="http://soap.sforce.com/2005/09/outbound">true</Ack></s:Body>` + ackEnd, false},
		{"another element first", in("<Ack>", "<Other/><Ack>"), false},
		{"no Ack", in("<Ack>true</Ack>", ""), false},
		{"deep nesting", ackStart + "<s:Header>" + strings.Repeat("<a>", 40) + strings.Repeat("</a>", 40) + "</s:Header>" + ackBody + ackEnd, false},
		{"many elements", ackStart + "<s:Header>" + strings.Repeat("<a/>", 1000) + "</s:Header>" + ackBody + ackEnd, false},
	} {
		if got := ReadAck([]byte(tt.answer)); got != tt.want {
			t.Errorf("%s: got %v", tt.name, got)
		}
	}
}

func TestBackoff(t *testing.T) {
	t.Parallel()
	for i, minutes := range []int{1, 2, 4, 8, 16, 32, 64, 120, 120} {
		if got := Backoff(i + 1); got != time.Duration(minutes)*time.Minute {
			t.Errorf("after %d attempts: got %v, want %d minutes", i+1, got, minutes)
		}
	}
	for attempts, want := range map[int]time.Duration{0: time.Minute, -1: time.Minute, 1 << 40: MaxBackoff} {
		if got := Backoff(attempts); got != want {
			t.Errorf("after %d attempts: got %v, want %v", attempts, got, want)
		}
	}
}
