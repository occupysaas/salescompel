package reports

import (
	"reflect"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
	"testing"
)

func catalog() metadata.Snapshot {
	field := func(name string, kind fieldtype.Kind) metadata.Field {
		return metadata.Complete(metadata.Field{Name: name, Options: metadata.Options{Kind: kind}})
	}
	ref := func(name, rel string, targets ...string) metadata.Field {
		f := field(name, fieldtype.Lookup)
		f.RelationshipName = &rel
		f.ReferenceTo = targets
		return f
	}
	return metadata.Snapshot{Objects: []metadata.Object{
		{ID: "opp", Name: "Opportunity", Queryable: true, Fields: []metadata.Field{field("Name", fieldtype.Text), field("Amount", fieldtype.Currency), field("CloseDate", fieldtype.Date), field("At", fieldtype.DateTime), field("Address", fieldtype.Address), {Name: "Location", Type: "location"}, ref("AccountId", "Account", "Account"), ref("OwnerId", "Owner", "User"), ref("WhatId", "What", "Account", "User")}},
		{ID: "acct", Name: "Account", Queryable: true, Fields: []metadata.Field{field("Industry", fieldtype.Picklist), ref("OwnerId", "Owner", "User")}},
		{ID: "user", Name: "User", Queryable: true, Fields: []metadata.Field{field("Name", fieldtype.Text), ref("ManagerId", "Manager", "User")}},
		{ID: "noowner", Name: "NoOwner", Queryable: true, Fields: []metadata.Field{field("Name", fieldtype.Text)}},
		{ID: "setup", Name: "PermissionSet", Queryable: true, Schema: metadata.SetupSchema, Fields: []metadata.Field{field("Name", fieldtype.Text)}},
	}}
}

// spec: rpt-02
func TestResolvePath(t *testing.T) {
	s := catalog()
	base := s.Objects[0]
	for _, tc := range []struct {
		raw, sql, object, field string
		hops                    int
	}{
		{"Name", "Name", "Opportunity", "Name", 0}, {"Account.Industry", "Account.Industry", "Account", "Industry", 1}, {"account.owner.name", "Account.Owner.Name", "User", "Name", 2},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			p, e := ResolvePath(s, base, tc.raw)
			if e != nil || p.Raw != tc.raw || p.SOQL != tc.sql || p.Object.Name != tc.object || p.Field.Name != tc.field || len(p.Hops) != tc.hops {
				t.Fatalf("%+v %v", p, e)
			}
			if tc.hops > 0 && (p.Hops[0].Object.ID != "opp" || p.Hops[0].Field.Name != "AccountId") {
				t.Fatalf("bad hop %+v", p.Hops)
			}
		})
	}
	for _, raw := range []string{"Account.Owner.Manager.Name", "Unknown", "Name.Text", "What.Name", "AccountId.Industry", "Account..Name", "Name OR Id"} {
		if _, e := ResolvePath(s, base, raw); e == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	p, e := ResolvePath(s, base, "Account.Owner.Name")
	if e != nil {
		t.Fatal(e)
	}
	d := Definition{Object: "Opportunity"}
	if got := d.ObjectIDs([]Path{p, p}); !reflect.DeepEqual(got, []string{"acct", "opp", "user"}) {
		t.Fatalf("object ids %v", got)
	}
}

// spec: rpt-02
func TestResolvePathReferenceTargets(t *testing.T) {
	for _, tc := range []struct {
		name    string
		targets []string
		kind    fieldtype.Kind
		bad     bool
	}{
		{"single user", []string{"User"}, fieldtype.Lookup, false},
		{"owner user first", []string{"User", "Account"}, fieldtype.Lookup, false},
		{"owner user second", []string{"Account", "User"}, fieldtype.Lookup, true},
		{"no target", nil, fieldtype.Lookup, true},
		{"missing target", []string{"Missing"}, fieldtype.Lookup, true},
		{"non reference", []string{"User"}, fieldtype.Text, true},
		{"master detail", []string{"User"}, fieldtype.MasterDetail, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := catalog()
			base := s.Objects[1]
			base.Fields[1].ReferenceTo = tc.targets
			base.Fields[1].Options.Kind = tc.kind
			_, e := ResolvePath(s, base, "Owner.Name")
			if (e != nil) != tc.bad {
				t.Fatalf("error %v", e)
			}
		})
	}
}
