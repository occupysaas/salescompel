package dryrun

import (
	"io"
	"salescompel/internal/metadeploy"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/bundle"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

func csvInput(files map[string]string) *bundle.Input {
	in := &bundle.Input{Kind: bundle.KindCSV, Objects: map[string]*bundle.ObjectFile{}, Binaries: map[string]bundle.Entry{}}
	for name, body := range files {
		in.Objects[name] = &bundle.ObjectFile{Name: name, Parts: []bundle.Entry{csvEntry(name+".csv", body)}}
	}
	return in
}

func csvEntry(path, body string) bundle.Entry {
	return bundle.Entry{Path: path, Size: int64(len(body)), Open: func() (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader(body)), nil
	}}
}

func accountSnapshot() metadata.Snapshot {
	f := func(name string, k fieldtype.Kind) metadata.Field {
		return metadata.Field{Name: name, Options: metadata.Options{Kind: k}}
	}
	name := f("Name", fieldtype.Text)
	name.Length = 255
	rating := f("Rating", fieldtype.Picklist)
	rating.RestrictedPicklist = true
	for _, v := range []string{"Hot", "Warm", "Cold"} {
		rating.PicklistValues = append(rating.PicklistValues, metadata.PicklistValue{Value: v, Active: true})
	}
	rating.PicklistValues = append(rating.PicklistValues, metadata.PicklistValue{Value: "Frozen", Active: false})
	rev := f("AnnualRevenue", fieldtype.Currency)
	rev.Precision, rev.Scale = 18, 2
	return metadata.Snapshot{Objects: []metadata.Object{{Name: "Account", Fields: []metadata.Field{
		f("Id", fieldtype.Id), name, rating, rev, f("Founded__c", fieldtype.Date),
	}}}}
}

func target() Target {
	return Target{Catalog: accountSnapshot(), Meta: MetadataView{Objects: map[string]FieldSet{}, Computed: map[string]bool{}, Package: map[string]bool{}, StoredObjects: map[string]bool{}}}
}

func withCode(items []Item, code string) []Item {
	var out []Item
	for _, it := range items {
		if it.Code == code {
			out = append(out, it)
		}
	}
	return out
}

func TestHeaderCaseInsensitive(t *testing.T) {
	items := ClassifyData(csvInput(map[string]string{"Account": "ID,NAME,RATING\n001000000000001,A,Hot\n001000000000002,B,\n"}), target(), false)
	var obj []Item
	for _, it := range items {
		if it.Type == "Object" {
			obj = append(obj, it)
		}
		if it.Code == "field-absent" || it.Severity == Blocker {
			t.Fatalf("unexpected %+v", it)
		}
	}
	if len(obj) != 1 || obj[0].Classification != Supported || obj[0].Severity != Info || obj[0].Rows == nil || *obj[0].Rows != 2 {
		t.Fatalf("object = %+v", obj)
	}
}

func TestObjectAbsent(t *testing.T) {
	items := ClassifyData(csvInput(map[string]string{"Case": "Id\n1\n2\n"}), target(), false)
	if len(items) != 1 || items[0].Code != "object-absent" || items[0].Severity != Blocker || *items[0].Rows != 2 {
		t.Fatalf("items = %+v", items)
	}
	items = ClassifyData(csvInput(map[string]string{"Case": "Id\n"}), target(), false)
	if len(items) != 1 || items[0].Code != "object-absent-empty" || items[0].Severity != Info || *items[0].Rows != 0 {
		t.Fatalf("items = %+v", items)
	}
	items = ClassifyData(csvInput(map[string]string{"Case": "\n"}), target(), false)
	if len(items) != 1 || items[0].Code != "object-absent-empty" {
		t.Fatalf("items = %+v", items)
	}
}

func TestObjectCreatedByMetadata(t *testing.T) {
	tg := target()
	tg.Meta.Objects["thing__c"] = FieldSet{"size__c": {Type: "Number", Precision: 5}}
	items := ClassifyData(csvInput(map[string]string{"Thing__c": "Id,Size__c\n1,12\n"}), tg, true)
	if len(withCode(items, "object-absent")) != 0 || items[0].Classification != Supported || items[0].Type != "Object" {
		t.Fatalf("items = %+v", items)
	}
	for _, it := range items {
		if it.Severity == Blocker || it.Severity == Warning {
			t.Fatalf("unexpected %+v", it)
		}
	}
}

func TestFieldAbsent(t *testing.T) {
	items := ClassifyData(csvInput(map[string]string{"Account": "Id,Unknown__c\n001000000000001,x\n"}), target(), false)
	got := withCode(items, "field-absent")
	if len(got) != 1 || got[0].Severity != Blocker || got[0].Classification != Absent || got[0].Name != "Account.Unknown__c" {
		t.Fatalf("items = %+v", items)
	}
}

func TestSystemField(t *testing.T) {
	items := ClassifyData(csvInput(map[string]string{"Account": "Id,CreatedDate,OwnerId\n,,\n"}), target(), false)
	if got := withCode(items, "system-field"); len(got) != 3 || got[0].Classification != Supported || got[0].Severity != Info {
		t.Fatalf("items = %+v", items)
	}
}

func TestComputedColumn(t *testing.T) {
	tg := target()
	tg.Meta.Objects["account"] = FieldSet{"calc__c": {Type: "Text"}}
	tg.Meta.Computed["account.calc__c"] = true
	items := ClassifyData(csvInput(map[string]string{"Account": "Id,Calc__c\n,x\n"}), tg, true)
	got := withCode(items, "computed-value-dropped")
	if len(got) != 1 || got[0].Severity != Info || got[0].Classification != StoredNotEnforced || len(withCode(items, "value-rejected")) != 0 {
		t.Fatalf("items = %+v", items)
	}
}

func TestFieldNotExported(t *testing.T) {
	tg := target()
	tg.Meta.Objects["account"] = FieldSet{"secret__c": {Name: "Secret__c", Type: "Text", Length: 10}}
	csv := csvInput(map[string]string{"Account": "Id,Name\n,a\n"})
	got := withCode(ClassifyData(csv, tg, true), "field-not-exported")
	if len(got) != 1 || got[0].Severity != Warning || got[0].Classification != Inaccessible || got[0].Name != "Account.Secret__c" {
		t.Fatalf("items = %+v", got)
	}
	if len(withCode(ClassifyData(csv, tg, false), "field-not-exported")) != 0 {
		t.Fatal("reported without metadata")
	}
}

func TestValueRejected(t *testing.T) {
	var b strings.Builder
	b.WriteString("Id,Name,Rating,Founded__c\n")
	for i := 1; i <= 8; i++ {
		date, rating, name := "2026-01-02", "Hot", "n"
		switch i {
		case 3, 7:
			date = "2026-13-40"
		case 5:
			rating = "Lukewarm"
		case 6:
			name = strings.Repeat("x", 256)
		}
		b.WriteString("001000000000001," + name + "," + rating + "," + date + "\n")
	}
	items := ClassifyData(csvInput(map[string]string{"Account": b.String()}), target(), false)
	got := withCode(items, "value-rejected")
	want := map[string][]int{"Account.Founded__c": {3, 7}, "Account.Rating": {5}, "Account.Name": {6}}
	if len(got) != 3 {
		t.Fatalf("items = %+v", items)
	}
	for _, it := range got {
		if !slices.Equal(it.Lines, want[it.Name]) || it.Severity != Blocker || it.Classification != Absent || strings.Contains(it.Message, "Lukewarm") {
			t.Fatalf("item = %+v", it)
		}
	}
	if got[0].Message == "" || !strings.Contains(findByName(got, "Account.Founded__c").Message, "2 values") {
		t.Fatalf("message = %q", got[0].Message)
	}
}

func findByName(items []Item, name string) Item {
	for _, it := range items {
		if it.Name == name {
			return it
		}
	}
	return Item{}
}

func TestValueLinesCapAtFive(t *testing.T) {
	body := "Id,Founded__c\n" + strings.Repeat("001000000000001,bad\n", 9)
	got := withCode(ClassifyData(csvInput(map[string]string{"Account": body}), target(), false), "value-rejected")
	if len(got) != 1 || !slices.Equal(got[0].Lines, []int{1, 2, 3, 4, 5}) || !strings.Contains(got[0].Message, "9 values") {
		t.Fatalf("items = %+v", got)
	}
}

func TestInactivePicklistAccepted(t *testing.T) {
	items := ClassifyData(csvInput(map[string]string{"Account": "Id,Rating\n,Frozen\n"}), target(), false)
	if len(withCode(items, "value-rejected")) != 0 || len(withCode(items, "value-unlisted")) != 0 {
		t.Fatalf("items = %+v", items)
	}
	tg := target()
	tg.Meta.Objects["account"] = FieldSet{"tier__c": {Type: "Picklist", Values: []string{"A", "B"}, Inactive: []string{"B"}, Restricted: true}}
	items = ClassifyData(csvInput(map[string]string{"Account": "Id,Tier__c\n,B\n,C\n"}), tg, true)
	if got := withCode(items, "value-rejected"); len(got) != 1 || !slices.Equal(got[0].Lines, []int{2}) {
		t.Fatalf("items = %+v", items)
	}
}

func TestUnrestrictedPicklist(t *testing.T) {
	tg := target()
	tg.Meta.Objects["account"] = FieldSet{"tier__c": {Type: "Picklist", Values: []string{"A"}}}
	items := ClassifyData(csvInput(map[string]string{"Account": "Id,Tier__c\n,A\n,Z\n"}), tg, true)
	got := withCode(items, "value-unlisted")
	if len(got) != 1 || got[0].Severity != Info || !slices.Equal(got[0].Lines, []int{2}) || len(withCode(items, "value-rejected")) != 0 {
		t.Fatalf("items = %+v", items)
	}
}

func TestPackageColumnsInfo(t *testing.T) {
	tg := target()
	tg.Meta.Package["acme"] = true
	items := ClassifyData(csvInput(map[string]string{"Account": "Id,acme__Score__c,other__Score__c\n,1,2\n"}), tg, true)
	if got := withCode(items, "package-column"); len(got) != 1 || got[0].Severity != Info {
		t.Fatalf("items = %+v", items)
	}
	if got := withCode(items, "field-absent"); len(got) != 1 || got[0].Name != "Account.other__Score__c" {
		t.Fatalf("items = %+v", items)
	}
}

func TestManifestInaccessible(t *testing.T) {
	in := csvInput(nil)
	in.Manifest = &bundle.Manifest{Inaccessible: []bundle.InaccessibleEntry{{Object: "Account", Field: "Secret__c", Reason: "no permission"}}}
	got := withCode(ClassifyData(in, target(), false), "extractor-inaccessible")
	if len(got) != 1 || got[0].Severity != Warning || got[0].Classification != Inaccessible || got[0].Name != "Account.Secret__c" {
		t.Fatalf("items = %+v", got)
	}
}

func TestStructuralProblemSkipsValueChecks(t *testing.T) {
	// The row with a missing cell is a CSV problem; value checks are skipped
	// but the object is still classified.
	items := ClassifyData(csvInput(map[string]string{"Account": "Id,Founded__c\n,bad\n,bad,extra\n"}), target(), false)
	if len(withCode(items, "value-rejected")) != 0 || len(items) == 0 || items[0].Type != "Object" {
		t.Fatalf("items = %+v", items)
	}
}

func TestStoredWholeObjectWithRowsIsOneBlocker(t *testing.T) {
	obj := stored(t, "CustomObject", "Case", "<CustomObject/>")
	v := ClassifyMetadata(metadeploy.CheckResult{Components: []metadeploy.Checked{obj}}, nil, "", func(string) bool { return true })
	if n := count(v.Items, "CustomObject", "object-absent", Warning); n != 1 || !v.StoredObjects["case"] {
		t.Fatalf("items = %v stored = %v", codes(v.Items), v.StoredObjects)
	}
	tg := Target{Catalog: accountSnapshot(), Meta: v}
	items := ClassifyData(csvInput(map[string]string{"Case": "Id,Subject\n1,a\n2,b\n"}), tg, true)
	if len(items) != 1 || items[0].Code != "object-absent" || items[0].Severity != Blocker || *items[0].Rows != 2 {
		t.Fatalf("items = %+v", items)
	}
	items = ClassifyData(csvInput(map[string]string{"Case": "Id\n"}), tg, true)
	if len(items) != 1 || items[0].Code != "object-absent-empty" || items[0].Severity != Info {
		t.Fatalf("items = %+v", items)
	}
}

func TestObjectKnownOnlyThroughChildrenIsAbsent(t *testing.T) {
	f := stored(t, "CustomField", "Case.Foo__c", "<fields><fullName>Foo__c</fullName><type>Text</type><length>5</length></fields>")
	v := ClassifyMetadata(metadeploy.CheckResult{Components: []metadeploy.Checked{f}}, nil, "", nil)
	tg := Target{Catalog: accountSnapshot(), Meta: v}
	items := ClassifyData(csvInput(map[string]string{"Case": "Id,Foo__c\n1,a\n"}), tg, true)
	if len(items) != 1 || items[0].Code != "object-absent" || items[0].Severity != Blocker {
		t.Fatalf("items = %+v", items)
	}
}

func TestAppliedObjectIsNotStoredOnly(t *testing.T) {
	obj := stored(t, "CustomObject", "Thing__c", "<CustomObject/>")
	obj.Outcome = metadeploy.OutcomeApplied
	v := ClassifyMetadata(metadeploy.CheckResult{Components: []metadeploy.Checked{obj}}, nil, "", nil)
	items := ClassifyData(csvInput(map[string]string{"Thing__c": "Id\n1\n"}), Target{Catalog: accountSnapshot(), Meta: v}, true)
	if len(items) == 0 || items[0].Classification != Supported {
		t.Fatalf("items = %+v", items)
	}
}

func TestPackageObject(t *testing.T) {
	tg := target()
	tg.Meta.Package["acme"] = true
	items := ClassifyData(csvInput(map[string]string{"acme__Thing__c": "Id,Name\n1,a\n"}), tg, true)
	if len(items) != 1 || items[0].Code != "package-object" || items[0].Classification != Unsupported || items[0].Severity != Info || *items[0].Rows != 1 {
		t.Fatalf("items = %+v", items)
	}
}

// A CSV file that cannot be read in full is reported as invalid input, for an
// object the target has and for one it lacks.
func TestUnreadableCSVIsInvalid(t *testing.T) {
	for _, tc := range []struct{ object, body, code string }{
		{"Account", "Id,Name,Rating\n001000000000001,A\n", "csv-malformed"},
		{"Account", "Id,Name\n001000000000001,\"A\n", "csv-malformed"},
		{"Account", "Id,Name\n001000000000001,Caf\xe9\n", "encoding-not-utf8"},
		{"Case", "Id,Subject\n500000000000001,\"x\n", "csv-malformed"},
	} {
		items := withCode(ClassifyData(csvInput(map[string]string{tc.object: tc.body}), target(), false), tc.code)
		if len(items) != 1 || items[0].Classification != Invalid || items[0].Severity != Blocker || items[0].Area != "data" || len(items[0].Lines) != 1 {
			t.Errorf("%s %q: items = %+v", tc.object, tc.body, items)
		}
	}
}

func TestInaccessibleAreas(t *testing.T) {
	in := &bundle.Input{}
	in.Manifest = &bundle.Manifest{Inaccessible: []bundle.InaccessibleEntry{
		{Area: "metadata", Type: "ApexClass", Name: "X", Reason: "r"},
		{Area: "metadata"},
		{Area: "files", Object: "Attachment", Count: 3},
		{Object: "Account", Field: "F"},
		{Area: "data", Object: "Case"},
		{Object: "Lead"},
	}}
	got := withCode(ClassifyData(in, target(), false), "extractor-inaccessible")
	if len(got) != 6 {
		t.Fatalf("got %d items", len(got))
	}
	type k struct{ a, t, n string }
	want := []k{{"metadata", "ApexClass", "X"}, {"metadata", "Metadata", ""}, {"files", "Attachment", ""}, {"data", "Field", "Account.F"}, {"data", "Object", "Case"}, {"data", "Field", "Lead"}}
	for i, w := range want {
		g := got[i]
		if (k{g.Area, g.Type, g.Name}) != w || g.Severity != Warning || g.Classification != Inaccessible {
			t.Errorf("item %d = %+v, want %+v", i, g, w)
		}
	}
	if got[2].Rows == nil || *got[2].Rows != 3 {
		t.Errorf("files rows = %v", got[2].Rows)
	}
}

func TestDryRunIdColumnMissing(t *testing.T) {
	without := ClassifyData(csvInput(map[string]string{"Account": "Name\nAcme\n"}), target(), false)
	got := withCode(without, "id-column-missing")
	if len(got) != 1 || got[0].Severity != Warning || got[0].Name != "Account.Id" {
		t.Fatalf("%+v", got)
	}
	with := ClassifyData(csvInput(map[string]string{"Account": "id,Name\n001000000000001AAA,Acme\n"}), target(), false)
	if got := withCode(with, "id-column-missing"); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}

// Plan 81: forecast items and periods are calculated, so their files are
// reported once as info; quotas and adjustments are ordinary data.
func TestForecastDataClassified(t *testing.T) {
	tg := target()
	tg.Catalog.Objects = append(tg.Catalog.Objects, metadata.SetupObjects()...)
	items := ClassifyData(csvInput(map[string]string{
		"ForecastingItem":  "Id,OwnerId,ForecastAmount\n0Dc000000000001,005000000000001,5\n",
		"Period":           "Id,Type\n026000000000001,Month\n",
		"ForecastingQuota": "Id,QuotaOwnerId,StartDate,QuotaAmount\n0J9000000000001,005000000000001,2031-03-01,300\n",
	}), tg, false)
	calculated := withCode(items, "object-calculated")
	if len(calculated) != 2 || calculated[0].Severity != Info || calculated[0].Classification != Supported || *calculated[0].Rows != 1 {
		t.Fatalf("items = %+v", items)
	}
	for _, it := range items {
		if it.Code == "object-absent" || it.Severity == Blocker {
			t.Fatalf("unexpected %+v", it)
		}
	}
}
