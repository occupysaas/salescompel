package platform

import (
	"context"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/metadata"
)

func TestActivitySharingFixed(t *testing.T) {
	f := newWriteFixture(t)
	for _, obj := range []string{"Task", "Event", "Note"} {
		var access string
		err := f.s.pool.QueryRow(t.Context(), `SELECT s.internal_access FROM sc_sharing.object_settings s JOIN sc_catalog.objects o
 ON o.tenant_id=s.tenant_id AND o.id=s.object_id WHERE s.tenant_id=$1 AND o.api_name=$2`, f.tenant, obj).Scan(&access)
		if err != nil || access != metadata.AccessControlledByParent {
			t.Errorf("%s default %q (%v)", obj, access, err)
		}
		err = f.s.SetDefaultAccess(t.Context(), f.tenant, obj, "Private")
		if err == nil || err.Error() != obj+" is controlled by its parent and is always ControlledByParent" {
			t.Errorf("%s: %v", obj, err)
		}
	}
}

func TestWhatTargetsIncludeCustomObject(t *testing.T) {
	s := testStore(t)
	p, _ := principals(t, s)
	obj, err := metadata.CreateObject(t.Context(), s.pool, p.Tenant, metadata.ObjectInput{Name: "Widget__c", Label: "Widget", PluralLabel: "Widgets"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.pool.Exec(context.Background(), "DROP TABLE IF EXISTS "+obj.TableSQL()+" CASCADE") })
	widget, err := s.Describe(t.Context(), p, obj.Name)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Task", "Event", "Note"} {
		d, err := s.Describe(t.Context(), p, name)
		if err != nil {
			t.Fatal(err)
		}
		field := "WhatId"
		if name == "Note" {
			field = "ParentId"
		}
		if !slices.ContainsFunc(d.Fields, func(f metadata.Field) bool { return f.Name == field && slices.Contains(f.ReferenceTo, obj.Name) }) {
			t.Errorf("%s.%s lacks Widget__c", name, field)
		}
		if !slices.ContainsFunc(widget.ChildRelationships, func(r metadata.ChildRelationship) bool {
			return r.RelationshipName == name+"s" && r.Field == field && r.CascadeDelete
		}) {
			t.Errorf("Widget__c lacks cascading %ss", name)
		}
	}
}

func TestActivityProfileGrants(t *testing.T) {
	f := newWriteFixture(t)
	for _, profile := range []string{"System Administrator", "Standard User", "Read Only"} {
		user := f.user
		if profile != "System Administrator" {
			user = f.newUser(strings.ReplaceAll(profile, " ", ""), profile).user
		}
		err := f.s.within(t.Context(), Principal{Tenant: f.tenant, User: user}, func(_ *Store, p Principal) error {
			for _, name := range []string{"Task", "Event", "Note"} {
				a := p.Perms.Object(name)
				edit := profile != "Read Only"
				if !a.Read || a.Create != edit || a.Edit != edit || a.Delete != edit {
					t.Errorf("%s %s: %+v", profile, name, a)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestActivityCatalogMatchesPhysicalColumns(t *testing.T) {
	s := testStore(t)
	for _, o := range metadata.StandardObjects() {
		if !metadata.IsActivityObject(o.Name) && o.Name != "Note" {
			continue
		}
		var cols []string
		if e := s.pool.QueryRow(t.Context(), "SELECT array_agg(column_name::text ORDER BY column_name) FROM information_schema.columns WHERE table_schema='public' AND table_name=$1 AND column_name<>'tenant_id'", o.Table).Scan(&cols); e != nil {
			t.Fatal(e)
		}
		var fields []string
		for _, f := range o.Fields {
			fields = append(fields, f.Column)
		}
		slices.Sort(fields)
		if !slices.Equal(cols, fields) {
			t.Errorf("%s columns %v, catalog %v", o.Name, cols, fields)
		}
	}
}

func TestActivityMyOpenTasks(t *testing.T) {
	s := testStore(t)
	p, _ := principals(t, s)
	var ok bool
	err := s.pool.QueryRow(t.Context(), `SELECT lv.label='My Open Tasks' AND lv.filter_scope='Mine' AND lv.filters='[{"field":"IsClosed","operation":"equals","value":"false"}]'::jsonb
 FROM sc_ui.list_views lv JOIN sc_catalog.objects o ON o.tenant_id=lv.tenant_id AND o.id=lv.object_id
 WHERE lv.tenant_id=$1 AND o.api_name='Task' AND lv.builtin='Mine'`, p.Tenant).Scan(&ok)
	if err != nil || !ok {
		t.Fatal("My Open Tasks", ok, err)
	}
}
