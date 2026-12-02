package platform

import (
	"context"
	"maps"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

func describeAccount(t *testing.T, f readFixture) map[string]any {
	t.Helper()
	code, body := f.do("GET", "sobjects/Account/describe", "", false)
	if code != 200 {
		t.Fatalf("describe: %d %v", code, body)
	}
	return body.(map[string]any)
}

func describeFields(body map[string]any) map[string]map[string]any {
	fields := map[string]map[string]any{}
	for _, raw := range body["fields"].([]any) {
		field := raw.(map[string]any)
		fields[field["name"].(string)] = field
	}
	return fields
}

func TestDescribeReadOnlyFieldWriteFlags(t *testing.T) {
	f := newReadFixture(t)
	admin := describeAccount(t, f)
	err := f.s.tenantTx(context.Background(), f.tenant, func(tx pgx.Tx, _ metadata.Snapshot) error {
		tag, err := tx.Exec(context.Background(), `UPDATE sc_setup.field_permissions f SET permissions_edit=false
   FROM sc_setup.profiles p WHERE p.tenant_id=$1 AND p.name='Standard User'
   AND f.tenant_id=p.tenant_id AND f.parent_id=p.permission_set_id AND f.field='Account.Website'`, f.tenant)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			t.Fatalf("changed %d field grants", tag.RowsAffected())
		}
		_, err = tx.Exec(context.Background(), "UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1", f.tenant)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	f.profile("Standard User")
	body := describeAccount(t, f)
	fields := describeFields(body)
	website, ok := fields["Website"]
	if !ok {
		t.Fatal("readable Website missing")
	}
	for _, key := range []string{"createable", "updateable"} {
		if website[key] != false {
			t.Errorf("Website.%s = %v, want false", key, website[key])
		}
		if fields["Phone"][key] != true {
			t.Errorf("Phone.%s = %v, want true", key, fields["Phone"][key])
		}
	}
	// Only write flags change; defaults, nillability and other field metadata survive.
	want := maps.Clone(describeFields(admin)["Website"])
	want["createable"], want["updateable"] = false, false
	if !reflect.DeepEqual(website, want) {
		t.Errorf("read-only field metadata: got %v, want %v", website, want)
	}
	f.profile("System Administrator")
	if got := describeAccount(t, f); !reflect.DeepEqual(got, admin) {
		t.Fatal("administrator describe changed")
	}
}

func TestDescribeObjectWriteFlags(t *testing.T) {
	for _, tc := range []struct {
		name, assignment, flag string
		deletable              bool
	}{
		{"without Create", "permissions_create=false", "createable", true},
		// Delete depends on Edit in the stored permission model.
		{"without Edit", "permissions_edit=false,permissions_delete=false", "updateable", false},
		{"without Delete", "permissions_delete=false", "deletable", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newReadFixture(t)
			admin := describeAccount(t, f)
			err := f.s.tenantTx(context.Background(), f.tenant, func(tx pgx.Tx, _ metadata.Snapshot) error {
				tag, err := tx.Exec(context.Background(), `UPDATE sc_setup.object_permissions o SET `+tc.assignment+`
     FROM sc_setup.profiles p WHERE p.tenant_id=$1 AND p.name='Standard User'
     AND o.tenant_id=p.tenant_id AND o.parent_id=p.permission_set_id AND o.sobject_type='Account'`, f.tenant)
				if err != nil {
					return err
				}
				if tag.RowsAffected() != 1 {
					t.Fatalf("changed %d object grants", tag.RowsAffected())
				}
				_, err = tx.Exec(context.Background(), "UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1", f.tenant)
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			f.profile("Standard User")
			body := describeAccount(t, f)
			for _, flag := range []string{"createable", "updateable", "deletable"} {
				want := flag != tc.flag
				if flag == "deletable" {
					want = tc.deletable
				}
				if body[flag] != want {
					t.Errorf("object.%s = %v, want %v", flag, body[flag], want)
				}
			}
			fields := describeFields(body)
			if tc.flag != "deletable" {
				for name, field := range fields {
					if field[tc.flag] != false {
						t.Errorf("%s.%s = %v, want false", name, tc.flag, field[tc.flag])
					}
				}
			}
			for _, flag := range []string{"createable", "updateable"} {
				if fields["Name"][flag] != (flag != tc.flag) {
					t.Errorf("Name.%s = %v", flag, fields["Name"][flag])
				}
				if fields["Id"][flag] != false {
					t.Errorf("Id.%s = %v, want false", flag, fields["Id"][flag])
				}
			}
			f.profile("System Administrator")
			if got := describeAccount(t, f); !reflect.DeepEqual(got, admin) {
				t.Fatal("administrator describe changed")
			}
		})
	}
}
