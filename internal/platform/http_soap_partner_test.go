package platform

import (
	"context"
	"encoding/xml"
	"io"
	"net/http/httptest"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

const partnerNS = "urn:partner.soap.sforce.com"

// partner posts one partner SOAP operation with the given session.
func (f readFixture) partner(session, op, payload string) (int, string) {
	f.t.Helper()
	header := ""
	if session != "" {
		header = `<soapenv:Header><urn:SessionHeader><urn:sessionId>` + session + `</urn:sessionId></urn:SessionHeader></soapenv:Header>`
	}
	return f.partnerRaw("65.0", `<?xml version="1.0" encoding="UTF-8"?><soapenv:Envelope xmlns:soapenv="http://schemas.xmlsoap.org/soap/envelope/" xmlns:urn="`+partnerNS+`">`+header+
		`<soapenv:Body><urn:`+op+`>`+payload+`</urn:`+op+`></soapenv:Body></soapenv:Envelope>`)
}

func (f readFixture) partnerRaw(version, body string) (int, string) {
	f.t.Helper()
	r := httptest.NewRequest("POST", "/services/Soap/u/"+version, strings.NewReader(body))
	r.Header.Set("Content-Type", "text/xml")
	r.Header.Set("SOAPAction", `""`)
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

var between = regexp.MustCompile(`>\s+<`)

// canonical drops the XML declaration and the whitespace between elements.
func canonical(s string) string {
	s = regexp.MustCompile(`^\s*<\?xml[^>]*\?>`).ReplaceAllString(s, "")
	return strings.TrimSpace(between.ReplaceAllString(s, "><"))
}

// soapFixture reads a response fixture with its ids replaced.
func soapFixture(t *testing.T, name string, replace ...string) string {
	t.Helper()
	b, e := os.ReadFile("testdata/lifecycle/" + name)
	if e != nil {
		t.Fatal(e)
	}
	return canonical(strings.NewReplacer(replace...).Replace(string(b)))
}

func ids(list ...string) string {
	var b strings.Builder
	for _, id := range list {
		b.WriteString("<urn:ids>" + id + "</urn:ids>")
	}
	return b.String()
}

type faultDoc struct {
	Code   string `xml:"Body>Fault>faultcode"`
	String string `xml:"Body>Fault>faultstring"`
	Detail string `xml:"Body>Fault>detail>UnexpectedErrorFault>exceptionCode"`
	Msg    string `xml:"Body>Fault>detail>UnexpectedErrorFault>exceptionMessage"`
}

func parseFault(t *testing.T, text string) faultDoc {
	t.Helper()
	var d faultDoc
	if e := xml.Unmarshal([]byte(text), &d); e != nil {
		t.Fatal(e, text)
	}
	return d
}

func deletedAccount(t *testing.T, f writeFixture, name string) string {
	t.Helper()
	p := Principal{Tenant: f.tenant, User: f.user}
	id, e := f.s.Create(context.Background(), p, "Account", map[string]any{"Name": name})
	if e != nil {
		t.Fatal(e)
	}
	if e = f.s.Delete(context.Background(), p, "Account", id); e != nil {
		t.Fatal(e)
	}
	return id
}

// D30-29: results in request order, errors before id and success.
func TestSoapPartnerUndelete(t *testing.T) {
	f := newWriteFixture(t)
	p := Principal{Tenant: f.tenant, User: f.user}
	bin := deletedAccount(t, f, "Bin")
	contact, e := f.s.Create(context.Background(), p, "Contact", map[string]any{"LastName": "Live"})
	if e != nil {
		t.Fatal(e)
	}
	code, text := f.partner(f.token, "undelete", ids(bin, contact))
	if code != 200 {
		t.Fatal(code, text)
	}
	want := soapFixture(t, "soap-undelete-response.xml", "001xx000003DGb2AAG", bin, "003xx000004TmiQAAS", contact)
	if canonical(text) != want {
		t.Fatalf("response\n%s\nwant\n%s", canonical(text), want)
	}
	if _, e = f.s.Read(context.Background(), p, "Account", bin); e != nil {
		t.Fatal("the account was not restored", e)
	}
	// The same call with the 15-character form answers with 18 characters.
	again := deletedAccount(t, f, "Again")
	_, text = f.partner(f.token, "undelete", ids(again[:15]))
	if !strings.Contains(text, "<id>"+again+"</id><success>true</success>") {
		t.Fatal(text)
	}
}

func TestSoapPartnerUndeleteChildAndReadOnlyDefaults(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	p := Principal{Tenant: f.tenant, User: f.user}
	account, e := f.s.Create(ctx, p, "Account", map[string]any{"Name": "Parent"})
	if e != nil {
		t.Fatal(e)
	}
	contact, e := f.s.Create(ctx, p, "Contact", map[string]any{"LastName": "Child", "AccountId": account})
	if e != nil {
		t.Fatal(e)
	}
	if e = f.s.Delete(ctx, p, "Account", account); e != nil {
		t.Fatal(e)
	}
	_, text := f.partner(f.token, "undelete", ids(contact))
	for _, part := range []string{"<message>Cannot undelete a record that was deleted with its parent. Undelete the parent first.</message><statusCode>UNDELETE_FAILED</statusCode></errors><id>" + contact + "</id><success>false</success>"} {
		if !strings.Contains(text, part) {
			t.Fatalf("%s\nwant %s", text, part)
		}
	}
	// The root restores the child with it.
	if _, text = f.partner(f.token, "undelete", ids(account)); !strings.Contains(text, "<success>true</success>") {
		t.Fatal(text)
	}
	if _, e = f.s.Read(ctx, p, "Contact", contact); e != nil {
		t.Fatal("the child did not come back", e)
	}
	// No ids is an empty response.
	if code, text := f.partner(f.token, "undelete", ""); code != 200 || strings.Contains(text, "<result>") {
		t.Fatal(code, text)
	}
}

func TestSoapPartnerEmptyRecycleBin(t *testing.T) {
	f := newWriteFixture(t)
	bin := deletedAccount(t, f, "Empty")
	code, text := f.partner(f.token, "emptyRecycleBin", ids(bin))
	if want := soapFixture(t, "soap-empty-response.xml", "001xx000003DGb2AAG", bin); code != 200 || canonical(text) != want {
		t.Fatalf("%d response\n%s\nwant\n%s", code, canonical(text), want)
	}
	// Gone for good: emptying it again and undeleting it both fail.
	_, text = f.partner(f.token, "emptyRecycleBin", ids(bin))
	if !strings.Contains(text, "<errors><message>not in recycle bin</message><statusCode>INVALID_ID_FIELD</statusCode></errors><id>"+bin+"</id><success>false</success>") {
		t.Fatal(text)
	}
	if _, text = f.partner(f.token, "undelete", ids(bin)); !strings.Contains(text, "entity is not deleted") {
		t.Fatal(text)
	}
}

func TestSoapPartnerGetUpdatedAndDeleted(t *testing.T) {
	f := newChangesFixture(t)
	ctx := context.Background()
	p := Principal{Tenant: f.tenant, User: f.user}
	if e := f.s.Delete(ctx, p, "Account", f.ids[1]); e != nil {
		t.Fatal(e)
	}
	stamp := time.Now().UTC().Add(-time.Hour).Truncate(time.Second).Add(8 * time.Second)
	f.sqlAs("UPDATE sc_bin.accounts SET deleted_date=$3 WHERE tenant_id=$1 AND id=$2", f.tenant, f.ids[1], stamp)
	dates := func(start, end time.Time) string {
		return "<urn:sObjectType>Account</urn:sObjectType><urn:startDate>" + start.Format(time.RFC3339) + "</urn:startDate><urn:endDate>" + end.Format(time.RFC3339) + "</urn:endDate>"
	}
	code, text := f.partner(f.token, "getUpdated", dates(f.base.Add(-time.Minute), f.base.Add(2*time.Hour)))
	if code != 200 {
		t.Fatal(code, text)
	}
	re := regexp.MustCompile(`<latestDateCovered>[^<]*</latestDateCovered>`)
	pair := []string{f.ids[0], f.ids[2]}
	sort.Strings(pair) // ascending, byte order
	want := soapFixture(t, "soap-getupdated-response.xml", "001xx000003DGb1AAG", pair[0], "001xx000003DGb3AAG", pair[1])
	got := canonical(text)
	if !re.MatchString(got) || strings.Contains(got, f.ids[1]) {
		t.Fatal(got)
	}
	if strip := func(s string) string { return re.ReplaceAllString(s, "") }; strip(got) != strip(want) {
		t.Fatalf("response\n%s\nwant\n%s", got, want)
	}
	if !regexp.MustCompile(`<latestDateCovered>\d{4}-\d\d-\d\dT\d\d:\d\d:00\.000Z</latestDateCovered>`).MatchString(got) {
		t.Fatal("SOAP time format:", got)
	}
	code, text = f.partner(f.token, "getDeleted", dates(stamp.Add(-time.Minute), stamp.Add(time.Minute)))
	if code != 200 {
		t.Fatal(code, text)
	}
	dre := regexp.MustCompile(`<(deletedDate|earliestDateAvailable|latestDateCovered)>[^<]*</`)
	want = soapFixture(t, "soap-getdeleted-response.xml", "001xx000003DGb2AAG", f.ids[1])
	if g, w := dre.ReplaceAllString(canonical(text), "<$1></"), dre.ReplaceAllString(want, "<$1></"); g != w {
		t.Fatalf("response\n%s\nwant\n%s", g, w)
	}
	if !strings.Contains(text, "<deletedDate>"+stamp.Format("2006-01-02T15:04:05")+".000Z</deletedDate>") {
		t.Fatal(text)
	}
	// Range errors are faults with the REST code.
	_, text = f.partner(f.token, "getUpdated", dates(time.Now().Add(-31*24*time.Hour), time.Now()))
	if d := parseFault(t, text); d.Detail != "INVALID_REPLICATION_DATE" || d.Msg != "startDate cannot be more than 30 days ago" {
		t.Fatal(text)
	}
	_, text = f.partner(f.token, "getUpdated", "<urn:sObjectType>Nope__c</urn:sObjectType><urn:startDate>"+time.Now().Add(-time.Hour).Format(time.RFC3339)+"</urn:startDate><urn:endDate>"+time.Now().Format(time.RFC3339)+"</urn:endDate>")
	if d := parseFault(t, text); d.Detail != "INVALID_TYPE" {
		t.Fatal(text)
	}
}

func TestSoapPartnerFaults(t *testing.T) {
	f := newWriteFixture(t)
	// D30-28: an operation outside the four is a Client fault naming it.
	for _, op := range []string{"create", "query", "describeSObject"} {
		code, text := f.partner(f.token, op, "")
		if d := parseFault(t, text); code != 500 || d.Code != "soapenv:Client" || d.String != "Operation "+op+" is not supported" {
			t.Fatal(op, code, text)
		}
	}
	// A bad or missing session is the observed INVALID_SESSION_ID fault.
	want := parseFault(t, soapFixtureRaw(t, "soap-undelete-fault.xml"))
	for _, session := range []string{"", "not-a-token"} {
		code, text := f.partner(session, "undelete", "")
		if got := parseFault(t, text); code != 500 || got != want || got.Code != "sf:INVALID_SESSION_ID" {
			t.Fatalf("session %q: %d %s", session, code, text)
		}
	}
	// Invalid XML.
	for _, body := range []string{"not xml at all", ""} {
		code, text := f.partnerRaw("65.0", body)
		if d := parseFault(t, text); code != 500 || d.Code != "soapenv:Client" || d.String != "Content is not allowed in prolog." {
			t.Fatal(body, code, text)
		}
	}
	header := `<?xml version="1.0"?><soapenv:Envelope xmlns:soapenv="http://schemas.xmlsoap.org/soap/envelope/" xmlns:urn="` + partnerNS + `"><soapenv:Header><urn:SessionHeader><urn:sessionId>` + f.token + `</urn:sessionId></urn:SessionHeader></soapenv:Header>`
	for _, body := range []string{header + `<soapenv:Body><urn:undelete>`, header + `<soapenv:Body></soapenv:Body></soapenv:Envelope>`} {
		code, text := f.partnerRaw("65.0", body)
		if d := parseFault(t, text); code != 500 || d.Code != "soapenv:Client" || d.String != "Content is not allowed in prolog." {
			t.Fatal(code, text)
		}
	}
	// Other API versions.
	if _, text := f.partnerRaw("60.0", header+`<soapenv:Body><urn:undelete/></soapenv:Body></soapenv:Envelope>`); parseFault(t, text).Detail != "UNSUPPORTED_API_VERSION" {
		t.Fatal(text)
	}
	if r := httptest.NewRequest("GET", "/services/Soap/u/65.0", nil); true {
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		if w.Code != 405 {
			t.Fatal("GET", w.Code)
		}
	}
}

func soapFixtureRaw(t *testing.T, name string) string {
	t.Helper()
	b, e := os.ReadFile("testdata/lifecycle/" + name)
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}

// D30-32: at most 200 ids per call.
func TestSoapPartnerIDLimit(t *testing.T) {
	f := newWriteFixture(t)
	many := make([]string, 201)
	for i := range many {
		many[i] = "001000000000000AAA"
	}
	for _, op := range []string{"undelete", "emptyRecycleBin"} {
		_, text := f.partner(f.token, op, ids(many...))
		if d := parseFault(t, text); d.Detail != "LIMIT_EXCEEDED" {
			t.Fatal(op, text)
		}
		if _, text = f.partner(f.token, op, ids(many[:200]...)); strings.Contains(text, "Fault") || strings.Count(text, "<result>") != 200 {
			t.Fatalf("%s with 200 ids: %.300s", op, text)
		}
	}
}

func TestSoapPartnerAPIDisabled(t *testing.T) {
	f := newReadFixture(t)
	f.profile("Minimum Access")
	code, text := f.partner(f.token, "undelete", ids("001000000000000AAA"))
	if d := parseFault(t, text); code != 500 || d.Detail != "API_CURRENTLY_DISABLED" {
		t.Fatal(code, text)
	}
}

// countingReader reports how much of an endless body the server consumed.
type countingReader struct{ n int64 }

func (c *countingReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = ' '
	}
	c.n += int64(len(p))
	return len(p), nil
}

// A request without a session is refused after the bounded prefix, never
// reading the rest of the body.
func TestSoapPartnerNoSessionBeforeBody(t *testing.T) {
	f := newWriteFixture(t)
	body := &countingReader{}
	r := httptest.NewRequest("POST", "/services/Soap/u/65.0", io.MultiReader(strings.NewReader(`<soapenv:Envelope xmlns:soapenv="http://schemas.xmlsoap.org/soap/envelope/"><soapenv:Body>`), body))
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	if d := parseFault(t, w.Body.String()); w.Code != 500 || d.Detail != "INVALID_SESSION_ID" {
		t.Fatal(w.Code, w.Body.String())
	}
	if body.n > soapPrefixLimit+1<<16 {
		t.Fatalf("read %d bytes of the body", body.n)
	}
}

// A token without the api scope is not a session for the partner API.
func TestSoapPartnerScopeWithoutAPI(t *testing.T) {
	s, g, n := tokenFixture(t)
	g.Scope = "id"
	v := issueTest(t, s, g, n)
	f := readFixture{t: t, s: s, h: NewHandler(s, ""), token: v.Access}
	code, text := f.partner(f.token, "undelete", ids("001000000000000AAA"))
	if d := parseFault(t, text); code != 500 || d.Code != "sf:INVALID_SESSION_ID" {
		t.Fatal(code, text)
	}
}

// A body over 1 MiB is a fault, not a result.
func TestSoapPartnerBodyTooLarge(t *testing.T) {
	f := newWriteFixture(t)
	header := `<?xml version="1.0"?><soapenv:Envelope xmlns:soapenv="http://schemas.xmlsoap.org/soap/envelope/" xmlns:urn="` + partnerNS + `"><soapenv:Header><urn:SessionHeader><urn:sessionId>` + f.token + `</urn:sessionId></urn:SessionHeader></soapenv:Header>`
	body := header + `<soapenv:Body><urn:undelete><urn:ids>` + strings.Repeat("0", 1<<20) + `</urn:ids></urn:undelete></soapenv:Body></soapenv:Envelope>`
	code, text := f.partnerRaw("65.0", body)
	if d := parseFault(t, text); code != 500 || d.Code != "soapenv:Client" || d.String != "Content is not allowed in prolog." {
		t.Fatal(code, text)
	}
}
