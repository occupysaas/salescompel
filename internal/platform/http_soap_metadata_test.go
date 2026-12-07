package platform

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"salescompel/internal/mdapi"
	"salescompel/internal/metadeploy"
)

const mdNS = "http://soap.sforce.com/2006/04/metadata"

func (f readFixture) soap(version, session, op, payload string) (int, string) {
	f.t.Helper()
	// The CLI sends CallOptions before the session and declares xsi.
	header := `<soapenv:Header><sf:CallOptions><sf:client>sfdx-cli</sf:client></sf:CallOptions>`
	if session != "" {
		header += `<sf:SessionHeader><sf:sessionId>` + session + `</sf:sessionId></sf:SessionHeader>`
	}
	header += `</soapenv:Header>`
	body := `<soapenv:Envelope xmlns:soapenv="http://schemas.xmlsoap.org/soap/envelope/" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:sf="` + mdNS + `">` + header +
		`<soapenv:Body><sf:` + op + `>` + payload + `</sf:` + op + `></soapenv:Body></soapenv:Envelope>`
	r := httptest.NewRequest("POST", "/services/Soap/m/"+version, strings.NewReader(body))
	r.Header.Set("Content-Type", "text/xml")
	r.Header.Set("SOAPAction", `""`)
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

func (f readFixture) work() {
	f.t.Helper()
	e := &metadeploy.Engine{Pool: f.s.pool}
	for i := 0; i < 10; i++ {
		ran, err := e.RunOnce(context.Background())
		if err != nil {
			f.t.Fatal(err)
		}
		if !ran {
			return
		}
	}
}

func objectArchive(t *testing.T) []byte {
	t.Helper()
	object, e := os.ReadFile("../metadeploy/testdata/Compat_P35_Obj__c.object")
	if e != nil {
		t.Fatal(e)
	}
	manifest := mdapi.Package{Version: "65.0", Types: []mdapi.PackageType{{Name: "CustomObject", Members: []string{"Compat_P35_Obj__c"}}}}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, data := range map[string][]byte{"package.xml": manifest.Marshal(), "objects/Compat_P35_Obj__c.object": object} {
		w, e := z.Create(name)
		if e != nil {
			t.Fatal(e)
		}
		w.Write(data)
	}
	if e = z.Close(); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}

var idPattern = regexp.MustCompile(`<id>([^<]+)</id>`)

func match(t *testing.T, body string) string {
	t.Helper()
	m := idPattern.FindStringSubmatch(body)
	if m == nil {
		t.Fatal(body)
	}
	return m[1]
}

func TestSOAPDeployFlow(t *testing.T) {
	f := newReadFixture(t)
	payload := `<sf:zipFile>` + base64.StdEncoding.EncodeToString(objectArchive(t)) + `</sf:zipFile><sf:DeployOptions><sf:rollbackOnError>true</sf:rollbackOnError><sf:singlePackage>true</sf:singlePackage></sf:DeployOptions>`
	code, body := f.soap("65.0", f.token, "deploy", payload)
	if code != 200 || !strings.Contains(body, "<state>Queued</state>") || !strings.Contains(body, "<deployResponse") {
		t.Fatal(code, body)
	}
	id := match(t, body)
	if !strings.HasPrefix(id, "0Af") {
		t.Fatal(id)
	}
	status := func() string {
		_, b := f.soap("65.0", f.token, "checkDeployStatus", `<sf:asyncProcessId>`+id+`</sf:asyncProcessId><sf:includeDetails>true</sf:includeDetails>`)
		return b
	}
	if b := status(); !strings.Contains(b, "<done>false</done>") || !strings.Contains(b, "<status>Pending</status>") {
		t.Fatal(b)
	}
	f.work()
	b := status()
	for _, want := range []string{"<done>true</done>", "<status>Succeeded</status>", "<success>true</success>", "<rollbackOnError>true</rollbackOnError>", "<componentType>CustomField</componentType>", "objects/Compat_P35_Obj__c.object"} {
		if !strings.Contains(b, want) {
			t.Fatal("missing", want, b)
		}
	}
	if _, plain := f.soap("65.0", f.token, "checkDeployStatus", `<sf:asyncProcessId>`+id+`</sf:asyncProcessId><sf:includeDetails>false</sf:includeDetails>`); strings.Contains(plain, "<details>") {
		t.Fatal(plain)
	}
}

func TestSOAPRetrieveFlow(t *testing.T) {
	f := newReadFixture(t)
	f.soap("65.0", f.token, "deploy", `<sf:zipFile>`+base64.StdEncoding.EncodeToString(objectArchive(t))+`</sf:zipFile>`)
	f.work()
	_, body := f.soap("65.0", f.token, "retrieve", `<sf:request><sf:apiVersion>65.0</sf:apiVersion><sf:singlePackage>true</sf:singlePackage><sf:unpackaged><sf:types><sf:members>Compat_P35_Obj__c</sf:members><sf:name>CustomObject</sf:name></sf:types><sf:version>65.0</sf:version></sf:unpackaged></sf:request>`)
	id := match(t, body)
	if !strings.HasPrefix(id, "09S") {
		t.Fatal(id)
	}
	f.work()
	_, body = f.soap("65.0", f.token, "checkRetrieveStatus", `<sf:asyncProcessId>`+id+`</sf:asyncProcessId>`)
	m := regexp.MustCompile(`<zipFile>([^<]+)</zipFile>`).FindStringSubmatch(body)
	if m == nil || !strings.Contains(body, "<status>Succeeded</status>") {
		t.Fatal(body)
	}
	raw, e := base64.StdEncoding.DecodeString(m[1])
	if e != nil {
		t.Fatal(e)
	}
	z, e := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if e != nil {
		t.Fatal(e)
	}
	names := map[string]bool{}
	for _, file := range z.File {
		names[file.Name] = true
	}
	if !names["unpackaged/package.xml"] || !names["unpackaged/objects/Compat_P35_Obj__c.object"] {
		t.Fatal(names)
	}
	_, body = f.soap("65.0", f.token, "describeMetadata", `<sf:asOfVersion>65.0</sf:asOfVersion>`)
	if !strings.Contains(body, "<xmlName>CustomObject</xmlName>") {
		t.Fatal(body)
	}
	_, body = f.soap("65.0", f.token, "listMetadata", `<sf:queries><sf:type>CustomObject</sf:type></sf:queries>`)
	if !strings.Contains(body, "<fullName>Compat_P35_Obj__c</fullName>") {
		t.Fatal(body)
	}
}

func TestSOAPFaults(t *testing.T) {
	f := newReadFixture(t)
	other := newReadFixture(t)
	_, body := other.soap("65.0", other.token, "deploy", `<sf:zipFile>`+base64.StdEncoding.EncodeToString(objectArchive(t))+`</sf:zipFile>`)
	foreign := match(t, body)
	expired := newReadFixture(t)
	expired.s.pool.Exec(context.Background(), "UPDATE oauth_access_tokens SET expires_at=$1 WHERE token_hash=$2", time.Now().Add(-time.Hour), digest(expired.token))
	member := newReadFixture(t)
	member.profile("Standard User")
	status := func(id string) string { return `<sf:asyncProcessId>` + id + `</sf:asyncProcessId>` }
	for _, c := range []struct {
		name, version, session, op, payload, code, msg string
	}{
		{"no session", "65.0", "", "describeMetadata", "", "sf:INVALID_SESSION_ID", "Invalid Session ID found in SessionHeader: Illegal Session"},
		{"bad session", "65.0", "nope", "describeMetadata", "", "sf:INVALID_SESSION_ID", "Invalid Session ID found in SessionHeader: Illegal Session"},
		{"expired session", "65.0", expired.token, "describeMetadata", "", "sf:INVALID_SESSION_ID", "Invalid Session ID found in SessionHeader: Illegal Session"},
		{"version", "64.0", f.token, "describeMetadata", "", "sf:UNSUPPORTED_API_VERSION", "Unsupported API version: 64.0"},
		{"unknown operation", "65.0", f.token, "cancelDeploy", status("x"), "sf:UNKNOWN_EXCEPTION", "Operation cancelDeploy is not supported by SalesCompel"},
		{"non-admin", "65.0", member.token, "describeMetadata", "", "sf:INSUFFICIENT_ACCESS", "Insufficient access to the Metadata API"},
		{"foreign deploy id", "65.0", f.token, "checkDeployStatus", status(foreign), "sf:INVALID_ID_FIELD", "Invalid id: " + foreign},
		{"unknown retrieve id", "65.0", f.token, "checkRetrieveStatus", status("09S000000000000AAA"), "sf:INVALID_ID_FIELD", "Invalid id: 09S000000000000AAA"},
		{"bad zip encoding", "65.0", f.token, "deploy", `<sf:zipFile>%%%</sf:zipFile>`, "sf:INVALID_XML", "Malformed request"},
	} {
		code, body := f.soap(c.version, c.session, c.op, c.payload)
		if code != 500 || !strings.Contains(body, "<faultcode>"+c.code+"</faultcode>") || !strings.Contains(body, "<faultstring>"+c.msg+"</faultstring>") {
			t.Fatal(c.name, code, body)
		}
	}
	// Without a session header the request is refused before it is parsed.
	if code, out := f.soapRaw(strings.NewReader("<not-soap/>")); code != 500 || !strings.Contains(out, "sf:INVALID_SESSION_ID") {
		t.Fatal(code, out)
	}
	// An authenticated request that is not a SOAP envelope is malformed.
	if code, out := f.soapRaw(strings.NewReader(sessionHeader(f.token) + `</wrong>`)); code != 500 || !strings.Contains(out, "sf:INVALID_XML") {
		t.Fatal(code, out)
	}
}

func (f readFixture) soapRaw(body io.Reader) (int, string) {
	f.t.Helper()
	r := httptest.NewRequest("POST", "/services/Soap/m/65.0", body)
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

const soapHead = `<soapenv:Envelope xmlns:soapenv="http://schemas.xmlsoap.org/soap/envelope/" xmlns:sf="` + mdNS + `">`

func sessionHeader(session string) string {
	return soapHead + `<soapenv:Header><sf:SessionHeader><sf:sessionId>` + session + `</sf:sessionId></sf:SessionHeader></soapenv:Header>`
}

// An authenticated request over the cap is refused as malformed.
func TestSOAPBodyCapBeforeParsing(t *testing.T) {
	f := newReadFixture(t)
	body := io.MultiReader(strings.NewReader(sessionHeader(f.token)+`<soapenv:Body><sf:deploy><sf:zipFile>`), io.LimitReader(zeros{}, soapBodyLimit()+1024))
	if code, out := f.soapRaw(body); code != 500 || !strings.Contains(out, "sf:INVALID_XML") {
		t.Fatal(code, len(out))
	}
}

// counting reports how many bytes the server consumed.
type counting struct {
	r io.Reader
	n int
}

func (c *counting) Read(p []byte) (int, error) { n, err := c.r.Read(p); c.n += n; return n, err }

func TestSOAPAuthenticatesBeforeReadingTheBody(t *testing.T) {
	f := newReadFixture(t)
	for _, c := range []struct{ name, head string }{
		{"bad session", sessionHeader("nope") + `<soapenv:Body><sf:deploy><sf:zipFile>`},
		{"no header", soapHead + `<soapenv:Body><sf:deploy><sf:zipFile>`},
		{"header past the prefix", soapHead + `<!--` + strings.Repeat("x", 70*1024) + `-->` + sessionHeader(f.token)[len(soapHead):]},
		{"not xml", "<<<<"},
	} {
		in := &counting{r: io.MultiReader(strings.NewReader(c.head), io.LimitReader(zeros{}, soapBodyLimit()))}
		code, out := f.soapRaw(in)
		if code != 500 || !strings.Contains(out, "sf:INVALID_SESSION_ID") {
			t.Fatal(c.name, code, out)
		}
		if in.n > soapPrefixLimit+4096 {
			t.Fatal(c.name, "read", in.n, "bytes before authenticating")
		}
	}
	if n := f.jobCount(); n != 0 {
		t.Fatal("jobs written", n)
	}
}

func TestSOAPSessionScan(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{sessionHeader("abc") + `<soapenv:Body/></soapenv:Envelope>`, "abc"},
		{soapHead + `<soapenv:Header><sf:CallOptions><sf:client>x</sf:client></sf:CallOptions><sf:SessionHeader><sf:sessionId> tok </sf:sessionId></sf:SessionHeader></soapenv:Header>`, "tok"},
		{soapHead + `<soapenv:Body><sf:SessionHeader><sf:sessionId>late</sf:sessionId></sf:SessionHeader>`, ""},
		{soapHead + `<soapenv:Header><sf:sessionId>loose</sf:sessionId></soapenv:Header>`, ""},
		{"", ""},
		{sessionHeader(strings.Repeat("a", 5000)), ""},
	} {
		if got := soapSession([]byte(c.in)); got != c.want {
			t.Errorf("%.60q: got %q want %q", c.in, got, c.want)
		}
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func (f readFixture) multipart(token, part string, withFile bool) (int, map[string]any) {
	f.t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="`+part+`"`)
	h.Set("Content-Type", "application/json")
	p, _ := w.CreatePart(h)
	p.Write([]byte(`{"deployOptions":{"rollbackOnError":true,"checkOnly":true,"singlePackage":true}}`))
	if withFile {
		h = textproto.MIMEHeader{}
		h.Set("Content-Disposition", `form-data; name="file"; filename="package.zip"`)
		h.Set("Content-Type", "application/zip")
		p, _ = w.CreatePart(h)
		p.Write(objectArchive(f.t))
	}
	w.Close()
	r := httptest.NewRequest("POST", apiBase+"metadata/deployRequest", &b)
	r.Header.Set("Content-Type", w.FormDataContentType())
	r.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, r)
	return rec.Code, decodeJSON(f.t, rec.Body.Bytes())
}

func TestRESTDeploy(t *testing.T) {
	f := newReadFixture(t)
	for _, part := range []string{"entity_content", "json"} {
		code, body := f.multipart(f.token, part, true)
		if code != 201 || !strings.HasPrefix(body["id"].(string), "0Af") || body["validatedDeployRequestId"] != nil {
			t.Fatal(part, code, body)
		}
		if o := body["deployOptions"].(map[string]any); o["checkOnly"] != true {
			t.Fatal(o)
		}
		if r := body["deployResult"].(map[string]any); r["status"] != "Pending" || r["done"] != false {
			t.Fatal(r)
		}
	}
	code, body := f.multipart(f.token, "entity_content", true)
	id := body["id"].(string)
	f.work()
	code, got := f.do("GET", "metadata/deployRequest/"+id+"?includeDetails=true", "", false)
	whole, _ := got.(map[string]any)
	result, _ := whole["deployResult"].(map[string]any)
	if code != 200 || result["status"] != "Succeeded" || result["canceledBy"] != nil || result["errorMessage"] != nil || whole["deployOptions"] != nil {
		t.Fatal(code, got)
	}
	if _, ok := result["details"].(map[string]any)["retrieveResult"]; !ok {
		t.Fatal(result["details"])
	}
	if code, _ = f.do("GET", "metadata/deployRequest/0Af000000000000AAA", "", false); code != 404 {
		t.Fatal(code)
	}
	other := newReadFixture(t)
	if code, _ = other.do("GET", "metadata/deployRequest/"+id, "", false); code != 404 {
		t.Fatal("foreign job", code)
	}
	if code, _ = f.multipart(f.token, "entity_content", false); code != 400 {
		t.Fatal("missing file", code)
	}
	member := newReadFixture(t)
	member.profile("Standard User")
	if code, body := member.multipart(member.token, "entity_content", true); code != 403 {
		t.Fatal(code, body)
	}
	if code, _ = member.do("GET", "metadata/deployRequest/"+id, "", false); code != 403 {
		t.Fatal(code)
	}
}

func TestSourceMemberDescribe404(t *testing.T) {
	f := newReadFixture(t)
	code, body := f.do("GET", "tooling/sobjects/SourceMember/describe", "", false)
	e, _ := body.([]any)
	if code != http.StatusNotFound || len(e) != 1 || e[0].(map[string]any)["errorCode"] != "NOT_FOUND" {
		t.Fatal(code, body)
	}
	// The CLI skips source tracking silently only on the org's exact text;
	// any other message fails `sf project retrieve start` with NOT_FOUND.
	if msg := e[0].(map[string]any)["message"]; msg != "The requested resource does not exist" {
		t.Fatal(msg)
	}
}

func decodeJSON(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if len(raw) > 0 && raw[0] == '{' {
		if e := json.Unmarshal(raw, &out); e != nil {
			t.Fatal(e)
		}
	}
	return out
}

func (f readFixture) jobCount() int {
	f.t.Helper()
	var n int
	if e := f.s.pool.QueryRow(context.Background(), "SELECT count(*) FROM sc_setup.metadata_jobs WHERE tenant_id=$1", f.tenant).Scan(&n); e != nil {
		f.t.Fatal(e)
	}
	return n
}

func TestSOAPJsforceDeployShape(t *testing.T) {
	f := newReadFixture(t)
	payload := `<sf:ZipFile>` + base64.StdEncoding.EncodeToString(objectArchive(t)) + `</sf:ZipFile><sf:DeployOptions><sf:singlePackage>true</sf:singlePackage><sf:checkOnly>true</sf:checkOnly></sf:DeployOptions>`
	code, body := f.soap("65.0", f.token, "deploy", payload)
	if code != 200 || !strings.Contains(body, "<state>Queued</state>") {
		t.Fatal(code, body)
	}
	var opts string
	var size int
	if e := f.s.pool.QueryRow(context.Background(), "SELECT options::text, length(zip) FROM sc_setup.metadata_jobs WHERE tenant_id=$1", f.tenant).Scan(&opts, &size); e != nil || size == 0 || !strings.Contains(opts, `"CheckOnly": true`) && !strings.Contains(opts, `"checkOnly": true`) {
		t.Fatal(e, opts)
	}
}

func TestSOAPDeployRefusesMissingZip(t *testing.T) {
	f := newReadFixture(t)
	for _, payload := range []string{``, `<sf:zipFile></sf:zipFile>`, `<sf:ZipFile>  </sf:ZipFile>`} {
		code, body := f.soap("65.0", f.token, "deploy", payload)
		if code != 500 || !strings.Contains(body, "<faultcode>sf:INVALID_XML</faultcode>") {
			t.Fatal(payload, code, body)
		}
	}
	if n := f.jobCount(); n != 0 {
		t.Fatal("jobs written", n)
	}
}

func TestSOAPDeployBadSessionWritesNoJob(t *testing.T) {
	f := newReadFixture(t)
	payload := `<sf:zipFile>` + base64.StdEncoding.EncodeToString(objectArchive(t)) + `</sf:zipFile>`
	for _, session := range []string{"", "nope"} {
		if code, body := f.soap("65.0", session, "deploy", payload); code != 500 || !strings.Contains(body, "sf:INVALID_SESSION_ID") {
			t.Fatal(code, body)
		}
	}
	if n := f.jobCount(); n != 0 {
		t.Fatal("jobs written", n)
	}
}

func TestSOAPRetrieveIncludeZipFalse(t *testing.T) {
	f := newReadFixture(t)
	f.soap("65.0", f.token, "deploy", `<sf:zipFile>`+base64.StdEncoding.EncodeToString(objectArchive(t))+`</sf:zipFile>`)
	f.work()
	_, body := f.soap("65.0", f.token, "retrieve", `<sf:retrieveRequest><sf:apiVersion>65.0</sf:apiVersion><sf:unpackaged><sf:types><sf:members>Compat_P35_Obj__c</sf:members><sf:name>CustomObject</sf:name></sf:types><sf:version>65.0</sf:version></sf:unpackaged></sf:retrieveRequest>`)
	id := match(t, body)
	f.work()
	_, body = f.soap("65.0", f.token, "checkRetrieveStatus", `<sf:asyncProcessId>`+id+`</sf:asyncProcessId><sf:includeZip>false</sf:includeZip>`)
	if !strings.Contains(body, "<status>Succeeded</status>") || strings.Contains(body, "<zipFile>") && !strings.Contains(body, "<zipFile/>") && !strings.Contains(body, "<zipFile></zipFile>") {
		t.Fatal(body)
	}
	_, body = f.soap("65.0", f.token, "checkRetrieveStatus", `<sf:asyncProcessId>`+id+`</sf:asyncProcessId>`)
	if !regexp.MustCompile(`<zipFile>[^<]+</zipFile>`).MatchString(body) {
		t.Fatal("default must include zip", body)
	}
}

func TestRESTDeployOverTheLimitIs413(t *testing.T) {
	f := newReadFixture(t)
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	p, _ := w.CreateFormFile("file", "package.zip")
	p.Write(make([]byte, restBodyLimit()+1))
	w.Close()
	r := httptest.NewRequest("POST", apiBase+"metadata/deployRequest", &b)
	r.Header.Set("Content-Type", w.FormDataContentType())
	r.Header.Set("Authorization", "Bearer "+f.token)
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, r)
	if rec.Code != 413 || !strings.Contains(rec.Body.String(), "REQUEST_ENTITY_TOO_LARGE") {
		t.Fatal(rec.Code, rec.Body.String())
	}
	if n := f.jobCount(); n != 0 {
		t.Fatal("jobs written", n)
	}
}
