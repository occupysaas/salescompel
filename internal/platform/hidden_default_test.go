package platform

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

// A picklist default is stored for a caller who can't read the field. The
// caller still can't send the field or see its value. Opportunity has write
// hooks and Account has none, so both create paths are covered.
func TestDefaultOnHiddenPicklist(t *testing.T) {
	all := t
	f := newWriteFixture(t)
	u := f.newUser("hidden-default", "Standard User")
	ctx := context.Background()
	values := []metadata.PicklistValue{{Value: "Open", Label: "Open", Active: true}, {Value: "Shut", Label: "Shut", Active: true}}
	def := "Open"
	for _, c := range []struct{ object, required string }{
		{"Account", `"Name":"Hidden default"`},
		{"Opportunity", `"Name":"Hidden default","StageName":"Prospecting","CloseDate":"2026-12-31"`},
	} {
		for _, kind := range []string{"Picklist", "MultiselectPicklist"} {
			t.Run(c.object+"/"+kind, func(t *testing.T) {
				name := "Tier_" + kind + "__c"
				field, e := metadata.CreateField(ctx, f.s.pool, f.tenant, metadata.FieldInput{Object: c.object, Name: name, Label: kind, Type: kind, Values: values, Default: &def})
				if e != nil {
					t.Fatal(e)
				}
				var o metadata.Object
				if e = as(t, f, f.user, func(_ *Store, p Principal) error {
					var e error
					o, e = p.Catalog.Object(c.object)
					return e
				}); e != nil {
					t.Fatal(e)
				}
				column := pgx.Identifier{field.Column}.Sanitize()
				// The catalog keeps the field, so its column stays until the end.
				all.Cleanup(func() {
					if _, e := f.s.pool.Exec(ctx, "ALTER TABLE "+o.TableSQL()+" DROP COLUMN "+column); e != nil {
						all.Error(e)
					}
				})
				path := "sobjects/" + c.object
				code, body := u.do("POST", path, "{"+c.required+"}", false)
				if code != 201 {
					t.Fatalf("create: %d %v", code, body)
				}
				id := body.(map[string]any)["id"].(string)
				var stored *string
				if e := f.s.pool.QueryRow(ctx, "SELECT "+column+" FROM "+o.TableSQL()+" WHERE tenant_id=$1 AND id=$2", f.tenant, id).Scan(&stored); e != nil {
					t.Fatal(e)
				}
				if stored == nil || *stored != def {
					t.Fatalf("stored default %v, want %s", stored, def)
				}
				code, body = u.do("GET", path+"/"+id, "", false)
				if record, _ := body.(map[string]any); code != 200 || record[name] != nil {
					t.Fatalf("read by the caller: %d %v", code, body)
				}
				for _, value := range []string{`"Shut"`, `"Open"`, "null"} {
					code, body = u.do("POST", path, "{"+c.required+`,"`+name+`":`+value+"}", false)
					wantREST(t, "create with the hidden field set to "+value, code, body, 400, "INVALID_FIELD")
				}
				// A caller who can read and edit the field keeps what they send.
				code, body = f.do("POST", path, "{"+c.required+`,"`+name+`":"Shut"}`, false)
				if code != 201 {
					t.Fatalf("administrator create: %d %v", code, body)
				}
				id = body.(map[string]any)["id"].(string)
				if got := f.one("SELECT "+name+" FROM "+c.object+" WHERE Id = '"+id+"'", name); got != "Shut" {
					t.Fatalf("administrator value %q", got)
				}
			})
		}
	}
}
