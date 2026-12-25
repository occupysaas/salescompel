// Package bulk is the Bulk API 2.0 job model: jobs, their state machine and
// outbox, uploads, and the service the HTTP handlers and other submitters
// call. Files live behind bulkstore.Files; record access goes through Records.
package bulk

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"
)

type Kind string

const (
	KindIngest Kind = "ingest"
	KindQuery  Kind = "query"
)

type State string

const (
	StateOpen           State = "Open"
	StateUploadComplete State = "UploadComplete"
	StateInProgress     State = "InProgress"
	StateJobComplete    State = "JobComplete"
	StateFailed         State = "Failed"
	StateAborted        State = "Aborted"
)

// stateDeleted is the outbox state written when a job is deleted. No job row
// ever holds it.
const stateDeleted State = "Deleted"

// DefaultAPIVersion is the version a JobSpec without one records.
const DefaultAPIVersion = "65.0"

// JobSpec is a job as a submitter asks for it. Empty options take the wire
// defaults (COMMA, LF, CSV, DefaultAPIVersion). AssignmentRuleID is
// validated at creation and kept in the job's Options; it applies to the
// rows of Lead insert and upsert jobs (D76-10). APIVersion is the request's
// version, as "65.0". IDPrefix overrides the "750" job id prefix and Options
// is stored in the options column as given; the Bulk API 1.0 facade uses both
// (Plan 91).
type JobSpec struct {
	Kind                                      Kind
	Object, Operation, ExternalIDField, Query string
	ColumnDelimiter, LineEnding, ContentType  string
	AssignmentRuleID                          string
	APIVersion                                string
	IDPrefix                                  string
	Options                                   json.RawMessage
}

// Job mirrors one sc_bulk.jobs row. CreatedByID is empty for a role creator
// and CreatorRole empty for a user creator. Uploaded is not a column: it is
// set when the job's upload exists, which changes the Open job info shape.
type Job struct {
	Tenant, ID                                           string
	Kind                                                 Kind
	Object, Operation, ExternalIDField, Query            string
	ColumnDelimiter, LineEnding, ContentType, APIVersion string
	Options                                              json.RawMessage
	CreatedByID, CreatorRole                             string
	State                                                State
	RecordsProcessed, RecordsFailed, Retries, Reclaims   int
	TotalProcessingMS, APIActiveProcessingMS             int64
	ErrorMessage                                         string
	CreatedDate, SystemModstamp                          time.Time
	FinishedDate, LeaseUntil                             *time.Time
	ClaimedBy                                            string
	Uploaded                                             bool
}

// View selects which wire shape of a job to build (D32-06).
type View int

const (
	ViewGet    View = iota // GET /jobs/{kind}/{id}
	ViewCreate             // the POST create response
	ViewState              // the PATCH response
	ViewList               // one record of GET /jobs/{kind}
)

// Field is one key of an Info.
type Field struct {
	Key   string
	Value any
}

// Info is a job's wire JobInfo with its keys in Salesforce's order. It
// marshals as a JSON object in that order.
type Info []Field

func (in Info) Keys() []string {
	out := make([]string, len(in))
	for i, f := range in {
		out[i] = f.Key
	}
	return out
}

func (in Info) Map() map[string]any {
	out := make(map[string]any, len(in))
	for _, f := range in {
		out[f.Key] = f.Value
	}
	return out
}

func (in Info) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, f := range in {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(f.Key)
		v, e := json.Marshal(f.Value)
		if e != nil {
			return nil, e
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// Info is the GET JobInfo as a map. Use InfoView for the ordered shape the
// wire needs; a map loses the order when marshalled.
func (j Job) Info() map[string]any { return j.InfoView(ViewGet).Map() }

const wireTime = "2006-01-02T15:04:05.000-0700"

// InfoView builds the job's wire shape for v, field for field as Task 1
// observed it (ingest-create.json, ingest-info-*.json, query-create.json,
// query-info-complete.json, ingest-list.json, query-list.json).
func (j Job) InfoView(v View) Info {
	var createdBy any = j.CreatedByID
	if j.CreatedByID == "" {
		createdBy = nil // a role creator has no user row
	}
	in := Info{{"id", j.ID}, {"operation", j.Operation}, {"object", j.Object}, {"createdById", createdBy},
		{"createdDate", j.CreatedDate.UTC().Format(wireTime)}, {"systemModstamp", j.SystemModstamp.UTC().Format(wireTime)}, {"state", string(j.State)}}
	if j.ExternalIDField != "" {
		in = append(in, Field{"externalIdFieldName", j.ExternalIDField})
	}
	in = append(in, Field{"concurrencyMode", "Parallel"}, Field{"contentType", j.ContentType}, Field{"apiVersion", apiVersionNumber(j.APIVersion)})
	if v == ViewState {
		return in
	}
	if v != ViewCreate {
		in = append(in, Field{"jobType", j.jobType()})
	}
	if v != ViewList && j.Kind == KindIngest && j.State == StateOpen {
		in = append(in, Field{"contentUrl", j.ContentURL()})
	}
	in = append(in, Field{"lineEnding", j.LineEnding}, Field{"columnDelimiter", j.ColumnDelimiter})
	if v != ViewGet {
		return in
	}
	if j.Kind == KindQuery {
		in = append(in, Field{"numberRecordsProcessed", j.RecordsProcessed}, Field{"retries", j.Retries}, Field{"totalProcessingTime", j.TotalProcessingMS})
	} else {
		if j.showsCounts() {
			in = append(in, Field{"numberRecordsProcessed", j.RecordsProcessed}, Field{"numberRecordsFailed", j.RecordsFailed})
		}
		in = append(in, Field{"retries", j.Retries}, Field{"totalProcessingTime", j.TotalProcessingMS},
			Field{"apiActiveProcessingTime", j.APIActiveProcessingMS}, Field{"apexProcessingTime", 0})
	}
	if j.State == StateFailed && j.ErrorMessage != "" {
		in = append(in, Field{"errorMessage", j.ErrorMessage})
	}
	return append(in, Field{"isPkChunkingSupported", false}) // D32-29
}

// showsCounts: an Open ingest job shows its counts once it has an upload; an
// aborted one only if a worker started it (G32-06: aborting a running job was
// not observed). Every other state shows them.
func (j Job) showsCounts() bool {
	switch j.State {
	case StateOpen:
		return j.Uploaded
	case StateAborted:
		return j.ClaimedBy != "" || j.RecordsProcessed > 0
	}
	return true
}

func (j Job) jobType() string {
	if j.Kind == KindQuery {
		return "V2Query"
	}
	return "V2Ingest"
}

// ContentURL is the upload address, without a leading slash as observed.
func (j Job) ContentURL() string {
	return "services/data/v" + j.APIVersion + "/jobs/ingest/" + j.ID + "/batches"
}

// apiVersionNumber writes "65.0" as the JSON number 65.0, not 65.
func apiVersionNumber(v string) json.Number {
	if !strings.Contains(v, ".") {
		v += ".0"
	}
	return json.Number(v)
}

func terminal(s State) bool { return s == StateJobComplete || s == StateFailed || s == StateAborted }
