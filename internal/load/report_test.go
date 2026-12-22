package load

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"salescompel/internal/files"
	"salescompel/internal/records"
)

const sentinel = "ZQXSENTINELQZ"

func useBlobStore(tt *testTenant) {
	records.SetBlobStore(files.NewPostgres(tt.pool))
	tt.t.Cleanup(func() { records.SetBlobStore(nil) })
}

// readTree is every file under dir, by path relative to dir.
func readTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		rel, _ := filepath.Rel(dir, path)
		out[filepath.ToSlash(rel)] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestReportNoValues(t *testing.T) {
	tt := newTestTenant(t)
	useBlobStore(tt)
	S := sentinel
	u1, a1, c1, c2, at1, at2 := sfID("005000000000Nv1"), sfID("001000000000Nv1"), sfID("701000000000Nv1"), sfID("701000000000Nv2"), sfID("00P000000000Nv1"), sfID("00P000000000Nv2")
	in := zipInput(t, map[string]string{
		"User.csv":    "Id,Username,LastName,FirstName,Email,Alias\n" + u1 + "," + S + "," + S + "," + S + "," + S + "," + S + "\n",
		"Account.csv": "Id,Name,Description,OwnerId,CreatedById\n" + a1 + "," + S + "," + S + "," + u1 + "," + S + "\n" + S + "," + S + "," + S + "," + S + "," + S + "\n",
		"Campaign.csv": "Id,Name,StartDate,ParentId\n" + c1 + "," + S + "," + S + ",\n" + c2 + "," + S + ",," + S + "\n" +
			sfID("701000000000Nv3") + "," + S + ",," + c2 + "\n",
		"Attachment.csv":     "Id,ParentId,Name,ContentType\n" + at1 + "," + a1 + "," + S + ",text/plain\n" + at2 + "," + S + "," + S + "," + S + "\n",
		"Attachments/" + at1: S,
		"Attachments/" + at2: S,
	})
	var progress strings.Builder
	l := tt.runLoader(in, Options{Progress: &progress})
	res := tt.mustRun(l)
	if res.Exit != 4 {
		t.Fatalf("exit %d", res.Exit)
	}
	tree := readTree(t, l.opts.Out)
	for _, name := range []string{"load-report.json", "load-report.md", "errors/Account.csv", "errors/Campaign.csv", "errors/Attachment.csv"} {
		if _, ok := tree[name]; !ok {
			t.Fatalf("no %s in %v", name, tree)
		}
	}
	tree["(progress)"] = progress.String()
	for name, body := range tree {
		if strings.Contains(strings.ToLower(body), strings.ToLower(S)) {
			t.Fatalf("%s holds a record value:\n%s", name, body)
		}
	}
}

// countsAddUp checks every object and pass of r.
func countsAddUp(t *testing.T, r Report) {
	t.Helper()
	for _, o := range r.Objects {
		sum := o.Loaded + o.Already + o.Updated + o.Restored + o.Unchanged + o.Deleted + o.PendingCascades
		for _, n := range o.Skipped {
			sum += n
		}
		for _, n := range o.Failed {
			sum += n
		}
		if sum != o.InputRows {
			t.Errorf("%s %s pass %d: %d rows accounted for, %d input rows (%+v)", o.Object, o.Phase, o.Pass, sum, o.InputRows, o)
		}
	}
}

func TestReportCountsAddUp(t *testing.T) {
	tt := newTestTenant(t)
	useBlobStore(tt)
	a1, a2, c1, c2, at1 := sfID("001000000000Ca1"), sfID("001000000000Ca2"), sfID("701000000000Ca1"), sfID("701000000000Ca2"), sfID("00P000000000Ca1")
	first, _ := writeCSVs(t, map[string]string{"Account.csv": "Id,Name\n" + a1 + ",One\n"})
	tt.mustRun(tt.runLoader(first, Options{}))
	in := zipInput(t, map[string]string{
		"Account.csv": "Id,Name,IsDeleted\n" + a1 + ",One,false\n" + a2 + ",Two,false\n" + sfID("001000000000Ca3") + ",Gone,true\nnot-an-id,Bad,false\n",
		"Campaign.csv": "Id,Name,StartDate,ParentId\n" + c1 + ",Child,," + c2 + "\n" + c2 + ",Root,,\n" +
			sfID("701000000000Ca3") + ",Bad,not-a-date," + c2 + "\n" + sfID("701000000000Ca4") + ",Orphan,," + sfID("701000000000Ca9") + "\n",
		"Attachment.csv":     "Id,ParentId,Name,ContentType\n" + at1 + "," + a2 + ",a.txt,text/plain\n" + sfID("00P000000000Ca2") + "," + sfID("001000000000Ca9") + ",b.txt,text/plain\n",
		"Attachments/" + at1: "bytes",
	})
	l := tt.runLoader(in, Options{})
	res := tt.mustRun(l)
	r := res.Report
	countsAddUp(t, r)
	// Account has a references pass since Plan 57 gave it ParentId.
	want := map[string]int64{"records Account 1": 4, "references Account 2": 4, "records Campaign 1": 4, "references Campaign 2": 4, "files Attachment 1": 2}
	if len(r.Objects) != len(want) {
		t.Fatalf("objects %+v", r.Objects)
	}
	for key, rows := range want {
		var phase, object string
		var pass int
		f := strings.Fields(key)
		phase, object, pass = f[0], f[1], int(f[2][0]-'0')
		if o := r.object(phase, pass, object); o == nil || o.InputRows != rows {
			t.Fatalf("%s: %+v, want %d input rows", key, o, rows)
		}
	}
	if o := r.object("records", 1, "Account"); o.Already != 1 || o.Loaded != 1 || o.Skipped["source-deleted"] != 1 || o.Failed["MALFORMED_ID"] != 1 {
		t.Fatalf("account %+v", o)
	}
	if o := r.object("files", 1, "Attachment"); o.Loaded != 1 || o.Skipped[codeUnresolved] != 1 || len(o.Failed) != 0 {
		t.Fatalf("attachment %+v", o)
	}
	if r.Files.Stored != 1 || r.Files.Bytes != 5 {
		t.Fatalf("files %+v", r.Files)
	}
	if res.Exit != 4 {
		t.Fatalf("exit %d", res.Exit)
	}
	// The written report says the same.
	var written Report
	b, err := os.ReadFile(filepath.Join(l.opts.Out, "load-report.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &written); err != nil {
		t.Fatal(err)
	}
	if written.Format != "salescompel-load-report" || written.Version != 1 || written.State != "complete" || written.FinishedAt == "" {
		t.Fatalf("written %+v", written)
	}
	countsAddUp(t, written)
}

func TestErrorFilesRebuiltOnResume(t *testing.T) {
	tt := newTestTenant(t)
	in, _ := writeCSVs(t, map[string]string{
		"Campaign.csv": "Id,Name,StartDate\n" + sfID("701000000000Rb1") + ",Fine,\n" + sfID("701000000000Rb2") + ",Bad,not-a-date\n",
		"Product2.csv": "Id,Name\n" + sfID("01t000000000Rb1") + ",One\n" + sfID("01t000000000Rb2") + ",Two\n",
	})
	ctx, cancel := context.WithCancel(tt.ctx)
	defer cancel()
	// Stop after the source org warning, the dry-run, metadata and users
	// phases, both campaigns and one product.
	l := tt.runLoader(in, Options{Chunk: 1, Progress: &cancelAfter{n: 7, cancel: cancel}})
	if _, err := l.Run(ctx, readyDry, noDeploy); err == nil {
		t.Fatal("stopped run returned nil")
	}
	if err := os.RemoveAll(l.opts.Out); err != nil {
		t.Fatal(err)
	}
	res := tt.mustRun(tt.runLoader(in, Options{Chunk: 1, Out: l.opts.Out}))
	if res.Exit != 4 || res.Run.State != "complete" {
		t.Fatalf("exit %d state %q", res.Exit, res.Run.State)
	}
	body, err := os.ReadFile(filepath.Join(l.opts.Out, "errors", "Campaign.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "\n2,"+sfID("701000000000Rb2")+",") {
		t.Fatalf("errors file %q", body)
	}
	if o := res.Report.object("records", 1, "Campaign"); o == nil || o.Loaded != 1 || len(o.Failed) != 1 {
		t.Fatalf("campaign %+v", o)
	}
}

func TestReportMarkdownSections(t *testing.T) {
	r := newReport()
	r.Run, r.Tenant, r.State = "run-1", "t", "complete"
	o := newObjectCounts("records", 1, "Contact")
	o.InputRows, o.Loaded, o.Failed["REQUIRED_FIELD_MISSING"] = 5, 4, 1
	o.IgnoredColumns = []string{"Legacy_Number__c"}
	o.PrefixNotAdopted = "prefix-mixed"
	o.Warnings[codePrefixNotAdopted] = 1
	o.Unresolved["CreatedById"], o.FirstRows[codeUnresolved+":CreatedById"] = 2, []int64{1, 3}
	o.Warnings[codeOwnerNoRead] = 1
	refs := newObjectCounts("references", 2, "Contact")
	refs.InputRows, refs.Loaded = 5, 5
	refs.Deferred["ReportsToId"], refs.Unresolved["ReportsToId"] = 3, 1
	r.Objects = []ObjectCounts{o, refs}
	r.Users.CreatedUsers = []CreatedUser{{ID: "005000000000001AAA", SourceID: "005000000000002AAA"}}
	md := renderMarkdown(r)
	idx := func(s string) int {
		i := strings.Index(md, s)
		if i < 0 {
			t.Fatalf("no %q in\n%s", s, md)
		}
		return i
	}
	if !(idx("## Failures") < idx("## Warnings") && idx("## Warnings") < idx("## Created users to review") && idx("## Created users to review") < idx("## Counts")) {
		t.Fatalf("section order\n%s", md)
	}
	warnings := md[idx("## Warnings"):idx("## Created users to review")]
	for _, s := range []string{"REQUIRED_FIELD_MISSING", "errors/Contact.csv"} {
		if !strings.Contains(md[idx("## Failures"):idx("## Warnings")], s) {
			t.Fatalf("failures lack %q\n%s", s, md)
		}
	}
	for _, s := range []string{"computed-value-dropped", "Legacy_Number__c", "prefix-not-adopted", "prefix-mixed",
		"substituted with the acting user", "owner-no-read", "reference-unresolved", "ReportsToId"} {
		if !strings.Contains(warnings, s) {
			t.Fatalf("warnings lack %q\n%s", s, warnings)
		}
	}
	if strings.Contains(warnings, "deferred") {
		t.Fatalf("deferred values listed as a warning\n%s", warnings)
	}
	if !strings.Contains(md[idx("## Counts"):], "deferred") {
		t.Fatalf("deferred values not noted\n%s", md)
	}
	if !strings.Contains(md[idx("## Created users to review"):idx("## Counts")], "005000000000001AAA") {
		t.Fatalf("created user not listed\n%s", md)
	}
}
