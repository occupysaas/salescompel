package extract

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"salescompel/internal/bundle"
)

func soapEnv(inner string) string {
	return `<?xml version="1.0" encoding="UTF-8"?><soapenv:Envelope xmlns:soapenv="http://schemas.xmlsoap.org/soap/envelope/" xmlns="http://soap.sforce.com/2006/04/metadata"><soapenv:Body>` +
		inner + `</soapenv:Body></soapenv:Envelope>`
}

func buildZip(t *testing.T, files map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		fw, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(fw, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func statusXML(done bool, status, zipB64, extra string) string {
	d := "false"
	if done {
		d = "true"
	}
	return soapEnv(`<checkRetrieveStatusResponse><result><done>` + d + `</done>` + extra +
		`<status>` + status + `</status><zipFile>` + zipB64 + `</zipFile></result></checkRetrieveStatusResponse>`)
}

// soapFake answers the Metadata API calls. statuses are served in order
// (the last repeats); retrieves holds every retrieve request body.
type soapFake struct {
	mu        sync.Mutex
	statuses  []string
	statusN   int
	retrieves []string
	// onRetrieve, when set, picks the statuses for the next retrieve.
	onRetrieve func(body string) []string
	namespace  string
	// listFault makes listMetadata for this type fail with a SOAP fault.
	listFault string
	// describeFault makes describeMetadata fail with this SOAP fault code.
	describeFault string
	// descExtra is added to the describeMetadata result.
	descExtra string
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func newSOAPFake(t *testing.T, f *fake) *soapFake {
	s := &soapFake{}
	desc := readFixture(t, "describe-metadata.xml")
	list := readFixture(t, "list-metadata-customobject.xml")
	f.handle("POST /services/Soap/m/65.0", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body := string(b)
		s.mu.Lock()
		defer s.mu.Unlock()
		switch {
		case strings.Contains(body, "<describeMetadata>"):
			if s.describeFault != "" {
				w.WriteHeader(http.StatusInternalServerError)
				io.WriteString(w, soapEnv(`<soapenv:Fault><faultcode>sf:`+s.describeFault+`</faultcode><faultstring>x</faultstring></soapenv:Fault>`))
				return
			}
			d := bytes.Replace(desc, []byte("<organizationNamespace>"), []byte(s.descExtra+"<organizationNamespace>"), 1)
			w.Write(bytes.Replace(d, []byte("<organizationNamespace></organizationNamespace>"),
				[]byte("<organizationNamespace>"+s.namespace+"</organizationNamespace>"), 1))
		case strings.Contains(body, "<listMetadata>"):
			switch {
			case s.listFault != "" && strings.Contains(body, "<type>"+s.listFault+"</type>"):
				w.WriteHeader(http.StatusInternalServerError)
				io.WriteString(w, soapEnv(`<soapenv:Fault><faultcode>sf:INSUFFICIENT_ACCESS</faultcode><faultstring>x</faultstring></soapenv:Fault>`))
			case strings.Contains(body, "<type>CustomObject</type>"):
				w.Write(list)
			case strings.Contains(body, "<type>ReportFolder</type>"):
				io.WriteString(w, soapEnv(`<listMetadataResponse><result><fullName>F</fullName></result></listMetadataResponse>`))
			case strings.Contains(body, "<type>Report</type>"):
				io.WriteString(w, soapEnv(`<listMetadataResponse><result><fullName>F/R1</fullName></result></listMetadataResponse>`))
			case strings.Contains(body, "<type>EmailFolder</type>"):
				io.WriteString(w, soapEnv(`<listMetadataResponse><result><fullName>E1</fullName></result><result><fullName>E2</fullName></result></listMetadataResponse>`))
			case strings.Contains(body, "<type>EmailTemplateFolder</type>"):
				io.WriteString(w, soapEnv(`<listMetadataResponse><result><fullName>E2</fullName></result><result><fullName>E3</fullName></result></listMetadataResponse>`))
			default:
				io.WriteString(w, soapEnv(`<listMetadataResponse></listMetadataResponse>`))
			}
		case strings.Contains(body, "<retrieve>"):
			s.retrieves = append(s.retrieves, body)
			if s.onRetrieve != nil {
				s.statuses, s.statusN = s.onRetrieve(body), 0
			}
			io.WriteString(w, soapEnv(`<retrieveResponse><result><done>false</done><id>09S000000000001AAA</id></result></retrieveResponse>`))
		case strings.Contains(body, "<checkRetrieveStatus>"):
			i := s.statusN
			if i >= len(s.statuses) {
				i = len(s.statuses) - 1
			}
			s.statusN++
			io.WriteString(w, s.statuses[i])
		}
	})
	return s
}

func newMetaWriter(t *testing.T) (*bundle.Writer, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "b")
	w, err := bundle.NewWriter(dir, bundle.ManifestSource{Kind: "salesforce", APIVersion: "65.0"}, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	return w, dir
}

const generous = 30 * time.Second

func TestRetrieveRequest(t *testing.T) {
	f := newFake(t)
	s := newSOAPFake(t, f)
	s.statuses = []string{statusXML(true, "Succeeded", buildZip(t, nil), "")}
	w, _ := newMetaWriter(t)
	if _, err := ExtractMetadata(context.Background(), mustClient(t, f, "t"), w, "65.0", 0, generous); err != nil {
		t.Fatal(err)
	}
	if len(s.retrieves) != 1 {
		t.Fatalf("retrieves = %d", len(s.retrieves))
	}
	req := s.retrieves[0]
	for _, want := range []string{
		`<apiVersion>65.0</apiVersion>`, `<singlePackage>true</singlePackage>`,
		`<members>*</members><name>ApexClass</name>`,
		`<members>Account</members>`, `<members>Custom__c</members>`,
		`<members>F/R1</members><name>Report</name>`,
		`<members>F</members><name>ReportFolder</name>`,
		`<members>E1</members><members>E2</members><name>EmailFolder</name>`,
		`<members>E2</members><members>E3</members><name>EmailTemplateFolder</name>`,
		`<members>E1</members>`,
	} {
		if !strings.Contains(req, want) {
			t.Errorf("request lacks %s\n%s", want, req)
		}
	}
	if strings.Contains(req, "<members>*</members><name>Report</name>") {
		t.Error("in-folder type got *")
	}
}

func TestPollUntilDone(t *testing.T) {
	f := newFake(t)
	s := newSOAPFake(t, f)
	s.statuses = []string{statusXML(false, "InProgress", "", ""), statusXML(false, "InProgress", "", ""),
		statusXML(true, "Succeeded", buildZip(t, nil), "")}
	w, _ := newMetaWriter(t)
	if _, err := ExtractMetadata(context.Background(), mustClient(t, f, "t"), w, "65.0", 0, generous); err != nil {
		t.Fatal(err)
	}
	if s.statusN != 3 {
		t.Fatalf("status calls = %d", s.statusN)
	}
}

func TestDeadline(t *testing.T) {
	f := newFake(t)
	s := newSOAPFake(t, f)
	s.statuses = []string{statusXML(false, "InProgress", "", "")}
	w, _ := newMetaWriter(t)
	_, err := ExtractMetadata(context.Background(), mustClient(t, f, "t"), w, "65.0", 0, 0)
	if err == nil || !strings.Contains(err.Error(), "retrieve") {
		t.Fatalf("err = %v", err)
	}
}

func TestUnzipStripsUnpackaged(t *testing.T) {
	f := newFake(t)
	s := newSOAPFake(t, f)
	s.statuses = []string{statusXML(true, "Succeeded", buildZip(t, map[string]string{
		"unpackaged/classes/A.cls": "class A {}", "unpackaged/package.xml": "zip package",
		"unpackaged/objects/": ""}), `<fileProperties><fileName>unpackaged/classes/A.cls</fileName><fullName>A</fullName><type>ApexClass</type></fileProperties>`)}
	w, dir := newMetaWriter(t)
	res, err := ExtractMetadata(context.Background(), mustClient(t, f, "t"), w, "65.0", 0, generous)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "metadata/classes/A.cls")); err != nil || string(b) != "class A {}" {
		t.Fatalf("A.cls: %v %q", err, b)
	}
	pk, _ := os.ReadFile(filepath.Join(dir, "metadata/package.xml"))
	if strings.Contains(string(pk), "zip package") || !strings.Contains(string(pk), "<members>A</members>") ||
		!strings.Contains(string(pk), "<name>ApexClass</name>") || !strings.Contains(string(pk), "<version>65.0</version>") {
		t.Errorf("package.xml = %s", pk)
	}
	if res.Components != 1 {
		t.Errorf("components = %d", res.Components)
	}
}

func TestUnsafeZipPath(t *testing.T) {
	for _, bad := range []string{"../x", "unpackaged/../../x", "/abs/x", `unpackaged\x`} {
		f := newFake(t)
		s := newSOAPFake(t, f)
		s.statuses = []string{statusXML(true, "Succeeded", buildZip(t, map[string]string{
			"unpackaged/classes/A.cls": "a", bad: "x"}), "")}
		w, dir := newMetaWriter(t)
		_, err := ExtractMetadata(context.Background(), mustClient(t, f, "t"), w, "65.0", 0, generous)
		if err == nil || !strings.Contains(err.Error(), "unsafe") {
			t.Errorf("%q: err = %v", bad, err)
		}
		if _, err := os.Stat(filepath.Join(dir, "metadata/classes/A.cls")); err == nil {
			t.Errorf("%q: files written", bad)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "x")); err == nil {
			t.Errorf("%q: wrote outside", bad)
		}
	}
}

func TestLimitSplitsByType(t *testing.T) {
	f := newFake(t)
	s := newSOAPFake(t, f)
	limit := readFixture(t, "retrieve-limit-error.xml")
	first := true
	s.onRetrieve = func(body string) []string {
		if first {
			first = false
			return []string{string(limit)}
		}
		switch {
		case strings.Contains(body, "<name>ApexClass</name>"):
			return []string{statusXML(true, "Succeeded", buildZip(t, map[string]string{"unpackaged/classes/A.cls": "a"}),
				`<fileProperties><fileName>unpackaged/classes/A.cls</fileName><fullName>A</fullName><type>ApexClass</type></fileProperties>`)}
		case strings.Contains(body, "<name>Layout</name>"):
			return []string{statusXML(true, "Succeeded", buildZip(t, map[string]string{"unpackaged/layouts/L.layout": "l"}),
				`<fileProperties><fileName>unpackaged/layouts/L.layout</fileName><fullName>L</fullName><type>Layout</type></fileProperties>`)}
		}
		return []string{statusXML(true, "Succeeded", buildZip(t, nil), "")}
	}
	w, dir := newMetaWriter(t)
	res, err := ExtractMetadata(context.Background(), mustClient(t, f, "t"), w, "65.0", 0, generous)
	if err != nil {
		t.Fatal(err)
	}
	// One whole retrieve, then one per type (ten types in describe plus folder types).
	if len(s.retrieves) != 10 { // one whole, then nine types with members
		t.Fatalf("retrieves = %d", len(s.retrieves))
	}
	for _, p := range []string{"metadata/classes/A.cls", "metadata/layouts/L.layout", "metadata/package.xml"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Errorf("%s missing", p)
		}
	}
	pk, _ := os.ReadFile(filepath.Join(dir, "metadata/package.xml"))
	if !strings.Contains(string(pk), "<name>ApexClass</name>") || !strings.Contains(string(pk), "<name>Layout</name>") {
		t.Errorf("package.xml = %s", pk)
	}
	if res.Components != 2 {
		t.Errorf("components = %d", res.Components)
	}
}

func TestExtractRetrieveMessages(t *testing.T) {
	f := newFake(t)
	s := newSOAPFake(t, f)
	done := readFixture(t, "check-retrieve-done.xml")
	s.statuses = []string{string(done)}
	w, _ := newMetaWriter(t)
	res, err := ExtractMetadata(context.Background(), mustClient(t, f, "t"), w, "65.0", 0, generous)
	if err != nil {
		t.Fatal(err)
	}
	want := []bundle.InaccessibleEntry{
		{Area: "metadata", Reason: "You do not have the proper permissions to access QuickAction."},
		{Area: "metadata", Reason: "retrieve reported a problem"},
	}
	if len(res.Inaccessible) != 2 || res.Inaccessible[0] != want[0] || res.Inaccessible[1] != want[1] {
		t.Fatalf("inaccessible = %+v", res.Inaccessible)
	}
}

func TestNamespace(t *testing.T) {
	f := newFake(t)
	s := newSOAPFake(t, f)
	s.namespace = "acme"
	s.statuses = []string{statusXML(true, "Succeeded", buildZip(t, nil), "")}
	w, _ := newMetaWriter(t)
	res, err := ExtractMetadata(context.Background(), mustClient(t, f, "t"), w, "65.0", 0, generous)
	if err != nil {
		t.Fatal(err)
	}
	if res.Namespace != "acme" {
		t.Errorf("namespace = %q", res.Namespace)
	}
}

func TestRetrieveMessageTypes(t *testing.T) {
	f := newFake(t)
	s := newSOAPFake(t, f)
	s.statuses = []string{statusXML(true, "Succeeded", buildZip(t, nil),
		`<messages><fileName>unpackaged/classes/X.cls</fileName><problem>p1</problem></messages>`+
			`<messages><fileName>unpackaged/nothere/X.y</fileName><problem>p2</problem></messages>`+
			`<messages><fileName>unpackaged/package.xml</fileName><problem>p3</problem></messages>`)}
	w, _ := newMetaWriter(t)
	res, err := ExtractMetadata(context.Background(), mustClient(t, f, "t"), w, "65.0", 0, generous)
	if err != nil {
		t.Fatal(err)
	}
	want := []bundle.InaccessibleEntry{
		{Area: "metadata", Type: "ApexClass", Reason: "p1"},
		{Area: "metadata", Reason: "p2"},
		{Area: "metadata", Reason: "p3"},
	}
	if len(res.Inaccessible) != 3 {
		t.Fatalf("inaccessible = %+v", res.Inaccessible)
	}
	for i := range want {
		if res.Inaccessible[i] != want[i] {
			t.Errorf("entry %d = %+v", i, res.Inaccessible[i])
		}
	}
}

func TestZipSizeCap(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	hdr := &zip.FileHeader{Name: "unpackaged/classes/Big.cls", Method: zip.Store, UncompressedSize64: maxRetrieveBytes + 1}
	fw, err := zw.CreateRaw(hdr)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f := newFake(t)
	s := newSOAPFake(t, f)
	s.statuses = []string{statusXML(true, "Succeeded", base64.StdEncoding.EncodeToString(buf.Bytes()), "")}
	w, dir := newMetaWriter(t)
	_, err = ExtractMetadata(context.Background(), mustClient(t, f, "t"), w, "65.0", 0, generous)
	if err == nil || !strings.Contains(err.Error(), "size limit") {
		t.Fatalf("err = %v", err)
	}
	if ents, _ := os.ReadDir(filepath.Join(dir, "metadata")); len(ents) != 0 {
		t.Errorf("metadata not empty: %d entries", len(ents))
	}
}

func TestZipEntryOverDeclaredSize(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	fw, err := zw.CreateRaw(&zip.FileHeader{Name: "unpackaged/classes/A.cls", Method: zip.Store, UncompressedSize64: 1, CompressedSize64: 5, CRC32: 0})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f := newFake(t)
	s := newSOAPFake(t, f)
	s.statuses = []string{statusXML(true, "Succeeded", base64.StdEncoding.EncodeToString(buf.Bytes()), "")}
	w, _ := newMetaWriter(t)
	if _, err := ExtractMetadata(context.Background(), mustClient(t, f, "t"), w, "65.0", 0, generous); err == nil {
		t.Fatal("expected an error")
	}
}

func TestListFailureContinues(t *testing.T) {
	f := newFake(t)
	s := newSOAPFake(t, f)
	s.listFault = "CustomObject"
	s.statuses = []string{statusXML(true, "Succeeded", buildZip(t, nil), "")}
	w, _ := newMetaWriter(t)
	res, err := ExtractMetadata(context.Background(), mustClient(t, f, "t"), w, "65.0", 0, generous)
	if err != nil {
		t.Fatal(err)
	}
	want := bundle.InaccessibleEntry{Area: "metadata", Type: "CustomObject", Reason: "list failed: INSUFFICIENT_ACCESS"}
	if len(res.Inaccessible) != 1 || res.Inaccessible[0] != want {
		t.Fatalf("inaccessible = %+v", res.Inaccessible)
	}
	if len(s.retrieves) != 1 {
		t.Errorf("retrieves = %d", len(s.retrieves))
	}
}

func TestTypeStillOverLimit(t *testing.T) {
	f := newFake(t)
	s := newSOAPFake(t, f)
	limit := string(readFixture(t, "retrieve-limit-error.xml"))
	s.onRetrieve = func(body string) []string {
		if strings.Contains(body, "<name>Layout</name>") || strings.Count(body, "<types>") > 1 {
			return []string{limit}
		}
		return []string{statusXML(true, "Succeeded", buildZip(t, nil), "")}
	}
	w, _ := newMetaWriter(t)
	res, err := ExtractMetadata(context.Background(), mustClient(t, f, "t"), w, "65.0", 0, generous)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range res.Inaccessible {
		if e == (bundle.InaccessibleEntry{Area: "metadata", Type: "Layout", Reason: "too many files to retrieve"}) {
			found = true
		}
	}
	if !found {
		t.Fatalf("inaccessible = %+v", res.Inaccessible)
	}
}

func TestPackageXMLEscapesAndSkipsCaseVariant(t *testing.T) {
	f := newFake(t)
	s := newSOAPFake(t, f)
	s.statuses = []string{statusXML(true, "Succeeded", buildZip(t, map[string]string{
		"unpackaged/classes/A.cls": "a", "unpackaged/Package.XML": "zip package"}),
		`<fileProperties><fileName>unpackaged/classes/A.cls</fileName><fullName>A&amp;B</fullName><type>ApexClass</type></fileProperties>`)}
	w, dir := newMetaWriter(t)
	if _, err := ExtractMetadata(context.Background(), mustClient(t, f, "t"), w, "65.0", 0, generous); err != nil {
		t.Fatal(err)
	}
	pk, _ := os.ReadFile(filepath.Join(dir, "metadata/package.xml"))
	if !strings.Contains(string(pk), "<members>A&amp;B</members>") || strings.Contains(string(pk), "zip package") {
		t.Errorf("package.xml = %s", pk)
	}
}
