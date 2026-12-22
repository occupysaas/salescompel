package extract

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"salescompel/internal/bundle"
)

// A delta never replaces the bundle it continues, or the folder that holds
// it.
func TestDeltaRefusesOutOverBase(t *testing.T) {
	o := newDeltaOrg(t)
	c, _ := NewClient(o.URL, "tok", "65.0", nil)
	dir := t.TempDir()
	base := filepath.Join(dir, "base")
	opts := Options{Out: base, NoMetadata: true, Objects: []string{"Account"}, Now: time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)}
	if _, err := Run(context.Background(), c, opts); err != nil {
		t.Fatal(err)
	}
	d, err := DeltaFrom(base)
	if err != nil {
		t.Fatal(err)
	}
	for _, out := range []string{base, base + string(filepath.Separator), dir} {
		opts := Options{Out: out, Force: true, NoMetadata: true, Objects: []string{"Account"}, Now: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC), Delta: d}
		if _, err := Run(context.Background(), c, opts); err == nil || !strings.Contains(err.Error(), "would replace the earlier bundle") {
			t.Fatal(out, err)
		}
	}
	if _, _, err := bundle.ReadManifest(base); err != nil {
		t.Fatal("base damaged:", err)
	}
}

// A failure while writing the manifest keeps the resume state, so the run
// can be resumed instead of starting over.
func TestFinishFailureCanResume(t *testing.T) {
	o := newDeltaOrg(t)
	c, _ := NewClient(o.URL, "tok", "65.0", nil)
	opts := Options{Out: filepath.Join(t.TempDir(), "b"), NoMetadata: true, Objects: []string{"Account"}, Now: time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)}
	block := filepath.Join(opts.Out+".partial", "manifest.json")
	o.fail = func(q string) bool {
		if strings.Contains(q, " FROM Account") {
			// A folder in the manifest's place makes writing it fail.
			if err := os.MkdirAll(block, 0o700); err != nil {
				t.Error(err)
			}
		}
		return false
	}
	_, err := Run(context.Background(), c, opts)
	var kept *InterruptedError
	if !errors.As(err, &kept) {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(kept.Partial, stateFile)); err != nil {
		t.Fatal("state dropped:", err)
	}
	o.fail = nil
	if err := os.Remove(block); err != nil {
		t.Fatal(err)
	}
	opts.Resume = true
	if _, err := Run(context.Background(), c, opts); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(opts.Out, stateFile)); !os.IsNotExist(err) {
		t.Fatal("state left in the bundle", err)
	}
}

// A server error stops the run before its step is checkpointed, so a
// resume reads the step again instead of keeping it as inaccessible.
func TestTemporaryErrorIsNotCheckpointed(t *testing.T) {
	o := newDeltaOrg(t)
	c, _ := NewClient(o.URL, "tok", "65.0", nil)
	opts := deltaOpts(t.TempDir(), "2026-12-18T09:00:00Z")
	opts.Objects = []string{"Account", "Contact"}
	// Run 1: Contact's rows fail. Run 2: Contact's deletions fail.
	phase := 1
	o.fail = func(q string) bool { return phase == 1 && strings.Contains(q, " FROM Contact") }
	o.deleted = func(object string, start, end time.Time) (string, string) {
		if phase == 2 && object == "Contact" {
			return "", "SERVER_ERROR"
		}
		return "", ""
	}
	for ; phase <= 2; phase++ {
		_, err := Run(context.Background(), c, opts)
		var kept *InterruptedError
		var ae *APIError
		if !errors.As(err, &kept) || !errors.As(err, &ae) || ae.Code != "SERVER_ERROR" {
			t.Fatal(phase, err)
		}
		opts.Resume = true
	}
	sum, err := Run(context.Background(), c, opts)
	if err != nil {
		t.Fatal(err)
	}
	m, _, err := bundle.ReadManifest(opts.Out)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Inaccessible != 0 || len(m.Inaccessible) != 0 || len(m.Delta.DeletionGaps) != 0 || sum.Objects != 2 {
		t.Fatalf("%+v %+v %+v", sum, m.Inaccessible, m.Delta.DeletionGaps)
	}
}

// writeBase writes a bundle with the given inaccessible entries and delta.
func writeBase(t *testing.T, inacc []bundle.InaccessibleEntry, d *bundle.ManifestDelta) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "base")
	w, err := bundle.NewWriter(dir, bundle.ManifestSource{Kind: "salesforce", APIVersion: "65.0", OrgID: "00D000000000001AAA"}, time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range inacc {
		w.Inaccessible(e)
	}
	w.Update(func(m *bundle.Manifest) { m.CoveredUntil, m.Delta = "2026-12-18T10:00:00Z", d })
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return dir
}

// Objects the base could not read, or list all deletions of, start where
// the base's own window for them began; a full base never held them, so
// they are read whole.
func TestDeltaFromCarriesBaseGaps(t *testing.T) {
	at := func(s string) time.Time { v, _ := time.Parse(time.RFC3339, s); return v }
	base := writeBase(t, []bundle.InaccessibleEntry{
		{Area: "data", Object: "Account", Reason: "INSUFFICIENT_ACCESS"},
		{Area: "data", Object: "Note__c", Reason: "INSUFFICIENT_ACCESS"},
		{Area: "files", Object: "ContentVersion", Reason: "download failed: 404", Count: 1},
	}, &bundle.ManifestDelta{
		Since:        "2026-12-10T00:00:00Z",
		ObjectSince:  map[string]string{"Note__c": "", "Contact": "2026-12-01T00:00:00Z"},
		DeletionGaps: []bundle.DeletionGap{{Object: "Contact", Reason: "SERVER_BUSY"}, {Object: "Setting__c", Reason: GapNotReplicateable}},
	})
	d, err := DeltaFrom(base)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]time.Time{"Account": at("2026-12-10T00:00:00Z"), "Note__c": {}, "Contact": at("2026-12-01T00:00:00Z")}
	if len(d.ObjectSince) != len(want) {
		t.Fatal(d.ObjectSince)
	}
	for k, v := range want {
		if got, ok := d.ObjectSince[k]; !ok || !got.Equal(v) {
			t.Fatal(k, d.ObjectSince)
		}
	}
	full := writeBase(t, []bundle.InaccessibleEntry{{Area: "data", Object: "Account", Reason: "INSUFFICIENT_ACCESS"}}, nil)
	if d, err := DeltaFrom(full); err != nil || len(d.ObjectSince) != 1 || !d.ObjectSince["Account"].IsZero() {
		t.Fatal(d, err)
	}

	// The run starts those objects there and says so in the manifest.
	o := newDeltaOrg(t)
	c, _ := NewClient(o.URL, "tok", "65.0", nil)
	opts := deltaOpts(t.TempDir(), "2026-12-18T09:00:00Z")
	opts.Objects = []string{"Account", "Contact", "Note__c"}
	// Lead is not read this time, but stays kept back for the next delta.
	opts.Delta.ObjectSince = map[string]time.Time{"account": at("2026-12-15T00:00:00Z"), "Note__c": {}, "Lead": at("2026-12-12T00:00:00Z")}
	if _, err := Run(context.Background(), c, opts); err != nil {
		t.Fatal(err)
	}
	if q := o.query(t, "Account"); !strings.HasSuffix(q, "WHERE SystemModstamp >= 2026-12-14T23:45:00Z") {
		t.Error(q)
	}
	if q := o.query(t, "Contact"); !strings.HasSuffix(q, "WHERE LastModifiedDate >= 2026-12-18T08:45:00Z") {
		t.Error(q)
	}
	if q := o.query(t, "Note__c"); strings.Contains(q, "WHERE") {
		t.Error(q)
	}
	if got := o.windows["Account"]; !slices.Equal(got, []string{"2026-12-14T23:45:00Z 2026-12-19T10:01:00Z"}) {
		t.Error(got)
	}
	if got := o.windows["Note__c"]; len(got) != 0 {
		t.Error("whole object asked for deletions:", got)
	}
	m, _, err := bundle.ReadManifest(opts.Out)
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Delta.ObjectSince; len(got) != 3 || got["account"] != "2026-12-15T00:00:00Z" || got["Note__c"] != "" || got["Lead"] != "2026-12-12T00:00:00Z" {
		t.Fatal(got)
	}
	if slices.Contains(m.Delta.FullObjects, "Note__c") {
		t.Fatal("a whole read is not an object without a stamp:", m.Delta.FullObjects)
	}
}

// The 15-day limit is counted from the source's time when each request is
// made, not from when the run began.
func TestDeletionLimitFromSourceTimeNow(t *testing.T) {
	o := newDeltaOrg(t)
	o.deleted = func(object string, start, end time.Time) (string, string) {
		if object == "Account" {
			o.mu.Lock()
			o.ahead = 72 * time.Hour // three days pass after Account
			o.mu.Unlock()
		}
		return "", ""
	}
	c, _ := NewClient(o.URL, "tok", "65.0", nil)
	opts := deltaOpts(t.TempDir(), "2026-11-20T00:00:00Z")
	opts.Objects = []string{"Account", "Contact"}
	if _, err := Run(context.Background(), c, opts); err != nil {
		t.Fatal(err)
	}
	if got := o.windows["Account"]; len(got) != 1 || !strings.HasPrefix(got[0], "2026-12-04T11:00:00Z ") {
		t.Error(got)
	}
	// The source's clock is three days on, near enough: the window starts
	// within a minute of 2026-12-07T11:00.
	got := o.windows["Contact"]
	if len(got) != 1 {
		t.Fatal(got)
	}
	start, _ := time.Parse(time.RFC3339, strings.Fields(got[0])[0])
	if d := start.Sub(time.Date(2026, 12, 7, 11, 0, 0, 0, time.UTC)); d < -time.Minute || d > 2*time.Minute {
		t.Error(got)
	}
}

// One object's lagging deletion list lowers the bundle's covered-until
// time, not the end of the requests for the objects after it.
func TestLaggingDeletionListKeepsRequestEnd(t *testing.T) {
	o := newDeltaOrg(t)
	o.deleted = func(object string, start, end time.Time) (string, string) {
		switch object {
		case "Account":
			return `{"deletedRecords":[],"earliestDateAvailable":"2026-12-01T00:00:00.000+0000","latestDateCovered":"2026-12-19T09:30:00.000+0000"}`, ""
		case "Contact":
			return `{"deletedRecords":[],"earliestDateAvailable":"2026-12-01T00:00:00.000+0000","latestDateCovered":"2026-12-19T09:50:00.000+0000"}`, ""
		}
		return "", ""
	}
	c, _ := NewClient(o.URL, "tok", "65.0", nil)
	opts := deltaOpts(t.TempDir(), "2026-12-18T09:00:00Z")
	opts.Objects = []string{"Account", "Contact", "Note__c"}
	if _, err := Run(context.Background(), c, opts); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"Contact", "Note__c"} {
		if got := o.windows[n]; len(got) != 1 || !strings.HasSuffix(got[0], " 2026-12-19T10:01:00Z") {
			t.Error(n, got)
		}
	}
	m, _, err := bundle.ReadManifest(opts.Out)
	if err != nil {
		t.Fatal(err)
	}
	if m.CoveredUntil != "2026-12-19T09:30:00Z" || len(m.Delta.DeletionGaps) != 0 {
		t.Fatal(m.CoveredUntil, m.Delta.DeletionGaps)
	}
}

// When a halved span's older half is refused, the newer half is still
// asked for and the gap says where the listed deletions begin.
func TestHalvedSpanAsksBothHalves(t *testing.T) {
	o := newDeltaOrg(t)
	o.deleted = func(object string, start, end time.Time) (string, string) {
		switch {
		case object != "Account":
			return "", ""
		case end.Sub(start) > 8*24*time.Hour:
			return "", "EXCEEDED_ID_LIMIT"
		case start.Day() == 4:
			return "", "INVALID_REPLICATION_DATE"
		}
		return `{"deletedRecords":[{"deletedDate":"2026-12-15T00:00:00.000+0000","id":"001ZZZZZZZZZZZZ"}],"earliestDateAvailable":"2026-12-01T00:00:00.000+0000","latestDateCovered":"2026-12-19T10:01:00.000+0000"}`, ""
	}
	c, _ := NewClient(o.URL, "tok", "65.0", nil)
	opts := deltaOpts(t.TempDir(), "2026-11-20T00:00:00Z")
	opts.Objects = []string{"Account"}
	sum, err := Run(context.Background(), c, opts)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(opts.Out, "deleted", "Account.csv")); string(b) != "Id,DeletedDate\n001ZZZZZZZZZZZZ,2026-12-15T00:00:00.000Z\n" {
		t.Fatalf("%q", b)
	}
	m, _, err := bundle.ReadManifest(opts.Out)
	if err != nil {
		t.Fatal(err)
	}
	want := []bundle.DeletionGap{{Object: "Account", Reason: "INVALID_REPLICATION_DATE", AvailableFrom: "2026-12-11T22:30:00Z"}}
	if sum.Deleted != 1 || !slices.Equal(m.Delta.DeletionGaps, want) {
		t.Fatal(m.Delta.DeletionGaps)
	}
}
