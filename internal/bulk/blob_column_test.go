package bulk

import "testing"

// A blob column (Attachment Body, ContentVersion VersionData) is refused for
// the whole job: Bulk API 2.0 CSV carries no binary content. The wording is
// not observed (Plan 45 gap G45-16); the failure shape is the header fault's.
func TestBulkRefusesBlobColumn(t *testing.T) {
	f := setupIngest(t)
	j := f.job(JobSpec{Operation: "insert", LineEnding: "LF", Object: "Attachment"}, "Name,Body\nx,aGVsbG8=\n")
	f.process(&j)
	got := f.get(j.ID)
	want := "InvalidBatch : Blob field Body is not supported in Bulk API 2.0"
	if got.State != StateFailed || got.ErrorMessage != want || got.RecordsProcessed != 0 {
		t.Fatalf("job %s %q, want Failed %q", got.State, got.ErrorMessage, want)
	}
	if len(f.rec.calls("create")) != 0 {
		t.Fatal("a row ran")
	}
}
