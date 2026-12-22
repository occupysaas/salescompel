package extract

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"salescompel/internal/bundle"
)

// deltaOrg is a source with a change log: objects with and without a
// modification stamp, and a deleted resource per object.
type deltaOrg struct {
	*fake
	mu      sync.Mutex
	queries []string
	windows map[string][]string // object -> "start end" of each deleted call
	// deleted answers a deleted call: a JSON body, or an error code.
	deleted func(object string, start, end time.Time) (body, code string)
	// fail, when it returns true, answers the query with a server error.
	fail func(q string) bool
	// ahead moves the source's clock (its Date header) forward.
	ahead time.Duration
}

// date sends the source's clock, when it is moved.
func (o *deltaOrg) date(w http.ResponseWriter) {
	o.mu.Lock()
	ahead := o.ahead
	o.mu.Unlock()
	if ahead != 0 {
		w.Header().Set("Date", time.Now().Add(ahead).UTC().Format(http.TimeFormat))
	}
}

func newDeltaOrg(t *testing.T) *deltaOrg {
	t.Helper()
	old := retryDelay
	retryDelay = 0
	t.Cleanup(func() { retryDelay = old })
	o := &deltaOrg{fake: newFake(t), windows: map[string][]string{}}
	objects := []string{"Account", "Contact", "Note__c", "Setting__c", "ContentVersion", "ContentDocumentLink"}
	o.handle("GET /services/data/v65.0/sobjects", func(w http.ResponseWriter, r *http.Request) {
		var parts []string
		for _, n := range objects {
			parts = append(parts, `{"name":"`+n+`","queryable":true}`)
		}
		fmt.Fprint(w, `{"sobjects":[`+strings.Join(parts, ",")+`]}`)
	})
	stamp := `{"name":"Id","type":"id"},{"name":"SystemModstamp","type":"datetime"}`
	describes := map[string]string{
		"Account":             `{"replicateable":true,"fields":[` + stamp + `]}`,
		"Contact":             `{"fields":[{"name":"Id","type":"id"},{"name":"LastModifiedDate","type":"datetime"}]}`,
		"Note__c":             `{"replicateable":true,"fields":[{"name":"Id","type":"id"}]}`,
		"Setting__c":          `{"replicateable":false,"fields":[` + stamp + `]}`,
		"ContentVersion":      `{"replicateable":true,"fields":[` + stamp + `,{"name":"ContentDocumentId","type":"reference"},{"name":"VersionData","type":"base64"}]}`,
		"ContentDocumentLink": `{"replicateable":true,"fields":[` + stamp + `,{"name":"ContentDocumentId","type":"reference"}]}`,
	}
	o.handle("GET /services/data/v65.0/sobjects/{name}/describe", func(w http.ResponseWriter, r *http.Request) {
		o.date(w)
		fmt.Fprint(w, describes[r.PathValue("name")])
	})
	rows := map[string]string{
		"Account":             `{"Id":"001AAAAAAAAAAAA","SystemModstamp":"2026-12-19T09:00:00.000+0000"}`,
		"Contact":             `{"Id":"003AAAAAAAAAAAA","LastModifiedDate":"2026-12-19T09:00:00.000+0000"}`,
		"Note__c":             `{"Id":"a00AAAAAAAAAAAA"}`,
		"Setting__c":          `{"Id":"a01AAAAAAAAAAAA","SystemModstamp":"2026-12-19T09:00:00.000+0000"}`,
		"ContentVersion":      `{"Id":"068AAAAAAAAAAAA","SystemModstamp":"2026-12-19T09:00:00.000+0000","ContentDocumentId":"069AAAAAAAAAAAA"}`,
		"ContentDocumentLink": `{"Id":"06AAAAAAAAAAAAA","SystemModstamp":"2026-12-19T09:00:00.000+0000","ContentDocumentId":"069BBBBBBBBBBBB"}`,
	}
	o.handle("GET /services/data/v65.0/query", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		o.mu.Lock()
		o.queries = append(o.queries, q)
		o.mu.Unlock()
		o.date(w)
		if o.fail != nil && o.fail(q) {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		m := fromRE.FindStringSubmatch(q)
		switch {
		case m == nil:
			w.WriteHeader(http.StatusBadRequest)
		case q == "SELECT Id FROM Organization":
			fmt.Fprint(w, recordsJSON(`{"Id":"00D000000000001AAA"}`))
		case m[1] == "Organization":
			fmt.Fprint(w, recordsJSON(`{"OrganizationType":"Developer Edition"}`))
		case strings.HasPrefix(q, "SELECT ContentDocumentId FROM ContentVersion"):
			fmt.Fprint(w, recordsJSON(`{"ContentDocumentId":"069AAAAAAAAAAAA"}`, `{"ContentDocumentId":"069BBBBBBBBBBBB"}`))
		default:
			fmt.Fprint(w, recordsJSON(rows[m[1]]))
		}
	})
	o.handle("GET /services/data/v65.0/sobjects/ContentVersion/{id}/VersionData", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "body") })
	o.handle("GET /services/data/v65.0/sobjects/{name}/deleted", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		start, err1 := time.Parse(time.RFC3339, r.URL.Query().Get("start"))
		end, err2 := time.Parse(time.RFC3339, r.URL.Query().Get("end"))
		if err1 != nil || err2 != nil {
			t.Errorf("deleted %s: bad range %q", name, r.URL.RawQuery)
		}
		o.mu.Lock()
		o.windows[name] = append(o.windows[name], start.Format(time.RFC3339)+" "+end.Format(time.RFC3339))
		o.mu.Unlock()
		o.date(w)
		body, code := `{"deletedRecords":[],"earliestDateAvailable":"2026-12-01T00:00:00.000+0000","latestDateCovered":"`+end.Format("2006-01-02T15:04:05.000+0000")+`"}`, ""
		if o.deleted != nil {
			if b, c := o.deleted(name, start, end); b != "" || c != "" {
				body, code = b, c
			}
		}
		if code == "INVALID_SESSION_ID" {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `[{"message":"m","errorCode":"INVALID_SESSION_ID"}]`)
			return
		}
		if code != "" {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `[{"message":"m","errorCode":"`+code+`"}]`)
			return
		}
		fmt.Fprint(w, body)
	})
	return o
}

func (o *deltaOrg) query(t *testing.T, from string) string {
	t.Helper()
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, q := range o.queries {
		if strings.Contains(q, " FROM "+from) && !strings.HasPrefix(q, "SELECT ContentDocumentId FROM") {
			return q
		}
	}
	t.Fatalf("no query of %s in %v", from, o.queries)
	return ""
}

func deltaOpts(dir string, since string) Options {
	at, _ := time.Parse(time.RFC3339, since)
	return Options{Out: filepath.Join(dir, "delta"), NoMetadata: true, Now: time.Date(2026, 12, 19, 10, 0, 30, 0, time.UTC),
		Delta: &Delta{Since: at, Base: &bundle.ManifestBase{CreatedAt: since, OrgID: "00D000000000001", ManifestSHA256: "abc"}}}
}

func TestDeltaRun(t *testing.T) {
	o := newDeltaOrg(t)
	o.deleted = func(object string, start, end time.Time) (string, string) {
		switch object {
		case "Account":
			return `{"deletedRecords":[{"deletedDate":"2026-12-19T08:00:00.000+0000","id":"001ZZZZZZZZZZZZ"},{"deletedDate":"2026-12-18T12:30:05.000+0000","id":"001YYYYYYYYYYYY"}],` +
				`"earliestDateAvailable":"2026-12-10T00:00:00.000+0000","latestDateCovered":"2026-12-19T09:58:00.000+0000"}`, ""
		case "Contact":
			return "", "INVALID_REPLICATION_DATE"
		}
		return "", ""
	}
	opts := deltaOpts(t.TempDir(), "2026-12-18T09:00:00Z")
	c, err := NewClient(o.URL, "tok", "65.0", nil)
	if err != nil {
		t.Fatal(err)
	}
	sum, err := Run(context.Background(), c, opts)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Objects != 6 || sum.Rows != 6 || sum.Files != 1 || sum.Deleted != 2 || sum.DeletionGaps != 2 {
		t.Fatalf("%+v", sum)
	}
	const since = " >= 2026-12-18T08:45:00Z"
	for object, want := range map[string]string{
		"Account": " FROM Account WHERE SystemModstamp" + since, "Contact": " FROM Contact WHERE LastModifiedDate" + since,
		"ContentVersion":      " FROM ContentVersion WHERE IsLatest = true AND SystemModstamp" + since,
		"ContentDocumentLink": " WHERE ContentDocumentId IN ('069AAAAAAAAAAAA','069BBBBBBBBBBBB') AND SystemModstamp" + since,
	} {
		if q := o.query(t, object); !strings.HasSuffix(q, want) {
			t.Errorf("%s: %s", object, q)
		}
	}
	// An object with no modification stamp is copied whole.
	if q := o.query(t, "Note__c"); strings.Contains(q, "WHERE") {
		t.Error(q)
	}
	if got := o.windows["Account"]; !slices.Equal(got, []string{"2026-12-18T08:45:00Z 2026-12-19T10:01:00Z"}) {
		t.Error(got)
	}
	if _, asked := o.windows["Setting__c"]; asked {
		t.Error("asked for the deletions of an object that is not replicateable")
	}
	in, err := bundle.Open([]string{opts.Out}, bundle.DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if len(in.Problems) != 0 {
		t.Fatal(in.Problems)
	}
	b, _ := os.ReadFile(filepath.Join(opts.Out, "deleted", "Account.csv"))
	if string(b) != "Id,DeletedDate\n001YYYYYYYYYYYY,2026-12-18T12:30:05.000Z\n001ZZZZZZZZZZZZ,2026-12-19T08:00:00.000Z\n" || len(in.Deleted) != 1 || in.Deleted["Account"] == nil {
		t.Fatalf("%q %v", b, in.Deleted)
	}
	m := in.Manifest
	// The Account answer covered the source only up to 09:58.
	if m.CoveredUntil != "2026-12-19T09:58:00Z" || m.Delta == nil || m.Delta.Since != "2026-12-18T09:00:00Z" || m.Delta.Base == nil || m.Delta.Base.ManifestSHA256 != "abc" ||
		!slices.Equal(m.Delta.FullObjects, []string{"Note__c"}) {
		t.Fatalf("%+v %+v", m, m.Delta)
	}
	want := []bundle.DeletionGap{{Object: "Contact", Reason: "INVALID_REPLICATION_DATE"}, {Object: "Setting__c", Reason: GapNotReplicateable}}
	if !slices.Equal(m.Delta.DeletionGaps, want) {
		t.Fatal(m.Delta.DeletionGaps)
	}
}

// A window older than the source keeps deletions is asked for from where
// they begin and marked incomplete; a window with too many is halved.
func TestDeltaDeletionLimits(t *testing.T) {
	o := newDeltaOrg(t)
	o.deleted = func(object string, start, end time.Time) (string, string) {
		if object == "Account" && end.Sub(start) > 8*24*time.Hour {
			return "", "EXCEEDED_ID_LIMIT"
		}
		if object == "Contact" && end.Sub(start) > 8*24*time.Hour {
			return "", "EXCEEDED_ID_LIMIT"
		}
		if object == "Contact" && start.Day() == 4 {
			return `{"deletedRecords":[{"deletedDate":"2026-12-05T00:00:00.000+0000","id":"003ZZZZZZZZZZZZ"}],"earliestDateAvailable":"2026-12-01T00:00:00.000+0000","latestDateCovered":"2026-12-11T22:30:00.000+0000"}`, ""
		}
		if object == "Contact" {
			return "", "SERVER_BUSY"
		}
		if object == "Setting__c" {
			return "", ""
		}
		if object == "Note__c" {
			return `{"deletedRecords":[],"earliestDateAvailable":"2026-12-12T00:00:00.000+0000","latestDateCovered":"2026-12-19T10:01:00.000+0000"}`, ""
		}
		return "", ""
	}
	opts := deltaOpts(t.TempDir(), "2026-11-20T00:00:00Z")
	opts.Objects = []string{"Account", "Contact", "Note__c"}
	c, _ := NewClient(o.URL, "tok", "65.0", nil)
	sum, err := Run(context.Background(), c, opts)
	if err != nil {
		t.Fatal(err)
	}
	if got := o.windows["Account"]; !slices.Equal(got, []string{"2026-12-04T11:00:00Z 2026-12-19T10:01:00Z", "2026-12-04T11:00:00Z 2026-12-11T22:30:00Z", "2026-12-11T22:30:00Z 2026-12-19T10:01:00Z"}) {
		t.Error(got)
	}
	m, _, err := bundle.ReadManifest(opts.Out)
	if err != nil {
		t.Fatal(err)
	}
	// The half of Contact's span that was listed is kept beside its gap.
	if b, _ := os.ReadFile(filepath.Join(opts.Out, "deleted", "Contact.csv")); string(b) != "Id,DeletedDate\n003ZZZZZZZZZZZZ,2026-12-05T00:00:00.000Z\n" {
		t.Fatalf("%q", b)
	}
	want := []bundle.DeletionGap{{Object: "Account", Reason: GapRetention, AvailableFrom: "2026-12-04T11:00:00Z"}, {Object: "Contact", Reason: "SERVER_BUSY"}, {Object: "Note__c", Reason: GapPurged, AvailableFrom: "2026-12-12T00:00:00Z"}}
	if sum.DeletionGaps != 3 || sum.Deleted != 1 || !slices.Equal(m.Delta.DeletionGaps, want) || m.CoveredUntil != "2026-12-19T10:00:00Z" {
		t.Fatal(m.Delta.DeletionGaps, m.CoveredUntil)
	}
}

func TestDeltaChecksWindowAndOrg(t *testing.T) {
	o := newDeltaOrg(t)
	c, _ := NewClient(o.URL, "tok", "65.0", nil)
	opts := deltaOpts(t.TempDir(), "2026-12-19T10:05:00Z")
	if _, err := Run(context.Background(), c, opts); err == nil || !strings.Contains(err.Error(), "is after the source's time") {
		t.Fatal(err)
	}
	opts = deltaOpts(t.TempDir(), "2026-12-18T09:00:00Z")
	opts.Delta.Base.OrgID = "00D000000000002AAA"
	if _, err := Run(context.Background(), c, opts); err == nil || !strings.Contains(err.Error(), "another org") {
		t.Fatal(err)
	}
	if _, err := os.Stat(opts.Out + ".partial"); !os.IsNotExist(err) {
		t.Fatal("partial left", err)
	}
}

func TestDeltaFrom(t *testing.T) {
	for value, want := range map[string]string{"2026-12-01T10:00:00Z": "2026-12-01T10:00:00Z", "2026-12-01T12:00:00+02:00": "2026-12-01T10:00:00Z", "2026-12-01": "2026-12-01T00:00:00Z"} {
		d, err := DeltaFrom(value)
		if err != nil || d.Base != nil || d.Since.Format(time.RFC3339) != want {
			t.Fatal(value, d, err)
		}
	}
	if _, err := DeltaFrom("yesterday"); err == nil || !strings.Contains(err.Error(), "--since takes a time") {
		t.Fatal(err)
	}
	// A full bundle from this build says how far it covers the source.
	o := newOrg(t)
	opts := runOpts(t.TempDir())
	opts.Now = time.Date(2026, 12, 18, 9, 0, 42, 0, time.UTC)
	if _, err := Run(context.Background(), o.client(t), opts); err != nil {
		t.Fatal(err)
	}
	_, sum, err := bundle.ReadManifest(opts.Out)
	if err != nil {
		t.Fatal(err)
	}
	d, err := DeltaFrom(opts.Out)
	if err != nil || d.Since.Format(time.RFC3339) != "2026-12-18T09:00:00Z" || d.Base == nil || d.Base.ManifestSHA256 != sum || d.Base.OrgID != "00D000000000001AAA" || d.Base.CreatedAt != "2026-12-18T09:00:42Z" {
		t.Fatal(d, err)
	}
	if _, err := DeltaFrom(t.TempDir()); err == nil || !strings.Contains(err.Error(), "no manifest.json") {
		t.Fatal(err)
	}
}

// A delta cut off after an object's rows but before its checkpoint resumes
// to the bundle an uninterrupted delta writes: nothing is counted twice.
func TestDeltaResume(t *testing.T) {
	answers := func(expired *bool) func(string, time.Time, time.Time) (string, string) {
		return func(object string, start, end time.Time) (string, string) {
			switch {
			case object == "ContentVersion" && *expired:
				return "", "INVALID_SESSION_ID"
			case object == "Account":
				return `{"deletedRecords":[{"deletedDate":"2026-12-19T08:00:00.000+0000","id":"001ZZZZZZZZZZZZ"}],"earliestDateAvailable":"2026-12-10T00:00:00.000+0000","latestDateCovered":"2026-12-19T09:58:00.000+0000"}`, ""
			case object == "Contact":
				return `{"deletedRecords":[],"earliestDateAvailable":"2026-12-10T00:00:00.000+0000","latestDateCovered":"2026-12-18T08:00:00.000+0000"}`, ""
			}
			return "", ""
		}
	}
	never := false
	whole := newDeltaOrg(t)
	whole.deleted = answers(&never)
	want := deltaOpts(t.TempDir(), "2026-12-18T09:00:00Z")
	c, _ := NewClient(whole.URL, "tok", "65.0", nil)
	wantSum, err := Run(context.Background(), c, want)
	if err != nil {
		t.Fatal(err)
	}

	expired := true
	o := newDeltaOrg(t)
	o.deleted = answers(&expired)
	downloads := 0
	opts := deltaOpts(t.TempDir(), "2026-12-18T09:00:00Z")
	c, _ = NewClient(o.URL, "tok", "65.0", nil)
	var kept *InterruptedError
	if _, err := Run(context.Background(), c, opts); !errors.As(err, &kept) {
		t.Fatal(err)
	}
	for _, call := range o.calls() {
		if strings.HasSuffix(call, "/VersionData") {
			downloads++
		}
	}
	expired = false
	opts.Resume = true
	sum, err := Run(context.Background(), c, opts)
	if err != nil {
		t.Fatal(err)
	}
	sum.Path, wantSum.Path = "", ""
	if sum != wantSum || sum.Deleted != 1 || sum.DeletionGaps != 2 {
		t.Fatalf("%+v, want %+v", sum, wantSum)
	}
	if got, wanted := manifestOf(t, opts.Out), manifestOf(t, want.Out); got != wanted {
		t.Fatalf("resumed manifest differs:\n%s\n%s", got, wanted)
	}
	if !strings.Contains(manifestOf(t, opts.Out), `"reason": "not-settled"`) {
		t.Fatal(manifestOf(t, opts.Out))
	}
	// The body stored before the cut was not fetched again.
	again := 0
	for _, call := range o.calls() {
		if strings.HasSuffix(call, "/VersionData") {
			again++
		}
	}
	if downloads != 1 || again != 1 {
		t.Fatal(downloads, again)
	}
}

// A source whose clock is far from this machine's sets the bundle's time.
func TestSourceClock(t *testing.T) {
	f := newFake(t)
	f.handle("GET /services/data/v65.0/limits", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Date", time.Now().Add(3*time.Hour).UTC().Format(http.TimeFormat))
		fmt.Fprint(w, `{}`)
	})
	c, _ := NewClient(f.URL, "tok", "65.0", nil)
	local := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	if got := c.SourceTime(local); !got.Equal(local) {
		t.Fatal(got)
	}
	var out map[string]any
	if err := c.GetJSON(context.Background(), "limits", &out); err != nil {
		t.Fatal(err)
	}
	// Three hours ahead, whatever the few seconds the answer took.
	if got := c.SourceTime(local).Sub(local).Round(time.Hour); got != 3*time.Hour {
		t.Fatal(got)
	}
}
