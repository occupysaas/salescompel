package dryrun

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"salescompel/internal/duplicates"
	"slices"
	"strings"
	"testing"
	"time"

	"salescompel/internal/bundle"
	"salescompel/internal/fieldtype"
	"salescompel/internal/formula"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/metadeploy"
)

var testMeta = Meta{Now: time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC), Version: "v0", Tenant: "acme-tenant", MetadataGiven: true}

func item(area, typ, name string, class Class, sev Severity, code string) Item {
	return Item{Area: area, Type: typ, Name: name, Classification: class, Severity: sev, Code: code, Message: Codes[code]}
}

func TestVerdict(t *testing.T) {
	info := item("data", "Object", "Account", Supported, Info, "")
	for _, tc := range []struct {
		name    string
		items   []Item
		verdict string
		exit    int
	}{
		{"invalid", []Item{info, item("bundle", "", "x", Invalid, Blocker, "csv-malformed"), item("data", "Field", "A.b", Absent, Blocker, "field-absent")}, "invalid", 3},
		{"blocker", []Item{info, item("data", "Field", "A.b", Absent, Blocker, "field-absent")}, "blocked", 2},
		{"warning", []Item{info, item("file", "Binary", "binaries", Inaccessible, Warning, "file-orphan")}, "readyWithWarnings", 0},
		{"info", []Item{info}, "ready", 0},
	} {
		r := Build(tc.items, testMeta)
		if r.Verdict != tc.verdict || r.ExitCode() != tc.exit {
			t.Errorf("%s: verdict %q exit %d", tc.name, r.Verdict, r.ExitCode())
		}
	}
}

func TestCountsKeysAlwaysPresent(t *testing.T) {
	r := Build([]Item{item("bundle", "", "x", Invalid, Blocker, "csv-malformed"), item("data", "Object", "A", Supported, Info, "")}, testMeta)
	want := map[string]int{"supported": 1, "storedNotEnforced": 0, "absent": 0, "inaccessible": 0, "unsupported": 0, "invalid": 1, "blocker": 1, "warning": 0, "info": 1}
	if len(r.Counts) != len(want) {
		t.Fatalf("counts = %v", r.Counts)
	}
	for k, v := range want {
		if got, ok := r.Counts[k]; !ok || got != v {
			t.Errorf("counts[%s] = %d (%v), want %d", k, got, ok, v)
		}
	}
	if r.Format != "salescompel-dry-run-report" || r.Version != 1 || r.GeneratedAt != "2026-12-07T10:00:00Z" || r.SalesCompelVersion != "v0" || r.Tenant != "acme-tenant" {
		t.Fatalf("header = %+v", r)
	}
}

func TestMetadataMissingCapsVerdict(t *testing.T) {
	m := testMeta
	m.MetadataGiven = false
	r := Build([]Item{item("data", "Object", "Account", Supported, Info, "")}, m)
	var got []Item
	for _, it := range r.Items {
		if it.Code == "metadata-missing" {
			got = append(got, it)
		}
	}
	if len(got) != 1 || got[0].Area != "metadata" || got[0].Classification != Absent || got[0].Severity != Warning {
		t.Fatalf("items = %+v", r.Items)
	}
	if r.Verdict != "readyWithWarnings" || r.ExitCode() != 0 {
		t.Fatalf("verdict = %s", r.Verdict)
	}
	if again := Build([]Item{item("data", "Object", "Account", Supported, Info, "")}, testMeta); again.Verdict != "ready" {
		t.Fatalf("metadata given: verdict = %s", again.Verdict)
	}
}

func sample() []Item {
	one, two := 1, 2
	return []Item{
		{Area: "file", Type: "Binary", Name: "binaries", Classification: Inaccessible, Severity: Warning, Code: "file-orphan", Rows: &one},
		item("data", "Object", "Account", Supported, Info, ""),
		item("data", "Field", "Account.Zed__c", Absent, Blocker, "field-absent"),
		item("data", "Field", "Account.Abc__c", Absent, Blocker, "field-absent"),
		item("metadata", "ApexClass", "Foo", Unsupported, Blocker, "apex-not-run"),
		{Area: "bundle", Name: "a.csv", Classification: Invalid, Severity: Blocker, Code: "csv-malformed", Lines: []int{2, 3}},
		{Area: "metadata", Type: "Flow", Name: "F", Classification: StoredNotEnforced, Severity: Warning, Code: "flow-inactive", Rows: &two},
	}
}

func TestDeterministic(t *testing.T) {
	render := func(items []Item) string {
		var b bytes.Buffer
		if err := Build(items, testMeta).WriteJSON(&b); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	base := render(sample())
	rev := sample()
	slices.Reverse(rev)
	rot := append(sample()[3:], sample()[:3]...)
	if render(rev) != base || render(rot) != base {
		t.Fatal("output depends on item order")
	}
	r := Build(sample(), testMeta)
	var order []string
	for _, it := range r.Items {
		order = append(order, it.Area+"/"+it.Name)
	}
	want := []string{"bundle/a.csv", "metadata/Foo", "data/Account.Abc__c", "data/Account.Zed__c", "metadata/F", "file/binaries", "data/Account"}
	if !slices.Equal(order, want) {
		t.Fatalf("order = %v", order)
	}
	b2 := strings.Replace(base, "2026-12-07T10:00:00Z", "X", 1)
	later := testMeta
	later.Now = later.Now.Add(time.Hour)
	var lb bytes.Buffer
	Build(sample(), later).WriteJSON(&lb)
	if strings.Replace(lb.String(), "2026-12-07T11:00:00Z", "X", 1) != b2 {
		t.Fatal("only generatedAt may differ")
	}
}

func TestShareable(t *testing.T) {
	r := Build(sample(), testMeta)
	want := map[string]int{"field-absent": 2, "apex-not-run": 1, "csv-malformed": 1, "flow-inactive": 1, "file-orphan": 1}
	if len(r.Shareable) != len(want) {
		t.Fatalf("shareable = %v", r.Shareable)
	}
	for k, v := range want {
		if r.Shareable[k] != v {
			t.Errorf("shareable[%s] = %d, want %d", k, r.Shareable[k], v)
		}
	}
	raw, _ := json.Marshal(r.Shareable)
	for _, s := range []string{"acme-tenant", "Account", "Foo", "a.csv"} {
		if strings.Contains(string(raw), s) {
			t.Errorf("shareable contains %q: %s", s, raw)
		}
	}
}

func TestShareableNames(t *testing.T) {
	r := Build([]Item{
		item("data", "Object", "Case", Absent, Blocker, "object-absent"),
		item("metadata", "CustomObject", "Case", StoredNotEnforced, Warning, "object-absent"),
		item("data", "Object", "Secret_Project__c", Absent, Blocker, "object-absent"),
		item("data", "Object", "acme__Thing__c", Absent, Blocker, "object-absent"),
		item("metadata", "WaveDashboard", "Pipeline_Board", StoredNotEnforced, Blocker, "type-not-reviewed"),
		item("metadata", "ApexClass", "Foo", Unsupported, Blocker, "apex-not-run"),
		item("data", "Object", "Asset", Absent, Info, "object-absent-empty"),
	}, testMeta)
	want := map[string]map[string]int{"object-absent": {"Case": 2}, "type-not-reviewed": {"WaveDashboard": 1}}
	got, _ := json.Marshal(r.ShareableNames)
	exp, _ := json.Marshal(want)
	if string(got) != string(exp) {
		t.Fatalf("shareableNames = %s, want %s", got, exp)
	}
	var md bytes.Buffer
	if err := r.WriteMarkdown(&md, ""); err != nil {
		t.Fatal(err)
	}
	share := md.String()[strings.Index(md.String(), "## Share this summary"):]
	for _, s := range []string{"Secret", "acme", "Pipeline_Board", "Foo", "Asset"} {
		if strings.Contains(share, s) {
			t.Errorf("share block contains %q:\n%s", s, share)
		}
	}
	if !strings.Contains(share, `"WaveDashboard": 1`) {
		t.Errorf("share block lacks standard names:\n%s", share)
	}
}

func TestProblemItems(t *testing.T) {
	got := ProblemItems([]bundle.Problem{
		{Code: "csv-malformed", Path: "data/A.csv", Message: "A.csv: bad", Rows: []int{4}},
		{Code: "size-limit", Path: "metadata/x.xml", Message: "too big"},
		{Code: "folder-unknown", Path: "misc/x", Message: "misc/x: outside"},
		{Code: "input-empty", Path: "dir", Message: "dir: empty"},
	})
	if len(got) != 4 {
		t.Fatalf("items = %+v", got)
	}
	a, b, c, d := got[0], got[1], got[2], got[3]
	if a.Area != "data" || a.Classification != Invalid || a.Severity != Blocker || a.Code != "csv-malformed" || a.Message != "A.csv: bad" || !slices.Equal(a.Lines, []int{4}) {
		t.Errorf("csv item = %+v", a)
	}
	if b.Area != "bundle" || b.Classification != Invalid || b.Severity != Blocker {
		t.Errorf("size item = %+v", b)
	}
	if c.Classification != Unsupported || c.Severity != Warning || c.Code != "folder-unknown" || c.Area != "bundle" {
		t.Errorf("folder item = %+v", c)
	}
	if d.Classification != Invalid || d.Code != "input-empty" || d.Area != "bundle" {
		t.Errorf("empty item = %+v", d)
	}
}

func TestMarkdownSections(t *testing.T) {
	r := Build(sample(), testMeta)
	var b bytes.Buffer
	if err := r.WriteMarkdown(&b, "abc123"); err != nil {
		t.Fatal(err)
	}
	md := b.String()
	last := -1
	for _, h := range []string{"## Blockers", "## Invalid input", "## Warnings", "## Supported", "## Share this summary"} {
		i := strings.Index(md, h)
		if i < 0 || i < last {
			t.Fatalf("heading %q at %d after %d in:\n%s", h, i, last, md)
		}
		last = i
	}
	link := "https://github.com/occupysaas/salescompel/blob/abc123/docs/migration/dry-run-codes.md#apex-not-run"
	if !strings.Contains(md, link) {
		t.Fatalf("no blocker link %s in:\n%s", link, md)
	}
	b.Reset()
	r.WriteMarkdown(&b, "")
	if !strings.Contains(b.String(), "/blob/main/docs/migration/dry-run-codes.md#field-absent") {
		t.Fatalf("no main link in:\n%s", b.String())
	}
	clean := Build([]Item{item("data", "Object", "Account", Supported, Info, "")}, testMeta)
	b.Reset()
	clean.WriteMarkdown(&b, "")
	if strings.Contains(b.String(), "## Invalid input") || !strings.Contains(b.String(), "ready") {
		t.Fatalf("clean report:\n%s", b.String())
	}
}

func TestSupportedCollapses(t *testing.T) {
	three, four := 3, 4
	items := []Item{
		{Area: "data", Type: "Object", Name: "Account", Classification: Supported, Severity: Info, Rows: &three},
		{Area: "data", Type: "Object", Name: "Contact", Classification: Supported, Severity: Info, Rows: &four},
		{Area: "metadata", Type: "CustomField", Name: "Account.A__c", Classification: Supported, Severity: Info},
		{Area: "metadata", Type: "CustomField", Name: "Account.B__c", Classification: Supported, Severity: Info},
	}
	var b bytes.Buffer
	Build(items, testMeta).WriteMarkdown(&b, "")
	md := b.String()
	if strings.Contains(md, "Account.A__c") || !strings.Contains(md, "2 CustomField") || !strings.Contains(md, "2 Object") || !strings.Contains(md, "7 rows") {
		t.Fatalf("markdown:\n%s", md)
	}
}

// --- end-to-end fixture, no database ---

func loadSnapshot(t *testing.T) metadata.Snapshot {
	t.Helper()
	raw, err := os.ReadFile("testdata/snapshot.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Objects []struct {
			Name   string
			Fields []struct {
				Name             string
				Kind             fieldtype.Kind
				Length           int
				Precision, Scale int
				Restricted       bool
				Values           []string
			}
		}
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	var snap metadata.Snapshot
	for _, o := range f.Objects {
		obj := metadata.Object{Name: o.Name}
		for _, x := range o.Fields {
			fd := metadata.Field{Column: x.Name, Name: x.Name, Length: x.Length, Precision: x.Precision, Scale: x.Scale, RestrictedPicklist: x.Restricted, Options: metadata.Options{Kind: x.Kind}}
			for _, v := range x.Values {
				fd.PicklistValues = append(fd.PicklistValues, metadata.PicklistValue{Value: v, Active: true})
			}
			obj.Fields = append(obj.Fields, fd)
		}
		snap.Objects = append(snap.Objects, obj)
	}
	return snap
}

func writeZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, body := range files {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

// runFixture runs the pipeline on dir/input.zip and the optional
// dir/metadata.zip with snap as the catalog, without a database.
func runFixture(t *testing.T, dir string, snap metadata.Snapshot) Report {
	t.Helper()
	zipPath := ""
	if _, err := os.Stat(filepath.Join(dir, "metadata.zip")); err == nil {
		zipPath = filepath.Join(dir, "metadata.zip")
	}
	return runInputs(t, []string{filepath.Join(dir, "input.zip")}, zipPath, "", snap)
}

// runInputs runs the pipeline on the input paths and an optional metadata
// ZIP with snap as the catalog, without a database. Its stand-in for
// metadeploy.Check follows the engine's rules for fields and objects: custom
// and existing objects and plain fields are applied, formula, stored-only
// types and fields of objects the catalog lacks are stored, and an unknown
// field type fails.
func runInputs(t *testing.T, inputs []string, metadataZip, namespace string, snap metadata.Snapshot) Report {
	t.Helper()
	in, err := bundle.Open(inputs, bundle.DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	data := in.Metadata
	if metadataZip != "" {
		if data, err = os.ReadFile(metadataZip); err != nil {
			t.Fatal(err)
		}
	}
	var cr metadeploy.CheckResult
	var code []mdapi.Component
	if len(data) > 0 {
		var rest []byte
		if rest, code, err = SplitCode(data); err != nil {
			cr.ErrorMessage = err.Error()
		} else if a, err := mdapi.ReadZip(rest, mdapi.DefaultLimits); err != nil {
			cr.ErrorMessage = err.Error()
		} else {
			cs, failures, invalid := metadeploy.Components(a)
			cr.ErrorMessage = invalid
			for _, c := range cs {
				cr.Components = append(cr.Components, stubCheck(c, snap))
			}
			for _, m := range failures {
				cr.Components = append(cr.Components, metadeploy.Checked{Component: mdapi.Component{Type: m.ComponentType, FullName: m.FullName, FileName: m.FileName}, Outcome: metadeploy.OutcomeFailed, Messages: []mdapi.DeployMessage{m}})
			}
		}
	}
	given := len(data) > 0 || cr.ErrorMessage != ""
	hasData := func(object string) bool {
		found := false
		for name, f := range in.Objects {
			if strings.EqualFold(name, object) {
				f.Rows(func(int, []string) error { found = true; return errors.New("stop") })
			}
		}
		return found
	}
	view := ClassifyMetadata(cr, code, namespace, hasData)
	target := Target{Catalog: snap, Meta: view}
	merged := target.ruleSnapshot()
	target.compileRules(&merged)
	items := ProblemItems(in.Problems)
	items = append(items, view.Items...)
	items = append(items, ClassifyData(in, Target{Catalog: snap, Meta: view}, given)...)
	items = append(items, ClassifyFiles(in)...)
	return Build(items, Meta{Now: testMeta.Now, Version: "v0", Tenant: "acme-tenant", Inputs: in.Sources, MetadataGiven: given})
}

func stubCheck(c mdapi.Component, snap metadata.Snapshot) metadeploy.Checked {
	out := metadeploy.Checked{Component: c, Outcome: metadeploy.OutcomeStored}
	inCatalog := func(name string) bool { _, ok := catalogObject(snap, name); return ok }
	switch c.Type {
	case "CustomObject":
		if inCatalog(c.FullName) || strings.HasSuffix(c.FullName, "__c") {
			out.Outcome = metadeploy.OutcomeApplied
		}
	case "CustomField":
		typ := c.Node.Value("type")
		kind := map[string]string{"Summary": "RollupSummary", "Location": "Geolocation", "Html": "RichTextArea", "URL": "Url"}[typ]
		if kind == "" {
			kind = typ
		}
		k, err := fieldtype.ParseKind(kind)
		switch {
		case err != nil:
			out.Outcome = metadeploy.OutcomeFailed
			out.Messages = []mdapi.DeployMessage{{ComponentType: "CustomObject", FullName: c.Parent, FileName: c.FileName,
				Problem: "Error parsing file: '" + typ + "' is not a valid value for the enum 'FieldType'"}}
		case !inCatalog(c.Parent) && !strings.HasSuffix(c.Parent, "__c"):
			// missing standard objects keep their fields as text
		case c.Node.Child("formula") != nil:
			// the deploy check applies a formula the engine accepts (Plan 61)
			d := formula.FieldDefinition{Name: c.Node.Value("fullName"), Label: c.Node.Value("label"), Source: c.Node.Value("formula"), ReturnType: typ, BlankAsZero: true}
			if len(formula.CheckField(&snap, c.Parent, d)) == 0 {
				out.Outcome = metadeploy.OutcomeApplied
			}
		case !k.Stored():
			out.Outcome = metadeploy.OutcomeApplied
		}
	case "DuplicateRule":
		// the deploy check applies a rule it can run (Plan 77)
		if r, err := duplicates.ParseDuplicateRule(c.FullName, c.Node); err == nil && r.Unsupported == "" && inCatalog(r.Object) {
			out.Outcome = metadeploy.OutcomeApplied
		} else if err == nil && r.Unsupported != "" {
			out.Messages = []mdapi.DeployMessage{{ProblemType: "Info", Problem: "Stored by SalesCompel and returned on retrieve; not applied. " + r.Unsupported}}
		}
	case "MatchingRule", "MatchingRules":
		if _, err := duplicates.ParseMatchingRules(c.FullName, c.Node); err == nil && inCatalog(c.FullName) {
			out.Outcome = metadeploy.OutcomeApplied
		}
	}
	return out
}

func TestNoValuesLeak(t *testing.T) {
	const sentinel = "SENTINEL-7f3a"
	dir := t.TempDir()
	writeZip(t, filepath.Join(dir, "input.zip"), map[string]string{
		"Account.csv":                 "Id,Name,AnnualRevenue\n001000000000001," + sentinel + "," + sentinel + "\n",
		"Attachment.csv":              "Id,Name\n00P000000000001," + sentinel + ".txt\n",
		"Attachments/00P000000000001": sentinel,
		"Attachments/00P000000000002": sentinel,
	})
	writeZip(t, filepath.Join(dir, "metadata.zip"), map[string]string{
		"package.xml":              `<?xml version="1.0" encoding="UTF-8"?><Package xmlns="http://soap.sforce.com/2006/04/metadata"><types><members>Account</members><name>CustomObject</name></types><version>60.0</version></Package>`,
		"objects/Account.object":   `<?xml version="1.0" encoding="UTF-8"?><CustomObject xmlns="http://soap.sforce.com/2006/04/metadata"><description>` + sentinel + `</description></CustomObject>`,
		"classes/Foo.cls":          "public class Foo { String s = '" + sentinel + "'; }",
		"classes/Foo.cls-meta.xml": `<?xml version="1.0" encoding="UTF-8"?><ApexClass xmlns="http://soap.sforce.com/2006/04/metadata"><apiVersion>60.0</apiVersion><status>Active</status></ApexClass>`,
	})
	r := runFixture(t, dir, loadSnapshot(t))
	var j, m bytes.Buffer
	if err := r.WriteJSON(&j); err != nil {
		t.Fatal(err)
	}
	if err := r.WriteMarkdown(&m, ""); err != nil {
		t.Fatal(err)
	}
	for _, out := range []string{j.String(), m.String()} {
		if strings.Contains(out, sentinel) {
			t.Fatalf("output contains the sentinel:\n%s", out)
		}
	}
	for _, code := range []string{"value-rejected", "file-orphan", "apex-not-run"} {
		if r.Shareable[code] == 0 {
			t.Errorf("fixture did not exercise %s: %v", code, r.Shareable)
		}
	}
}
