package bulk

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// malformedCase is one malformed.json entry.
type malformedCase struct {
	Stage, JobState, ErrorMessage               string
	NumberRecordsProcessed, NumberRecordsFailed int
	Successful, Failed, Unprocessed             struct {
		Status int
		Body   string
	}
}

func malformedCases(t *testing.T) map[string]malformedCase {
	t.Helper()
	var all map[string]malformedCase
	unmarshal(t, readFixture(t, "malformed.json"), &all)
	return all
}

// malformedUpload rebuilds the upload of a case. For a job that failed
// before processing, Salesforce's unprocessed file is the upload, except
// for the cases it could not return verbatim (D32-17, D32-18).
func malformedUpload(name string, c malformedCase) (spec JobSpec, body string) {
	spec = JobSpec{Operation: "insert", LineEnding: "LF"}
	switch name {
	case "missing-id-column-delete":
		spec.Operation = "delete"
	case "wrong-line-ending", "wrong-line-ending-crlf-in-lf":
		return spec, "Name,Description\r\nP32 Obs M4,x\r\n"
	case "wrong-line-ending-lf-in-crlf":
		spec.LineEnding = "CRLF"
		return spec, "Name,Description\nP32 Obs M4b,x\n"
	case "bom":
		return spec, "\ufeffName,Description\nP32 Obs M9,x\n"
	}
	return spec, c.Unprocessed.Body
}

func TestHeaderFaultFailsJob(t *testing.T) {
	f := setupIngest(t)
	for name, c := range malformedCases(t) {
		if c.Stage != "job" {
			continue
		}
		t.Run(name, func(t *testing.T) {
			f.t = t
			spec, body := malformedUpload(name, c)
			j := f.job(spec, body)
			f.process(&j)
			got := f.get(j.ID)
			if got.State != StateFailed || got.ErrorMessage != c.ErrorMessage || got.RecordsProcessed != 0 || got.RecordsFailed != 0 {
				t.Fatalf("job %s %q %d/%d, want Failed %q", got.State, got.ErrorMessage, got.RecordsProcessed, got.RecordsFailed, c.ErrorMessage)
			}
			if n := f.rowCount(j.ID); n != 0 || len(f.rec.calls("")) != 0 {
				t.Fatalf("%d outcomes, %d record calls", n, len(f.rec.calls("")))
			}
			if s := f.results(j.ID, ResultSuccessful); s != c.Successful.Body {
				t.Fatalf("successful %q, want %q", s, c.Successful.Body)
			}
			if s := f.results(j.ID, ResultFailed); s != c.Failed.Body {
				t.Fatalf("failed %q, want %q", s, c.Failed.Body)
			}
			// The unprocessed file is the upload, also where Salesforce answered
			// 500 (D32-17) or added a stray line (D32-18).
			if s := f.results(j.ID, ResultUnprocessed); s != body {
				t.Fatalf("unprocessed %q, want %q", s, body)
			}
			if got.InfoView(ViewGet).Map()["errorMessage"] != c.ErrorMessage {
				t.Fatal("errorMessage not shown")
			}
		})
	}
}

func TestRowOutcomes(t *testing.T) {
	f := setupIngest(t)
	body := "Name,Description\nR1,x\nR2,\"a, \"\"b\"\"\"\n,missing name\nR4,y\nR5,z\n"
	j := f.job(JobSpec{Operation: "insert"}, body)
	f.process(&j)
	got := f.get(j.ID)
	if got.State != StateJobComplete || got.RecordsProcessed != 5 || got.RecordsFailed != 1 {
		t.Fatalf("job %+v", got)
	}
	success := strings.Split(strings.TrimSuffix(f.results(j.ID, ResultSuccessful), "\n"), "\n")
	wantHeader := strings.SplitN(string(readFixture(t, "results-success.csv")), "\n", 2)[0]
	if len(success) != 5 || success[0] != wantHeader {
		t.Fatalf("successful file %q", success)
	}
	ids := f.rec.calls("create")
	want := []string{
		fmt.Sprintf(`"%s","true","R1","x"`, "0015g00000Ab001EAA"),
		fmt.Sprintf(`"%s","true","R2","a, ""b"""`, "0015g00000Ab002EAA"),
		fmt.Sprintf(`"%s","true","R4","y"`, "0015g00000Ab003EAA"),
		fmt.Sprintf(`"%s","true","R5","z"`, "0015g00000Ab004EAA"),
	}
	if len(ids) != 4 || !reflect.DeepEqual(success[1:], want) {
		t.Fatalf("successful rows\n got %q\nwant %q", success[1:], want)
	}
	// The failed file is exactly the observed one: header, the row's error
	// in Salesforce's form, its uploaded cells quoted.
	if s := f.results(j.ID, ResultFailed); s != string(readFixture(t, "results-failed.csv")) {
		t.Fatalf("failed file %q", s)
	}
	if s := f.results(j.ID, ResultUnprocessed); s != "Name,Description\n" {
		t.Fatalf("unprocessed %q", s)
	}
	// Success rows echo converted values (D32-12).
	j = f.job(JobSpec{Operation: "insert"}, "Name,AnnualRevenue\nV1,1e3\nV2,#N/A\n")
	f.process(&j)
	if s := f.results(j.ID, ResultSuccessful); !strings.Contains(s, `"V1","1000.0"`) || !strings.Contains(s, `"V2",""`) {
		t.Fatalf("echo %q", s)
	}
}

func TestEmptyCellsAndNA(t *testing.T) {
	f := setupIngest(t)
	j := f.job(JobSpec{Operation: "update"}, "Id,Name,Description\n001000000000001AAA,,#N/A\n001000000000002AAA,New,\n")
	f.process(&j)
	calls := f.rec.calls("update")
	if len(calls) != 2 {
		t.Fatalf("calls %+v", calls)
	}
	if d := calls[0].data; len(d) != 1 || d["Description"] != nil || calls[0].target != "001000000000001AAA" {
		t.Fatalf("row 1 data %#v", d)
	} else if _, ok := d["Description"]; !ok {
		t.Fatal("#N/A not passed as nil")
	}
	if d := calls[1].data; !reflect.DeepEqual(d, map[string]any{"Name": "New"}) {
		t.Fatalf("row 2 data %#v", d)
	}
	// Update and delete success rows repeat the id (D32-11).
	if s := f.results(j.ID, ResultSuccessful); !strings.Contains(s, `"001000000000002AAA","false","001000000000002AAA","New",""`) {
		t.Fatalf("successful %q", s)
	}
}

func TestHeaderOnlyAndEmptyBody(t *testing.T) {
	f := setupIngest(t)
	all := malformedCases(t)
	for _, name := range []string{"header-only", "empty-body", "blank-line", "no-trailing-newline", "short-row", "long-row", "missing-id-column", "missing-extid-column"} {
		t.Run(name, func(t *testing.T) {
			f.t = t
			c := all[name]
			spec, body := JobSpec{Operation: "insert"}, map[string]string{
				"header-only": "Name,Description\n", "empty-body": "", "blank-line": "Name,Description\nP32 Obs M12,x\n\nP32 Obs M12b,y\n",
				"no-trailing-newline": "Name,Description\nP32 Obs M11,x", "short-row": "Name,Description\nshort\nP32 Obs M6b,x\n",
				"long-row": "Name,Description\nP32 Obs M7,x,extra\nP32 Obs M7b,y\n", "missing-id-column": "Name\nP32 Obs M3\n",
				"missing-extid-column": "LastName\nP32 Obs M16\n",
			}[name]
			switch name {
			case "missing-id-column":
				spec.Operation = "update"
			case "missing-extid-column":
				spec = JobSpec{Operation: "upsert", Object: "Contact", ExternalIDField: "Email"}
			}
			j := f.job(spec, body)
			f.process(&j)
			got := f.get(j.ID)
			if string(got.State) != c.JobState || got.RecordsProcessed != c.NumberRecordsProcessed || got.RecordsFailed != c.NumberRecordsFailed {
				t.Fatalf("job %s %d/%d, want %s %d/%d", got.State, got.RecordsProcessed, got.RecordsFailed, c.JobState, c.NumberRecordsProcessed, c.NumberRecordsFailed)
			}
			if s := f.results(j.ID, ResultFailed); s != c.Failed.Body {
				t.Fatalf("failed %q, want %q", s, c.Failed.Body)
			}
			if s := f.results(j.ID, ResultUnprocessed); s != c.Unprocessed.Body {
				t.Fatalf("unprocessed %q, want %q", s, c.Unprocessed.Body)
			}
			if s := f.results(j.ID, ResultSuccessful); c.Successful.Body == "" && s != "" || !strings.HasPrefix(c.Successful.Body, firstLine(s)) {
				t.Fatalf("successful %q, want %q", s, c.Successful.Body)
			}
		})
	}
}

func firstLine(s string) string { return strings.SplitAfterN(s, "\n", 2)[0] }

func TestDuplicateExternalIDInFile(t *testing.T) {
	f := setupIngest(t)
	c := malformedCases(t)["duplicate-external-id"]
	body := "Email,LastName\np32obs-dx@example.invalid,P32 Obs M17\nP32OBS-DX@example.invalid ,P32 Obs M17x\nother@example.invalid,Other\n"
	j := f.job(JobSpec{Operation: "upsert", Object: "Contact", ExternalIDField: "Email"}, body)
	f.process(&j)
	got := f.get(j.ID)
	if got.State != StateJobComplete || got.RecordsProcessed != 3 || got.RecordsFailed != 2 {
		t.Fatalf("job %+v", got)
	}
	if calls := f.rec.calls("upsert"); len(calls) != 1 || calls[0].target != "other@example.invalid" {
		t.Fatalf("record calls %+v", calls)
	}
	failed := f.results(j.ID, ResultFailed)
	// Both repeated keys fail with the observed text; the case-folded copy
	// names its own cell.
	wantFirst := strings.SplitAfterN(c.Failed.Body, "\n", 3)
	if !strings.HasPrefix(failed, wantFirst[0]+wantFirst[1]) ||
		!strings.Contains(failed, `"","DUPLICATE_VALUE:Duplicate external id specified: P32OBS-DX@example.invalid :Email --","P32OBS-DX@example.invalid ","P32 Obs M17x"`) {
		t.Fatalf("failed %q", failed)
	}
}

func TestAbortBetweenChunks(t *testing.T) {
	f := setupIngest(t)
	f.svc.ChunkSize = 2
	j := f.job(JobSpec{Operation: "insert"}, "Name\nA1\nA2\nA3\nA4\nA5\n")
	chunks := 0
	e := f.svc.ProcessIngest(f.ctx, &j, func() error {
		if chunks++; chunks == 1 {
			if _, e := f.svc.SetState(f.ctx, f.a, KindIngest, j.ID, StateAborted); e != nil {
				return e
			}
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
	got := f.get(j.ID)
	if got.State != StateAborted || got.RecordsProcessed != 2 || len(f.rec.calls("create")) != 2 {
		t.Fatalf("job %s processed %d, %d creates", got.State, got.RecordsProcessed, len(f.rec.calls("create")))
	}
	if s := f.results(j.ID, ResultUnprocessed); s != "Name\nA3\nA4\nA5\n" {
		t.Fatalf("unprocessed %q", s)
	}
	if s := f.results(j.ID, ResultSuccessful); strings.Count(s, "\n") != 3 {
		t.Fatalf("successful %q", s)
	}
}

func TestLockRetry(t *testing.T) {
	f := setupIngest(t)
	deadlocks := 2
	f.rec.fail = func(_ context.Context, key string) error {
		if key == "L2" && deadlocks > 0 {
			deadlocks--
			return &pgconn.PgError{Code: "40P01", Message: "deadlock detected"}
		}
		return nil
	}
	j := f.job(JobSpec{Operation: "insert"}, "Name\nL1\nL2\nL3\n")
	f.process(&j)
	got := f.get(j.ID)
	if got.State != StateJobComplete || got.Retries != 2 || got.RecordsFailed != 0 || len(f.rec.calls("create")) != 3 {
		t.Fatalf("job %s retries %d failed %d creates %d", got.State, got.Retries, got.RecordsFailed, len(f.rec.calls("create")))
	}
	if v := got.InfoView(ViewGet).Map()["retries"]; v != 2 {
		t.Fatalf("retries shown %v", v)
	}
	// A row that keeps conflicting fails after the retries; the rest load.
	f.rec.fail = func(_ context.Context, key string) error {
		if key == "M2" {
			return fmt.Errorf("update: %w", &pgconn.PgError{Code: "55P03"})
		}
		return nil
	}
	j = f.job(JobSpec{Operation: "insert"}, "Name\nM1\nM2\n")
	f.process(&j)
	got = f.get(j.ID)
	if got.State != StateJobComplete || got.Retries != maxLockRetries || got.RecordsFailed != 1 {
		t.Fatalf("job %s retries %d failed %d", got.State, got.Retries, got.RecordsFailed)
	}
	if s := f.results(j.ID, ResultFailed); !strings.Contains(s, `"","UNABLE_TO_LOCK_ROW:unable to obtain exclusive access to this record or 1 records:--","M2"`) {
		t.Fatalf("failed %q", s)
	}
}

func TestCountsMonotonic(t *testing.T) {
	f := setupIngest(t)
	f.svc.ChunkSize = 2
	f.rec.fail = func(_ context.Context, key string) error {
		if key == "C3" {
			return errors.New("storage down")
		}
		return nil
	}
	j := f.job(JobSpec{Operation: "insert"}, "Name\nC1\nC2\nC3\nC4\nC5\n")
	// A storage failure in chunk 2 stops the run; chunk 1 stays counted.
	if e := f.svc.ProcessIngest(f.ctx, &j, nil); e == nil {
		t.Fatal("no error from a storage failure")
	}
	f.rec.fail = nil
	last := -1
	e := f.svc.ProcessIngest(f.ctx, &j, func() error {
		got := f.get(j.ID)
		if n := f.rowCount(j.ID); got.RecordsProcessed != n || got.RecordsProcessed <= last {
			return fmt.Errorf("processed %d with %d outcomes (last %d)", got.RecordsProcessed, n, last)
		}
		last = got.RecordsProcessed
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
	if got := f.get(j.ID); got.State != StateJobComplete || got.RecordsProcessed != 5 || last != 5 {
		t.Fatalf("job %s processed %d last %d", got.State, got.RecordsProcessed, last)
	}
}

// Results: an Open job has none (D32-10); another user's job is unknown (C3-2).
func TestIngestResultsAccess(t *testing.T) {
	f := setupIngest(t)
	j, e := f.svc.Create(f.ctx, f.a, JobSpec{Kind: KindIngest, Object: "Account", Operation: "insert"})
	if e != nil {
		t.Fatal(e)
	}
	var sink strings.Builder
	if e = f.svc.IngestResults(f.ctx, f.a, j.ID, ResultSuccessful, &sink); e != ErrNoResults {
		t.Fatalf("Open job results: %v", e)
	}
	done := f.job(JobSpec{Operation: "insert"}, "Name\nX\n")
	f.process(&done)
	for _, which := range []ResultKind{ResultSuccessful, ResultFailed, ResultUnprocessed} {
		wantError(t, f.svc.IngestResults(f.ctx, f.b, done.ID, which, &sink), "unknown-job-results", "")
	}
	if sink.Len() != 0 {
		t.Fatal("wrote results for another user")
	}
	if e = f.svc.IngestResults(f.ctx, f.admin, done.ID, ResultSuccessful, &sink); e != nil || !strings.Contains(sink.String(), `"X"`) {
		t.Fatalf("View All Data user: %v %q", e, sink.String())
	}
}
