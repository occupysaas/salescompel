package flow

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/metadata"
)

func relatedCatalog(t *testing.T) *metadata.Snapshot {
	t.Helper()
	snap := processCatalog(t)
	lookup := func(field, name string, to ...string) metadata.Field {
		return metadata.Field{Name: field, Type: "reference", ReferenceTo: to, RelationshipName: &name, Updateable: true}
	}
	snap.Objects[0].Fields = append(snap.Objects[0].Fields, lookup("ParentId", "Parent", "Account"),
		lookup("OwnerId", "Owner", "User"), lookup("WhatId", "What", "Account", "User"),
		metadata.Field{Name: "NumberOfEmployees", Type: "int"})
	snap.Objects = append(snap.Objects, metadata.Object{Name: "User", Fields: []metadata.Field{{Name: "Alias", Type: "string"}, lookup("ManagerId", "Manager", "User")}})
	return snap
}

func relatedFormula(expr string) string {
	return "<formulas><name>F</name><dataType>String</dataType><expression>" + expr + "</expression></formulas>"
}

func relatedUpdate(value string) string {
	return "<recordUpdates><name>Write</name><inputReference>now</inputReference><inputAssignments><field>Description</field><value>" + value + "</value></inputAssignments></recordUpdates>"
}

func relatedCondition(ref, op, right string) string {
	return "<decisions><name>First</name><rules><name>Match</name><conditions><leftValueReference>" + ref + "</leftValueReference><operator>" + op + "</operator><rightValue>" + right + "</rightValue></conditions></rules></decisions>"
}

func TestRelatedFieldCompiles(t *testing.T) {
	snap := relatedCatalog(t)
	for _, tc := range []struct {
		name, body, ref string
		hops            []string
		field           string
	}{
		{"condition", relatedCondition("now.Parent.NumberOfEmployees", "GreaterThan", "<numberValue>5</numberValue>"), "$Record.Parent.NumberOfEmployees", []string{"ParentId"}, "NumberOfEmployees"},
		{"right side", relatedCondition("now.Name", "EqualTo", "<elementReference>old.parent.name</elementReference>"), "$Record__Prior.parent.name", []string{"ParentId"}, "Name"},
		{"value", pbFirst + relatedUpdate("<elementReference>now.Owner.Alias</elementReference>"), "$Record.Owner.Alias", []string{"OwnerId"}, "Alias"},
		{"merge field", pbFirst + relatedUpdate("<stringValue>by {! now.Owner.Alias }</stringValue>"), "$Record.Owner.Alias", []string{"OwnerId"}, "Alias"},
		{"formula", pbFirst + relatedFormula("UPPER({! NOW.owner.Alias }) &amp; '{!now.Nope.Name}'"), "$Record.owner.Alias", []string{"OwnerId"}, "Alias"},
		{"two hops", pbFirst + relatedFormula("{!now.Owner.Manager.Alias}"), "$Record.Owner.Manager.Alias", []string{"OwnerId", "ManagerId"}, "Alias"},
		{"five hops", pbFirst + relatedFormula("{!now.Parent.Parent.Parent.Owner.Manager.Alias}"), "$Record.Parent.Parent.Parent.Owner.Manager.Alias", []string{"ParentId", "ParentId", "ParentId", "OwnerId", "ManagerId"}, "Alias"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := []byte(pbFile("onAllChanges", "now", "old", pbStart, tc.body, false))
			if _, r := Compile(nil, file); !r.Supported {
				t.Fatal("without a catalog:", r)
			}
			g, r := Compile(snap, file)
			if !r.Supported {
				t.Fatal(r)
			}
			got, ok := g.Related[tc.ref]
			if !ok || len(g.Related) != 1 {
				t.Fatal(slices.Collect(maps.Keys(g.Related)))
			}
			var hops []string
			for _, h := range got.Hops {
				hops = append(hops, h.Name)
			}
			base, _, _ := strings.Cut(tc.ref, ".")
			if got.Base != base || !slices.Equal(hops, tc.hops) || got.Field.Name != tc.field {
				t.Fatalf("%+v", got)
			}
			// A lookup that fills a record variable reads the fields listed here.
			if f, ok := g.Fields[base+"."+tc.hops[0]]; !ok || f.Name != tc.hops[0] {
				t.Fatal(g.Fields)
			}
			if f := g.Resources["F"]; f != nil && (f.Formula.Checked == nil || !slices.Equal(f.Formula.Refs, []string{tc.ref})) {
				t.Fatal(f.Formula)
			}
		})
	}

	invocable := pbVar("SObject", "SObject", pbRecord) + relatedCondition("SObject.Owner.Alias", "EqualTo", "<stringValue>x</stringValue>") + relatedFormula("{!sobject.Parent.Name}")
	g, r := Compile(snap, []byte("<Flow><processType>InvocableProcess</processType>"+pbStart+invocable+"</Flow>"))
	if !r.Supported || g.Related["SObject.Owner.Alias"].Base != "SObject" || g.Related["SObject.Parent.Name"].Base != "SObject" {
		t.Fatal(r)
	}
}

func TestRelatedFieldRefusals(t *testing.T) {
	snap := relatedCatalog(t)
	const text = "<stringValue>x</stringValue>"
	far := "now." + strings.Repeat("Parent.", 6) + "Name"
	for _, tc := range []struct{ name, body, code, detail string }{
		{"write", pbFirst + afterAssignment("now.Parent.Name"), CodeUnsupportedOption, "now.Parent.Name"},
		{"unknown relationship", relatedCondition("now.Boss.Name", "EqualTo", text), CodeInvalidReference, "now.Boss.Name"},
		{"lookup field as relationship", relatedCondition("now.ParentId.Name", "EqualTo", text), CodeInvalidReference, "now.ParentId.Name"},
		{"unknown field", relatedCondition("now.Parent.Nope", "EqualTo", text), CodeInvalidReference, "now.Parent.Nope"},
		{"empty step", relatedCondition("now..Name", "EqualTo", text), CodeInvalidReference, "now..Name"},
		{"several targets", relatedCondition("now.What.Name", "EqualTo", text), CodeUnsupportedOption, "now.What.Name"},
		{"six hops", relatedCondition(far, "EqualTo", text), CodeUnsupportedOption, far},
		{"changed", relatedCondition("now.Parent.Name", "IsChanged", "<booleanValue>true</booleanValue>"), CodeUnsupportedOption, "IsChanged"},
		{"user global", relatedCondition("$User.Manager.Name", "EqualTo", text), CodeUnsupportedOption, "$User.Manager.Name"},
		{"formula with an unknown relationship", pbFirst + relatedFormula("{!now.Boss.Name}"), CodeInvalidReference, "now.Boss.Name"},
		{"formula with several targets", pbFirst + relatedFormula("{!now.What.Name}"), CodeUnsupportedOption, "now.What.Name"},
		{"formula with six hops", pbFirst + relatedFormula("{!"+far+"}"), CodeUnsupportedOption, far},
		{"formula over a change", pbFirst + relatedFormula("PRIORVALUE({!now.Parent.Name})"), CodeUnsupportedOption, "PRIORVALUE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, r := Compile(snap, []byte(pbFile("onAllChanges", "now", "old", pbStart, tc.body, false)))
			wantRecordReason(t, r, tc.code, tc.detail)
		})
	}

	registerTypeForTest(t, "AutoLaunchedFlow", "RecordAfterSave")
	start := "<start><triggerType>RecordAfterSave</triggerType><object>Account</object><recordTriggerType>Update</recordTriggerType><connector><targetReference>First</targetReference></connector></start>"
	for _, body := range []string{relatedCondition("$Record.Parent.Name", "EqualTo", text), pbFirst + relatedFormula("{!$Record.Parent.Name}")} {
		_, r := Compile(snap, []byte("<Flow><processType>AutoLaunchedFlow</processType>"+start+body+"</Flow>"))
		wantRecordReason(t, r, CodeUnsupportedOption, "$Record.Parent.Name")
	}
}
