package flow

import (
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

func recordCatalog(t *testing.T, tx pgx.Tx) metadata.Snapshot {
	t.Helper()
	var id string
	if err := tx.QueryRow(t.Context(), "SELECT "+tenant).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := metadata.SeedTenant(t.Context(), tx, id); err != nil {
		t.Fatal(err)
	}
	snap, err := metadata.Load(t.Context(), tx, id)
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

func registerRecords(t *testing.T) {
	registerForTest(t, "recordLookups", "recordCreates", "recordUpdates", "recordDeletes", "start", "decisions", "assignments", "variables", "constants", "formulas", "textTemplates", "loops")
	registerTypeForTest(t, "AutoLaunchedFlow", "")
}

func autoLookupXML(body string) []byte {
	return lookupXML("<storeOutputAutomatically>true</storeOutputAutomatically>" + body)
}

func lookupXML(body string) []byte {
	return []byte("<Flow><processType>AutoLaunchedFlow</processType><start/><recordLookups><name>Get</name><object>Account</object>" + body + "</recordLookups></Flow>")
}

const missingFilter = "<filters><field>NoSuch__c</field><operator>EqualTo</operator><value><stringValue>x</stringValue></value></filters>"

func TestCompileRecordElementsAgainstCatalog(t *testing.T) {
	registerRecords(t)
	snap := recordCatalog(t, ownerTx(t))
	b, err := os.ReadFile("../../compat/fixtures/plan-67/force-app/main/default/flows/P67_Probe.flow-meta.xml")
	if err != nil {
		t.Fatal(err)
	}
	g, r := Compile(&snap, b)
	if !r.Supported {
		t.Fatal(r)
	}
	if g.Nodes["Touch"].Record.Assignments[0].Field != "Description" || !g.Nodes["GetAnchor"].Record.First || g.Nodes["CreateTry"].Record.IDTo != "outId" {
		t.Fatal("incomplete probe graph")
	}
}

func wantRecordReason(t *testing.T, r Report, code, name string) {
	t.Helper()
	if r.Supported || len(r.Reasons) != 1 || r.Reasons[0].Code != code || !strings.Contains(r.Reasons[0].Message, name) {
		t.Fatalf("%s: %+v", name, r)
	}
}

func TestRefusesMissingField(t *testing.T) {
	registerRecords(t)
	snap := recordCatalog(t, ownerTx(t))
	_, r := Compile(&snap, autoLookupXML(missingFilter))
	wantRecordReason(t, r, CodeInvalidReference, "Account.NoSuch__c")
}

func TestRefusesUnsupportedLookupOption(t *testing.T) {
	registerRecords(t)
	for _, key := range []string{"limit", "offset", "unknownOption"} {
		_, r := Compile(nil, autoLookupXML("<"+key+">2</"+key+">"))
		wantRecordReason(t, r, CodeUnsupportedOption, key)
	}
}

func TestActivateUsesCatalog(t *testing.T) {
	registerRecords(t)
	tx, ctx := ownerTx(t), t.Context()
	recordCatalog(t, tx)
	for i, b := range [][]byte{autoLookupXML(""), autoLookupXML(missingFilter)} {
		if _, _, err := AddVersion(ctx, tx, "Watch", b, "user"); err != nil {
			t.Fatal(err)
		}
		r, err := Activate(ctx, tx, "Watch", i+1)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 && !r.Supported {
			t.Fatal(r)
		}
		if i == 1 {
			wantRecordReason(t, r, CodeInvalidReference, "Account.NoSuch__c")
		}
	}
	d, _ := mustGet(t, tx, "Watch")
	if d.ActiveVersion == nil || *d.ActiveVersion != 1 {
		t.Fatal(d)
	}
}

func TestActiveAndListActive(t *testing.T) {
	registerRecords(t)
	tx, ctx := ownerTx(t), t.Context()
	recordCatalog(t, tx)
	for _, name := range []string{"Running", "Draft"} {
		if _, _, err := AddVersion(ctx, tx, name, []byte(strings.Replace(string(autoLookupXML("")), "<Flow>", "<Flow><label>Active label</label><description>Active description</description>", 1)), "user"); err != nil {
			t.Fatal(err)
		}
	}
	if r, err := Activate(ctx, tx, "Running", 1); err != nil || !r.Supported {
		t.Fatal(r, err)
	}
	if _, _, err := AddVersion(ctx, tx, "Running", []byte("<Flow><label>Draft label</label><description>Draft description</description><processType>Workflow</processType><start><triggerType>RecordAfterSave</triggerType></start></Flow>"), "user"); err != nil {
		t.Fatal(err)
	}
	registerTypeForTest(t, "AutoLaunchedFlow", "RecordAfterSave")
	registerTypeForTest(t, "Workflow", "")
	for name, xml := range map[string]string{
		"Triggered": "<Flow><processType>AutoLaunchedFlow</processType><start><object>Account</object><recordTriggerType>Update</recordTriggerType><triggerType>RecordAfterSave</triggerType></start></Flow>",
		"Legacy":    pbFile("onAllChanges", "current", "prior", pbStart, pbFirst, false),
	} {
		if _, _, err := AddVersion(ctx, tx, name, []byte(xml), "user"); err != nil {
			t.Fatal(err)
		}
		if r, err := Activate(ctx, tx, name, 1); err != nil || !r.Supported {
			t.Fatal(r, err)
		}
	}
	ds, err := ListActive(ctx, tx)
	if err != nil || len(ds) != 1 || ds[0].APIName != "Running" {
		t.Fatal(ds, err)
	}
	if d := ds[0]; d.Label != "Active label" || d.Description != "Active description" || d.ProcessType != "AutoLaunchedFlow" || d.TriggerType != "" || d.Latest != 2 {
		t.Fatal(d)
	}
	v, ok, err := Active(ctx, tx, "RUNNING")
	if err != nil || !ok || v.Number != 1 {
		t.Fatal(v, ok, err)
	}
	for _, name := range []string{"Draft", "Unknown"} {
		if _, ok, err := Active(ctx, tx, name); err != nil || ok {
			t.Fatal(name, ok, err)
		}
	}
}

func TestRecordLookupAndDeleteGraph(t *testing.T) {
	registerRecords(t)
	snap := recordCatalog(t, ownerTx(t))
	b := []byte(`<Flow><processType>AutoLaunchedFlow</processType><start/>
 <recordDeletes><name>Remove</name><inputReference>Get</inputReference></recordDeletes>
 <recordLookups><name>Get</name><object>account</object><storeOutputAutomatically>true</storeOutputAutomatically>
 <sortField>nAmE</sortField><sortOrder>Desc</sortOrder><queriedFields>id</queriedFields><queriedFields>name</queriedFields>
 <assignNullValuesIfNoRecordsFound>true</assignNullValuesIfNoRecordsFound>
 </recordLookups></Flow>`)
	g, r := Compile(&snap, b)
	if !r.Supported {
		t.Fatal(r)
	}
	get := g.Nodes["Get"].Record
	if get.Sort == nil || get.Sort.Field != "Name" || get.Sort.Order != "Desc" || strings.Join(get.Fields, ",") != "Id,Name" || !get.NullIfNone || !get.OutputAuto || get.First {
		t.Fatal(get)
	}
	del := g.Nodes["Remove"].Record
	if del.Op != "delete" || del.Input != "Get" || del.Object != "Account" || !g.Resources["Get"].Type.Collection {
		t.Fatal(del)
	}
}

func TestRecordFilterOperatorNames(t *testing.T) {
	registerRecords(t)
	for _, op := range strings.Fields("EqualTo NotEqualTo GreaterThan LessThan GreaterThanOrEqualTo LessThanOrEqualTo StartsWith EndsWith Contains IsNull In NotIn") {
		_, r := Compile(nil, autoLookupXML(strings.Replace(missingFilter, "EqualTo", op, 1)))
		if !r.Supported {
			t.Errorf("%s: %+v", op, r)
		}
	}
	for _, op := range strings.Fields("IsChanged WasSet WasSelected WasVisited IsBlank IsEmpty Equals") {
		_, r := Compile(nil, autoLookupXML(strings.Replace(missingFilter, "EqualTo", op, 1)))
		wantRecordReason(t, r, CodeUnsupportedOption, op)
	}
}

func TestLookupOutputModes(t *testing.T) {
	registerRecords(t)
	snap := recordCatalog(t, ownerTx(t))
	for _, tc := range []struct{ option, want string }{
		{"<getFirstRecordOnly>true</getFirstRecordOnly><outputReference>row</outputReference>", "row"},
		{"<getFirstRecordOnly>true</getFirstRecordOnly><outputAssignments><field>nAmE</field><assignToReference>display</assignToReference></outputAssignments>", "display"},
	} {
		b := strings.Replace(string(lookupXML(tc.option)), "</Flow>", `<variables><name>row</name><dataType>SObject</dataType><objectType>ACCOUNT</objectType></variables><variables><name>display</name><dataType>String</dataType></variables></Flow>`, 1)
		g, r := Compile(&snap, []byte(b))
		if !r.Supported {
			t.Fatal(r)
		}
		op := g.Nodes["Get"].Record
		if op.Output != tc.want && !(len(op.OutputAssignments) == 1 && op.OutputAssignments[0].Field == "Name" && op.OutputAssignments[0].Target == tc.want) {
			t.Fatal(op)
		}
	}
}

func TestLookupRequiresOutputMode(t *testing.T) {
	registerRecords(t)
	for _, option := range []string{"", "<storeOutputAutomatically>false</storeOutputAutomatically>"} {
		_, r := Compile(nil, lookupXML(option))
		if r.Supported || len(r.Reasons) != 1 || r.Reasons[0].Code != CodeUnsupportedOption || r.Reasons[0].Name != "Get" {
			t.Fatal(r)
		}
	}
}
