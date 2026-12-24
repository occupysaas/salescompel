package platform

import (
	"encoding/json"
	"encoding/xml"
	"net/http"
	"strings"
	"time"

	"salescompel/internal/bulk"
)

// Bulk API 1.0 wire types and renderers (Plan 91). The shapes are the public
// Bulk API Developer Guide's JobInfo, BatchInfo and result samples; see
// docs/compat/plan-91-bulk-api-1.md.

const v1NS = "http://www.force.com/2009/06/asyncapi/dataload"

// v1XMLTime is the guide's XML date shape.
const v1XMLTime = "2006-01-02T15:04:05.000Z"

// v1JSONTime is the guide's JSON date shape.
const v1JSONTime = "2006-01-02T15:04:05.000-0700"

func v1XMLDate(t time.Time) string  { return t.UTC().Format(v1XMLTime) }
func v1JSONDate(t time.Time) string { return t.UTC().Format(v1JSONTime) }

// JobInfo XML, in the guide's element order.
type v1JobInfoXML struct {
	XMLName                 xml.Name `xml:"jobInfo"`
	XMLNS                   string   `xml:"xmlns,attr"`
	ID                      string   `xml:"id"`
	Operation               string   `xml:"operation"`
	Object                  string   `xml:"object"`
	AssignmentRuleID        string   `xml:"assignmentRuleId,omitempty"`
	CreatedByID             string   `xml:"createdById"`
	CreatedDate             string   `xml:"createdDate"`
	SystemModstamp          string   `xml:"systemModstamp"`
	State                   string   `xml:"state"`
	ConcurrencyMode         string   `xml:"concurrencyMode"`
	ContentType             string   `xml:"contentType"`
	ExternalIDFieldName     string   `xml:"externalIdFieldName,omitempty"`
	NumberBatchesQueued     int      `xml:"numberBatchesQueued"`
	NumberBatchesInProgress int      `xml:"numberBatchesInProgress"`
	NumberBatchesCompleted  int      `xml:"numberBatchesCompleted"`
	NumberBatchesFailed     int      `xml:"numberBatchesFailed"`
	NumberBatchesTotal      int      `xml:"numberBatchesTotal"`
	NumberRecordsProcessed  int      `xml:"numberRecordsProcessed"`
	NumberRetries           int      `xml:"numberRetries"`
	APIVersion              string   `xml:"apiVersion"`
	NumberRecordsFailed     int      `xml:"numberRecordsFailed"`
	TotalProcessingTime     int64    `xml:"totalProcessingTime"`
	APIActiveProcessingTime int64    `xml:"apiActiveProcessingTime"`
	ApexProcessingTime      int64    `xml:"apexProcessingTime"`
}

// BatchInfo XML, in the guide's element order.
type v1BatchInfoXML struct {
	XMLName                 xml.Name `xml:"batchInfo"`
	XMLNS                   string   `xml:"xmlns,attr,omitempty"`
	ID                      string   `xml:"id"`
	JobID                   string   `xml:"jobId"`
	State                   string   `xml:"state"`
	StateMessage            string   `xml:"stateMessage,omitempty"`
	CreatedDate             string   `xml:"createdDate"`
	SystemModstamp          string   `xml:"systemModstamp"`
	NumberRecordsProcessed  int      `xml:"numberRecordsProcessed"`
	NumberRecordsFailed     int      `xml:"numberRecordsFailed"`
	TotalProcessingTime     int64    `xml:"totalProcessingTime"`
	APIActiveProcessingTime int64    `xml:"apiActiveProcessingTime"`
	ApexProcessingTime      int64    `xml:"apexProcessingTime"`
}

type v1BatchInfoListXML struct {
	XMLName xml.Name         `xml:"batchInfoList"`
	XMLNS   string           `xml:"xmlns,attr"`
	Items   []v1BatchInfoXML `xml:"batchInfo"`
}

// v1ErrorXML is the 1.0 fault body (the guide lists the codes; the element
// names are what the SOAP-based client toolkit reads).
type v1ErrorXML struct {
	XMLName          xml.Name `xml:"error"`
	XMLNS            string   `xml:"xmlns,attr"`
	ExceptionCode    string   `xml:"exceptionCode"`
	ExceptionMessage string   `xml:"exceptionMessage"`
}

// v1ResultErrorXML is one error of a failed record.
type v1ResultErrorXML struct {
	XMLName    xml.Name `xml:"errors"`
	Message    string   `xml:"message"`
	StatusCode string   `xml:"statusCode"`
}

// v1ResultXML is one record's result in the XML result resource.
type v1ResultXML struct {
	XMLName xml.Name           `xml:"result"`
	ID      string             `xml:"id,omitempty"`
	Success bool               `xml:"success"`
	Created bool               `xml:"created,omitempty"`
	Errors  []v1ResultErrorXML `xml:"errors,omitempty"`
}

type v1ResultsXML struct {
	XMLName xml.Name      `xml:"results"`
	XMLNS   string        `xml:"xmlns,attr"`
	Results []v1ResultXML `xml:"result"`
}

type v1ResultListXML struct {
	XMLName xml.Name `xml:"result-list"`
	XMLNS   string   `xml:"xmlns,attr"`
	Results []string `xml:"result"`
}

// v1JobXML builds the JobInfo of a 1.0 job.
func v1JobXML(v bulk.V1Job) v1JobInfoXML {
	queued, inProgress, completed, failed, total := v.Counts()
	processed, failedRecords := v.Records()
	totalMS, activeMS, retries := v.Times()
	createdBy := v.Job.CreatedByID
	if createdBy == "" && v.Job.CreatorRole != "" {
		createdBy = v.Job.CreatorRole
	}
	return v1JobInfoXML{
		XMLNS: v1NS, ID: v.Job.ID, Operation: v.Job.Operation, Object: v.Job.Object,
		AssignmentRuleID: v1AssignmentRule(v.Job), CreatedByID: createdBy,
		CreatedDate: v1XMLDate(v.Job.CreatedDate), SystemModstamp: v1XMLDate(v.Modstamp()),
		State: v.State(), ConcurrencyMode: v1Concurrency(v), ContentType: v.ContentType(),
		ExternalIDFieldName: v.Job.ExternalIDField, NumberBatchesQueued: queued, NumberBatchesInProgress: inProgress,
		NumberBatchesCompleted: completed, NumberBatchesFailed: failed, NumberBatchesTotal: total,
		NumberRecordsProcessed: processed, NumberRetries: retries, APIVersion: v.Job.APIVersion,
		NumberRecordsFailed: failedRecords, TotalProcessingTime: totalMS,
		APIActiveProcessingTime: activeMS, ApexProcessingTime: 0,
	}
}

// v1JobJSON builds the same as the guide's JSON JobInfo. encoding/json sorts
// map keys, which is the sample's order.
func v1JobJSON(v bulk.V1Job) map[string]any {
	x := v1JobXML(v)
	m := map[string]any{
		"apexProcessingTime": x.ApexProcessingTime, "apiActiveProcessingTime": x.APIActiveProcessingTime,
		"apiVersion": json.Number(v1VersionNumber(x.APIVersion)), "concurrencyMode": x.ConcurrencyMode,
		"contentType": x.ContentType, "createdById": v1Null(x.CreatedByID),
		"createdDate": v1JSONDate(v.Job.CreatedDate), "id": x.ID,
		"numberBatchesCompleted": x.NumberBatchesCompleted, "numberBatchesFailed": x.NumberBatchesFailed,
		"numberBatchesInProgress": x.NumberBatchesInProgress, "numberBatchesQueued": x.NumberBatchesQueued,
		"numberBatchesTotal": x.NumberBatchesTotal, "numberRecordsFailed": x.NumberRecordsFailed,
		"numberRecordsProcessed": x.NumberRecordsProcessed, "numberRetries": x.NumberRetries,
		"object": x.Object, "operation": x.Operation, "state": x.State,
		"systemModstamp": v1JSONDate(v.Modstamp()), "totalProcessingTime": x.TotalProcessingTime,
	}
	if x.ExternalIDFieldName != "" {
		m["externalIdFieldName"] = x.ExternalIDFieldName
	}
	if x.AssignmentRuleID != "" {
		m["assignmentRuleId"] = x.AssignmentRuleID
	}
	return m
}

// v1VersionNumber writes "65.0" as the JSON number 65.0.
func v1VersionNumber(v string) string {
	if !strings.Contains(v, ".") {
		return v + ".0"
	}
	return v
}

func v1Null(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// v1Concurrency is the job's concurrency mode.
func v1Concurrency(v bulk.V1Job) string {
	if v.Job.V1ConcurrencyMode() == "Serial" {
		return "Serial"
	}
	return "Parallel"
}

// v1AssignmentRule is the assignment rule id kept in the job's options.
func v1AssignmentRule(j bulk.Job) string { return j.AssignmentRuleID() }

// v1BatchXML builds the BatchInfo of one batch row.
func v1BatchXML(j bulk.Job) v1BatchInfoXML {
	return v1BatchInfoXML{
		ID: j.ID, JobID: v1BatchParent(j), State: string(bulk.V1BatchStateOf(j)),
		StateMessage: bulk.V1BatchMessage(j), CreatedDate: v1XMLDate(j.CreatedDate),
		SystemModstamp: v1XMLDate(j.SystemModstamp), NumberRecordsProcessed: j.RecordsProcessed,
		NumberRecordsFailed: j.RecordsFailed, TotalProcessingTime: j.TotalProcessingMS,
		APIActiveProcessingTime: j.APIActiveProcessingMS, ApexProcessingTime: 0,
	}
}

// v1BatchJSON is the guide's JSON BatchInfo.
func v1BatchJSON(j bulk.Job) map[string]any {
	x := v1BatchXML(j)
	m := map[string]any{
		"apexProcessingTime": x.ApexProcessingTime, "apiActiveProcessingTime": x.APIActiveProcessingTime,
		"createdDate": v1JSONDate(j.CreatedDate), "id": x.ID, "jobId": x.JobID,
		"numberRecordsFailed": x.NumberRecordsFailed, "numberRecordsProcessed": x.NumberRecordsProcessed,
		"state": x.State, "systemModstamp": v1JSONDate(j.SystemModstamp), "totalProcessingTime": x.TotalProcessingTime,
	}
	if x.StateMessage != "" {
		m["stateMessage"] = x.StateMessage
	}
	return m
}

// v1BatchParent is a batch's 1.0 job id.
func v1BatchParent(j bulk.Job) string { return j.V1Parent() }

// v1WantsJSON reports whether an answer without a job context is JSON:
// the request's Accept, else its Content-Type, asks for it.
func v1WantsJSON(r *http.Request) bool {
	for _, v := range []string{r.Header.Get("Accept"), r.Header.Get("Content-Type")} {
		if strings.Contains(strings.ToLower(v), "application/json") {
			return true
		}
	}
	return false
}

// writeV1XML writes an XML answer.
func writeV1XML(w http.ResponseWriter, status int, v any) {
	b, e := xml.Marshal(v)
	if e != nil {
		writeError(w, problem(500, "INTERNAL_ERROR", "Encoding failed"))
		return
	}
	w.Header().Set("Content-Type", "text/xml; charset=UTF-8")
	w.WriteHeader(status)
	_, _ = w.Write(append([]byte(xml.Header), b...))
}

// writeV1JSON writes a JSON answer.
func writeV1JSON(w http.ResponseWriter, status int, v any) {
	b, e := json.Marshal(v)
	if e != nil {
		writeError(w, problem(500, "INTERNAL_ERROR", "Encoding failed"))
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=UTF-8")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

// writeV1Job writes a jobInfo in the job's response format.
func writeV1Job(w http.ResponseWriter, status int, v bulk.V1Job) {
	if v.JSONResponse() {
		writeV1JSON(w, status, v1JobJSON(v))
		return
	}
	writeV1XML(w, status, v1JobXML(v))
}

// writeV1Batch writes a batchInfo in the job's response format.
func writeV1Batch(w http.ResponseWriter, status int, j bulk.Job, jsonOut bool) {
	if jsonOut {
		writeV1JSON(w, status, v1BatchJSON(j))
		return
	}
	x := v1BatchXML(j)
	x.XMLNS = v1NS
	writeV1XML(w, status, x)
}

// writeV1Fault writes the 1.0 error body.
func writeV1Fault(w http.ResponseWriter, r *http.Request, status int, code, msg string) {
	if r != nil && v1WantsJSON(r) {
		w.Header().Set("Content-Type", "application/json; charset=UTF-8")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`[{"exceptionCode":` + v1Quote(code) + `,"exceptionMessage":` + v1Quote(msg) + `}]`))
		return
	}
	writeV1XML(w, status, v1ErrorXML{XMLNS: v1NS, ExceptionCode: code, ExceptionMessage: msg})
}

func v1Quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
