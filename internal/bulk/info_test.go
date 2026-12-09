package bulk

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Every recorded GET shape, built from a job value (D32-06).
func TestInfoShapes(t *testing.T) {
	at := time.Date(2026, 12, 9, 8, 24, 30, 0, time.UTC)
	base := Job{ID: "750000000000006AAA", Kind: KindIngest, Object: "Account", Operation: "insert", CreatedByID: "005000000000002AAA",
		ColumnDelimiter: "COMMA", LineEnding: "LF", ContentType: "CSV", APIVersion: "65.0", CreatedDate: at, SystemModstamp: at, ClaimedBy: "w"}
	with := func(f func(*Job)) Job { j := base; f(&j); return j }
	cases := []struct {
		job           Job
		file, variant string
	}{
		{with(func(j *Job) { j.State = StateJobComplete; j.RecordsProcessed = 3; j.RecordsFailed = 1 }), "ingest-info-complete.json", ""},
		{with(func(j *Job) { j.State = StateInProgress }), "ingest-info-complete.json", "in-progress-sf-v68"},
		{with(func(j *Job) { j.State = StateFailed; j.ErrorMessage = "InvalidBatch : Field name not found : Bogus__c" }), "ingest-info-complete.json", "job-failed"},
		{with(func(j *Job) { j.State = StateAborted; j.ClaimedBy = "" }), "ingest-info-complete.json", "aborted"},
		{with(func(j *Job) { j.State = StateJobComplete; j.Operation = "upsert"; j.ExternalIDField = "Email" }), "ingest-info-complete.json", "upsert-with-external-id"},
		{with(func(j *Job) { j.Kind = KindQuery; j.Operation = "query"; j.State = StateJobComplete }), "query-info-complete.json", ""},
		{with(func(j *Job) { j.Kind = KindQuery; j.Operation = "query"; j.State = StateInProgress }), "query-info-complete.json", "in-progress-sf-v68"},
	}
	for _, c := range cases {
		want := fixtureKeys(t, c.file)
		if c.variant != "" {
			want = variantKeys(t, c.file, c.variant)
		}
		if got := c.job.InfoView(ViewGet).Keys(); !reflect.DeepEqual(got, want) {
			t.Errorf("%s %s\n got %v\nwant %v", c.file, c.variant, got, want)
		}
	}
	b, e := json.Marshal(with(func(j *Job) { j.State = StateJobComplete; j.APIVersion = "68.0"; j.TotalProcessingMS = 229 }).InfoView(ViewGet))
	if e != nil || !strings.Contains(string(b), `"apiVersion":68.0,`) || !strings.Contains(string(b), `"totalProcessingTime":229,`) || !strings.HasPrefix(string(b), `{"id":"750000000000006AAA","operation":"insert"`) {
		t.Fatalf("%s %v", b, e)
	}
}
