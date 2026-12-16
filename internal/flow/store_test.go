package flow

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestAddVersion(t *testing.T) {
	tx, ctx := ownerTx(t), t.Context()
	if _, _, found, err := Get(ctx, tx, "Watch"); err != nil || found {
		t.Fatalf("before the first deploy: found %v, err %v", found, err)
	}
	n, changed, err := AddVersion(ctx, tx, "Watch", fixture(t), "005u1")
	if err != nil || n != 1 || !changed {
		t.Fatalf("first deploy: n %d, changed %v, err %v", n, changed, err)
	}
	d, vs := mustGet(t, tx, "watch")
	if d.APIName != "Watch" || !strings.HasPrefix(d.ID, definitionPrefix) || d.Latest != 1 || d.ActiveVersion != nil || len(vs) != 1 {
		t.Fatalf("definition %+v, %d versions", d, len(vs))
	}
	v := vs[0]
	if !strings.HasPrefix(v.ID, versionPrefix) || v.Number != 1 || !bytes.Equal(v.Content, fixture(t)) || v.SHA256 != digest(fixture(t)) ||
		v.DeclaredStatus != "Active" || v.ProcessType != "AutoLaunchedFlow" || v.TriggerType != "RecordAfterSave" ||
		v.RecordTriggerType != "Update" || v.TriggerObject != "Lead" || v.TriggerOrder == nil || *v.TriggerOrder != 20 ||
		v.RunInMode != "SystemModeWithoutSharing" || v.APIVersion != "62.0" || v.Label != "Lead Rating Watch" || v.DeployedBy != "005u1" {
		t.Fatalf("version %+v", v)
	}

	// The same bytes under another case of the name change nothing.
	if n, changed, err = AddVersion(ctx, tx, "WATCH", fixture(t), "005u2"); err != nil || n != 1 || changed {
		t.Fatalf("same bytes: n %d, changed %v, err %v", n, changed, err)
	}
	if n, changed, err = AddVersion(ctx, tx, "Watch", flowXML("two"), "005u2"); err != nil || n != 2 || !changed {
		t.Fatalf("new bytes: n %d, changed %v, err %v", n, changed, err)
	}
	// Bytes equal to an older version, not the latest, are a new version.
	if n, _, err = AddVersion(ctx, tx, "Watch", fixture(t), "005u2"); err != nil || n != 3 {
		t.Fatalf("older bytes again: n %d, err %v", n, err)
	}
	_, vs = mustGet(t, tx, "Watch")
	if len(vs) != 3 || vs[1].Label != "two" || vs[1].DeclaredStatus != "" || vs[1].TriggerOrder != nil {
		t.Fatalf("versions %+v", vs)
	}

	// Bytes that do not parse are kept as they are, with null fields.
	junk := []byte("not \xff xml")
	if n, _, err = AddVersion(ctx, tx, "Junk", junk, "005u1"); err != nil || n != 1 {
		t.Fatalf("junk: n %d, err %v", n, err)
	}
	if _, vs = mustGet(t, tx, "Junk"); !bytes.Equal(vs[0].Content, junk) || vs[0].Label != "" || vs[0].ProcessType != "" {
		t.Fatalf("junk version %+v", vs[0])
	}
	list, err := List(ctx, tx)
	if err != nil || len(list) != 2 || list[0].APIName != "Junk" || list[1].APIName != "Watch" || list[1].Latest != 3 {
		t.Fatalf("List: %+v, %v", list, err)
	}
}

// TestDefinitionType checks that List and Get give the latest version's
// process and trigger type, not the first one's or the largest value.
func TestDefinitionType(t *testing.T) {
	tx, ctx := ownerTx(t), t.Context()
	screen := []byte(`<Flow xmlns="http://soap.sforce.com/2006/04/metadata"><label>screen</label><processType>Flow</processType></Flow>`)
	want := func(step, processType, triggerType string) {
		t.Helper()
		if d, _ := mustGet(t, tx, "Typed"); d.ProcessType != processType || d.TriggerType != triggerType {
			t.Fatalf("%s: Get gives %q/%q, want %q/%q", step, d.ProcessType, d.TriggerType, processType, triggerType)
		}
		list, err := List(ctx, tx)
		if err != nil || len(list) == 0 || list[len(list)-1].APIName != "Typed" {
			t.Fatalf("%s: List %+v, %v", step, list, err)
		}
		if d := list[len(list)-1]; d.ProcessType != processType || d.TriggerType != triggerType {
			t.Fatalf("%s: List gives %q/%q, want %q/%q", step, d.ProcessType, d.TriggerType, processType, triggerType)
		}
	}
	if _, _, err := AddVersion(ctx, tx, "Typed", screen, "005u1"); err != nil {
		t.Fatal(err)
	}
	want("version 1", "Flow", "")
	if _, _, err := AddVersion(ctx, tx, "Typed", fixture(t), "005u1"); err != nil {
		t.Fatal(err)
	}
	want("version 2", "AutoLaunchedFlow", "RecordAfterSave")
	if _, _, err := AddVersion(ctx, tx, "Typed", flowXML("three"), "005u1"); err != nil {
		t.Fatal(err)
	}
	want("version 3", "AutoLaunchedFlow", "")
	// A flow with no versions, or whose latest version does not parse, has no type.
	if err := PutDefinitionFile(ctx, tx, "Bare", []byte("not xml")); err != nil {
		t.Fatal(err)
	}
	if d, _ := mustGet(t, tx, "Bare"); d.ProcessType != "" || d.TriggerType != "" {
		t.Fatalf("no versions: %+v", d)
	}
	if _, _, err := AddVersion(ctx, tx, "Typed", []byte("not \xff xml"), "005u1"); err != nil {
		t.Fatal(err)
	}
	want("version 4 (unparsed)", "", "")
}

func TestPutVersion(t *testing.T) {
	tx, ctx := ownerTx(t), t.Context()
	// A pre-44.0 package: X-1 deploys to an empty org.
	if err := PutVersion(ctx, tx, "Old", 1, flowXML("one"), "005u1"); err != nil {
		t.Fatal(err)
	}
	if err := PutVersion(ctx, tx, "Old", 2, flowXML("two"), "005u1"); err != nil {
		t.Fatal(err)
	}
	if err := PutVersion(ctx, tx, "old", 1, flowXML("one again"), "005u2"); err != nil {
		t.Fatal(err)
	}
	d, vs := mustGet(t, tx, "Old")
	if d.Latest != 2 || len(vs) != 2 || vs[0].Label != "one again" || vs[0].DeployedBy != "005u2" ||
		vs[0].SHA256 != digest(flowXML("one again")) || vs[1].Label != "two" {
		t.Fatalf("after replace: %+v %+v", d, vs)
	}
	if err := PutVersion(ctx, tx, "Old", 4, flowXML("gap"), "005u1"); err == nil {
		t.Fatal("a number above latest + 1 was stored")
	}
	// An active version takes its own bytes as a no-op and refuses others.
	if _, err := tx.Exec(ctx, `UPDATE sc_catalog.flow_definitions SET active_version=2 WHERE id=$1`, d.ID); err != nil {
		t.Fatal(err)
	}
	if err := PutVersion(ctx, tx, "Old", 2, flowXML("two"), "005u2"); err != nil {
		t.Fatalf("same bytes on the active version: %v", err)
	}
	if err := PutVersion(ctx, tx, "Old", 2, flowXML("changed"), "005u2"); err == nil {
		t.Fatal("the active version was replaced")
	}
	if _, vs = mustGet(t, tx, "Old"); vs[1].Label != "two" || vs[1].DeployedBy != "005u1" {
		t.Fatalf("active version changed: %+v", vs[1])
	}
}

func TestDeleteVersionsAndFiles(t *testing.T) {
	tx, ctx := ownerTx(t), t.Context()
	for _, l := range []string{"a", "b"} {
		if _, _, err := AddVersion(ctx, tx, "Del", flowXML(l), "005u1"); err != nil {
			t.Fatal(err)
		}
	}
	// Without a definition file the flow takes the latest version's label.
	if d, _ := mustGet(t, tx, "Del"); d.Label != "b" {
		t.Fatalf("label without a definition file: %q", d.Label)
	}
	// A definition file whose activeVersionNumber is no number still names it.
	bad := []byte(`<FlowDefinition><masterLabel>Bad Number</masterLabel><activeVersionNumber>one</activeVersionNumber></FlowDefinition>`)
	if err := PutDefinitionFile(ctx, tx, "Del", bad); err != nil {
		t.Fatal(err)
	}
	if d, _ := mustGet(t, tx, "Del"); d.Label != "Bad Number" {
		t.Fatalf("label of a definition file with a bad number: %q", d.Label)
	}
	def := []byte(`<FlowDefinition><masterLabel>Del Flow</masterLabel><activeVersionNumber>1</activeVersionNumber></FlowDefinition>`)
	if err := PutDefinitionFile(ctx, tx, "DEL", def); err != nil {
		t.Fatal(err)
	}
	d, _ := mustGet(t, tx, "Del")
	if d.Label != "Del Flow" || !bytes.Equal(d.DefinitionFile, def) || d.ActiveVersion != nil || d.APIName != "Del" {
		t.Fatalf("definition file stored: %+v", d)
	}
	if err := DeleteVersion(ctx, tx, "Del", 1); err != nil {
		t.Fatal(err)
	}
	if err := DeleteVersion(ctx, tx, "Del", 1); !errors.Is(err, ErrNoSuchVersion) {
		t.Fatalf("second delete: %v", err)
	}
	if err := DeleteFlow(ctx, tx, "Del"); err != nil {
		t.Fatal(err)
	}
	// The definition file stays as its own component.
	if d, vs := mustGet(t, tx, "Del"); d.Latest != 0 || len(vs) != 0 || d.DefinitionFile == nil {
		t.Fatalf("after DeleteFlow: %+v, %d versions", d, len(vs))
	}
	if err := DeleteFlow(ctx, tx, "Del"); !errors.Is(err, ErrNoSuchFlow) {
		t.Fatalf("DeleteFlow without versions: %v", err)
	}
	if err := DeleteDefinitionFile(ctx, tx, "Del"); err != nil {
		t.Fatal(err)
	}
	if _, _, found, err := Get(ctx, tx, "Del"); err != nil || found {
		t.Fatalf("an empty flow stayed: found %v, err %v", found, err)
	}
	if err := DeleteDefinitionFile(ctx, tx, "Del"); !errors.Is(err, ErrNoDefinitionFile) {
		t.Fatalf("second file delete: %v", err)
	}

	// A definition file for a flow that has no versions creates the flow.
	if err := PutDefinitionFile(ctx, tx, "Lonely", []byte("not xml")); err != nil {
		t.Fatal(err)
	}
	if d, vs := mustGet(t, tx, "Lonely"); d.Latest != 0 || len(vs) != 0 || d.Label != "" {
		t.Fatalf("lonely definition: %+v", d)
	}
}

// TestDefinitionFallsBackToLatestVersion: Label and Description each come
// from the definition file, else from the latest version, as
// FlowDefinitionView reports them.
func TestDefinitionFallsBackToLatestVersion(t *testing.T) {
	tx, ctx := ownerTx(t), t.Context()
	for _, v := range []string{"<label>Old</label><description>Old text</description>", "<label>New</label><description>New text</description>"} {
		if _, _, err := AddVersion(ctx, tx, "Desc", []byte(`<Flow>`+v+`</Flow>`), "005u1"); err != nil {
			t.Fatal(err)
		}
	}
	if d, _ := mustGet(t, tx, "Desc"); d.Label != "New" || d.Description != "New text" {
		t.Fatalf("without a definition file: %q, %q", d.Label, d.Description)
	}
	if err := PutDefinitionFile(ctx, tx, "Desc", []byte(`<FlowDefinition><masterLabel>Master</masterLabel></FlowDefinition>`)); err != nil {
		t.Fatal(err)
	}
	if d, _ := mustGet(t, tx, "Desc"); d.Label != "Master" || d.Description != "New text" {
		t.Fatalf("with a label only: %q, %q", d.Label, d.Description)
	}
	if err := PutDefinitionFile(ctx, tx, "Desc", []byte(`<FlowDefinition><description>Own</description></FlowDefinition>`)); err != nil {
		t.Fatal(err)
	}
	if d, _ := mustGet(t, tx, "Desc"); d.Label != "New" || d.Description != "Own" {
		t.Fatalf("with a description only: %q, %q", d.Label, d.Description)
	}
}
