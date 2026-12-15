package platform

import (
	"slices"
	"strings"
	"testing"

	"salescompel/internal/metadata"
)

// Send Email (PermissionsEmailSingle): on for System Administrator and
// Standard User, off for Read Only, and grantable by a permission set.
func TestEmailSingleSystemPermission(t *testing.T) {
	f := newWriteFixture(t)
	emailSingle := func(user string) bool {
		t.Helper()
		var got bool
		err := f.s.within(t.Context(), Principal{Tenant: f.tenant, User: user}, func(_ *Store, p Principal) error {
			got = p.Perms.System().EmailSingle
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if !emailSingle(f.user) {
		t.Error("System Administrator lacks Send Email")
	}
	std := f.newUser("std", "Standard User")
	readOnly := f.newUser("readonly", "Read Only")
	if !emailSingle(std.user) {
		t.Error("Standard User lacks Send Email")
	}
	if emailSingle(readOnly.user) {
		t.Error("Read Only has Send Email")
	}
	for name, want := range map[string]bool{"Standard User": true, "Read Only": false} {
		code, body := f.query("SELECT PermissionsEmailSingle FROM Profile WHERE Name = '" + name + "'")
		records, _ := body.(map[string]any)["records"].([]any)
		if code != 200 || len(records) != 1 || records[0].(map[string]any)["PermissionsEmailSingle"] != want {
			t.Fatalf("%s Profile.PermissionsEmailSingle: %d %v", name, code, body)
		}
	}
	set := f.created("PermissionSet", `{"Name":"Send_Email","Label":"Send email","PermissionsEmailSingle":true}`)
	f.created("PermissionSetAssignment", `{"AssigneeId":"`+readOnly.user+`","PermissionSetId":"`+set+`"}`)
	if !emailSingle(readOnly.user) {
		t.Error("a permission set did not grant Send Email")
	}
}

func TestEmailObjectsSharingFixed(t *testing.T) {
	f := newWriteFixture(t)
	for _, obj := range []string{"EmailMessage", "EmailMessageRelation"} {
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

func TestEmailProfileGrants(t *testing.T) {
	f := newWriteFixture(t)
	for _, profile := range []string{"System Administrator", "Standard User", "Read Only"} {
		user := f.user
		if profile != "System Administrator" {
			user = f.newUser(strings.ReplaceAll(profile, " ", ""), profile).user
		}
		err := f.s.within(t.Context(), Principal{Tenant: f.tenant, User: user}, func(_ *Store, p Principal) error {
			for _, name := range []string{"EmailMessage", "EmailMessageRelation"} {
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

// The tables hold the catalog's columns, plus email_messages.owner_id: the
// creator, which access uses and the catalog doesn't describe.
func TestEmailCatalogMatchesPhysicalColumns(t *testing.T) {
	s := testStore(t)
	for _, o := range metadata.StandardObjects() {
		if o.Name != "EmailMessage" && o.Name != "EmailMessageRelation" {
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
		if o.Name == "EmailMessage" {
			fields = append(fields, "owner_id")
		}
		slices.Sort(fields)
		if !slices.Equal(cols, fields) {
			t.Errorf("%s columns %v, catalog %v", o.Name, cols, fields)
		}
	}
}
