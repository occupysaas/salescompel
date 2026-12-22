package platform

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"salescompel/internal/bulk"
)

// v1JobRow builds a 1.0 parent row as the service stores it.
func v1JobRow(id string, state bulk.State, opts string) bulk.Job {
	return bulk.Job{ID: id, Kind: bulk.KindIngest, Object: "Account", Operation: "insert", ContentType: "CSV",
		APIVersion: "65.0", State: state, CreatedByID: "005000000000001AAA",
		CreatedDate:    time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC),
		SystemModstamp: time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC),
		Options:        json.RawMessage(opts)}
}

func TestV1JobAggregates(t *testing.T) {
	parent := v1JobRow("750000000000001AAA", bulk.StateOpen, `{"api":"1.0","role":"job","concurrencyMode":"Parallel"}`)
	b1 := v1JobRow("751000000000001AAA", bulk.StateJobComplete, `{"api":"1.0","role":"batch","parent":"750000000000001AAA","seq":1}`)
	b1.RecordsProcessed, b1.RecordsFailed, b1.TotalProcessingMS = 3, 1, 10
	b2 := v1JobRow("751000000000002AAA", bulk.StateInProgress, `{"api":"1.0","role":"batch","parent":"750000000000001AAA","seq":2}`)
	b2.RecordsProcessed = 2
	b3 := v1JobRow("751000000000003AAA", bulk.StateFailed, `{"api":"1.0","role":"batch","parent":"750000000000001AAA","seq":3}`)
	v := bulk.V1Job{Job: parent, Batches: []bulk.Job{b1, b2, b3}}
	if got := v.State(); got != "Open" {
		t.Fatalf("state %q", got)
	}
	q, ip, done, failed, total := v.Counts()
	if q != 0 || ip != 1 || done != 1 || failed != 1 || total != 3 {
		t.Fatalf("counts %d %d %d %d %d", q, ip, done, failed, total)
	}
	if p, f := v.Records(); p != 5 || f != 1 {
		t.Fatalf("records %d %d", p, f)
	}
	x := v1JobXML(v)
	if x.State != "Open" || x.NumberBatchesTotal != 3 || x.NumberRecordsProcessed != 5 || x.APIVersion != "65.0" {
		t.Fatalf("job info %+v", x)
	}
	m := v1JobJSON(v)
	if m["state"] != "Open" || m["numberBatchesFailed"] != 1 {
		t.Fatalf("job json %v", m)
	}
	if _, ok := m["apiVersion"].(json.Number); !ok {
		t.Fatalf("apiVersion %T", m["apiVersion"])
	}

	parent2 := v1JobRow("750000000000002AAA", bulk.StateJobComplete, `{"api":"1.0","role":"job","concurrencyMode":"Serial"}`)
	if got := (bulk.V1Job{Job: parent2}).State(); got != "Closed" {
		t.Fatalf("closed state %q", got)
	}
	parent3 := v1JobRow("750000000000003AAA", bulk.StateOpen, `{"api":"1.0","role":"job","closed":true}`)
	if got := (bulk.V1Job{Job: parent3}).State(); got != "Closed" {
		t.Fatalf("closed flag state %q", got)
	}
}

func TestV1BatchState(t *testing.T) {
	held := v1JobRow("751000000000001AAA", bulk.StateUploadComplete, `{"api":"1.0","role":"batch","hold":true}`)
	if got := bulk.V1BatchStateOf(held); got != bulk.V1Queued {
		t.Fatalf("held %q", got)
	}
	claimed := held
	claimed.Options = json.RawMessage(`{"api":"1.0","role":"batch"}`)
	claimed.ClaimedBy = "w"
	if got := bulk.V1BatchStateOf(claimed); got != bulk.V1InProgress {
		t.Fatalf("claimed %q", got)
	}
	aborted := claimed
	aborted.State = bulk.StateAborted
	if got := bulk.V1BatchStateOf(aborted); got != bulk.V1NotProcessed {
		t.Fatalf("aborted %q", got)
	}
	x := v1BatchXML(aborted)
	if x.State != "Not Processed" || x.JobID != "" {
		t.Fatalf("batch info %+v", x)
	}
}

func TestV1SplitError(t *testing.T) {
	code, msg := v1SplitError("REQUIRED_FIELD_MISSING:Required fields are missing: [Name]:Name --")
	if code != "REQUIRED_FIELD_MISSING" || !strings.HasPrefix(msg, "Required fields are missing") {
		t.Fatalf("%q %q", code, msg)
	}
	if code, msg := v1SplitError("plain"); code != "" || msg != "plain" {
		t.Fatalf("%q %q", code, msg)
	}
}

func TestV1CSVToXMLAndJSON(t *testing.T) {
	in := "\"Id\",\"Name\",\"Owner.Name\"\n\"0015g00000Ab..EAA\",\"A & B\",\"O\"\n"
	var x bytes.Buffer
	if e := v1CSVToXML(&x, strings.NewReader(in)); e != nil {
		t.Fatal(e)
	}
	want := `<sObjects xmlns="http://www.force.com/2009/06/asyncapi/dataload"><sObject><Id>0015g00000Ab..EAA</Id><Name>A &amp; B</Name><Owner.Name>O</Owner.Name></sObject></sObjects>`
	if !strings.Contains(x.String(), want) {
		t.Fatalf("xml %s", x.String())
	}
	var j bytes.Buffer
	if e := v1CSVToJSON(&j, strings.NewReader(in)); e != nil {
		t.Fatal(e)
	}
	var rows []map[string]string
	if e := json.Unmarshal(j.Bytes(), &rows); e != nil {
		t.Fatal(e)
	}
	if len(rows) != 1 || rows[0]["Name"] != "A & B" || rows[0]["Owner.Name"] != "O" {
		t.Fatalf("json %s", j.String())
	}
}

func TestV1BatchBodyLimit(t *testing.T) {
	atLimit := strings.Repeat("a", bulk.V1MaxBatchBytes)
	if body, e := readV1BatchBody(strings.NewReader(atLimit)); e != nil || len(body) != bulk.V1MaxBatchBytes {
		t.Fatalf("at the limit: %d %v", len(body), e)
	}
	_, e := readV1BatchBody(strings.NewReader(atLimit + "a"))
	be, ok := e.(*bulk.Error)
	if !ok || be.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("over the limit: %v", e)
	}
}

func TestV1FaultBody(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", bulk1Prefix+"65.0/job/750000000000001AAA", nil)
	writeV1Fault(w, r, 404, "InvalidJob", "The requested resource does not exist")
	body := w.Body.String()
	if !strings.Contains(body, "<exceptionCode>InvalidJob</exceptionCode>") || !strings.Contains(body, v1NS) {
		t.Fatalf("xml fault %s", body)
	}
	w = httptest.NewRecorder()
	r = httptest.NewRequest("POST", bulk1Prefix+"65.0/job", nil)
	r.Header.Set("Content-Type", "application/json")
	writeV1Fault(w, r, 400, "ClientInputError", "bad")
	if !strings.Contains(w.Body.String(), `"exceptionCode":"ClientInputError"`) {
		t.Fatalf("json fault %s", w.Body.String())
	}
}
