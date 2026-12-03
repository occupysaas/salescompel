package platform

import (
	"context"
	"encoding/json"
	"testing"

	"salescompel/internal/metadata"
)

// TestLeadSeededGrants checks a new tenant's profiles: exact object and field
// grants on Lead, and none on the status list or the share object.
func TestLeadSeededGrants(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	lead, e := metadata.Snapshot{Objects: metadata.StandardObjects()}.Object("Lead")
	if e != nil {
		t.Fatal(e)
	}
	permissionable := 0
	for _, fl := range lead.Fields {
		if metadata.Permissionable(fl) {
			permissionable++
		}
	}
	for profile, want := range map[string]struct {
		objects, writable, fields int
	}{
		"System Administrator": {0, 0, 0},
		"Standard User":        {1, 1, permissionable},
		"Read Only":            {1, 0, permissionable},
		"Minimum Access":       {0, 0, 0},
	} {
		var objects, writable, fields, other int
		e := f.s.pool.QueryRow(ctx, `WITH s AS (SELECT permission_set_id AS id FROM sc_setup.profiles WHERE tenant_id=$1 AND name=$2)
 SELECT (SELECT count(*) FROM sc_setup.object_permissions o JOIN s ON s.id=o.parent_id WHERE o.tenant_id=$1 AND o.sobject_type='Lead' AND o.permissions_read),
 (SELECT count(*) FROM sc_setup.object_permissions o JOIN s ON s.id=o.parent_id WHERE o.tenant_id=$1 AND o.sobject_type='Lead' AND o.permissions_create AND o.permissions_edit AND o.permissions_delete),
 (SELECT count(*) FROM sc_setup.field_permissions p JOIN s ON s.id=p.parent_id WHERE p.tenant_id=$1 AND p.sobject_type='Lead' AND p.permissions_read),
 (SELECT count(*) FROM sc_setup.object_permissions o JOIN s ON s.id=o.parent_id WHERE o.tenant_id=$1 AND o.sobject_type IN ('LeadStatus','LeadShare'))`, f.tenant, profile).Scan(&objects, &writable, &fields, &other)
		if e != nil || objects != want.objects || writable != want.writable || fields != want.fields || other != 0 {
			t.Errorf("%s: objects=%d writable=%d fields=%d other=%d, want %+v (%v)", profile, objects, writable, fields, other, want, e)
		}
	}
	var conversionEdits int
	if e := f.s.pool.QueryRow(ctx, "SELECT count(*) FROM sc_setup.field_permissions WHERE tenant_id=$1 AND permissions_edit AND (field LIKE 'Lead.Converted%' OR field='Lead.IsConverted')", f.tenant).Scan(&conversionEdits); e != nil || conversionEdits != 0 {
		t.Fatal("conversion fields granted for edit:", conversionEdits, e)
	}
}

// TestLeadStorageRoundTrip creates and reads a lead through the records
// service, including the defaulted Status and the compound fields.
func TestLeadStorageRoundTrip(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	admin := Principal{Tenant: f.tenant, User: f.user}
	e := f.s.within(ctx, admin, func(s *Store, p Principal) error {
		id, e := s.Create(ctx, p, "Lead", map[string]any{"FirstName": "Pat", "LastName": "Prospect", "Company": "Acme", "City": "Berlin", "Country": "Germany", "NumberOfEmployees": json.Number("12")})
		if e != nil {
			return e
		}
		row, e := s.Read(ctx, p, "Lead", id)
		if e != nil {
			return e
		}
		address, _ := row["Address"].(map[string]any)
		if row["Name"] != "Pat Prospect" || row["Status"] != "Open" || row["IsConverted"] != false || row["ConvertedAccountId"] != nil || row["OwnerId"] != f.user || address["city"] != "Berlin" {
			t.Errorf("lead = %v", row)
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
	for _, data := range []map[string]any{{"LastName": "No company"}, {"Company": "No name"}} {
		if e := f.s.within(ctx, admin, func(s *Store, p Principal) error {
			_, e := s.Create(ctx, p, "Lead", data)
			return e
		}); e == nil {
			t.Errorf("created without a required field: %v", data)
		}
	}
}
