package platform

import (
	"fmt"
	"github.com/jackc/pgx/v5"
	"net/url"
	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
	"salescompel/internal/reports"
	"salescompel/internal/search"
	"testing"
)

func personPlatform(t *testing.T) (writeFixture, string) {
	t.Helper()
	f := newWriteFixture(t)
	if err := f.s.EnablePersonAccounts(t.Context(), f.tenant); err != nil {
		t.Fatal(err)
	}
	var rt string
	if err := f.s.pool.QueryRow(t.Context(), "select id from sc_setup.record_types where tenant_id=$1 and is_person_type", f.tenant).Scan(&rt); err != nil {
		t.Fatal(err)
	}
	return f, rt
}
func personRow(t *testing.T, f writeFixture, q string) map[string]any {
	t.Helper()
	code, v := f.query(q)
	if code != 200 {
		t.Fatal(q, code, v)
	}
	rows := v.(map[string]any)["records"].([]any)
	if len(rows) != 1 {
		t.Fatal(q, v)
	}
	return rows[0].(map[string]any)
}
func personSeed(t *testing.T, f writeFixture, rt string) string {
	t.Helper()
	return f.created("Account", fmt.Sprintf(`{"RecordTypeId":"%s","LastName":"Zelderson","PersonEmail":"zelda@example.org","PersonMobilePhone":"4155550187"}`, rt))
}
func TestPersonAccountReads(t *testing.T) {
	f, rt := personPlatform(t)
	id := personSeed(t, f, rt)
	a := personRow(t, f, "SELECT Id,Name,IsPersonAccount,PersonContactId,PersonEmail,PersonMobilePhone FROM Account WHERE PersonEmail='zelda@example.org'")
	if a["Id"] != id || a["Name"] != "Zelderson" || a["PersonEmail"] != "zelda@example.org" || a["PersonMobilePhone"] != "4155550187" || a["IsPersonAccount"] != true {
		t.Fatal(a)
	}
	c := personRow(t, f, "SELECT Id,AccountId,IsPersonAccount,Email FROM Contact WHERE Id='"+a["PersonContactId"].(string)+"'")
	if c["AccountId"] != id || c["IsPersonAccount"] != true || c["Email"] != a["PersonEmail"] {
		t.Fatal(c)
	}
	code, v := f.do("GET", "sobjects/Account/describe", "", false)
	if code != 200 {
		t.Fatal(code, v)
	}
	want := map[string]string{"PersonEmail": "email", "PersonMobilePhone": "phone", "PersonContactId": "reference", "IsPersonAccount": "boolean", "PersonMailingAddress": "address", "LastName": "string"}
	for _, raw := range v.(map[string]any)["fields"].([]any) {
		field := raw.(map[string]any)
		name := field["name"].(string)
		if typ, ok := want[name]; ok {
			if field["type"] != typ {
				t.Error(field)
			}
			if (name == "PersonContactId" || name == "IsPersonAccount") && (field["createable"] != false || field["updateable"] != false) {
				t.Error(field)
			}
			delete(want, name)
		}
	}
	if len(want) > 0 {
		t.Error(want)
	}
	d := reports.Definition{Object: "Account", Format: "Tabular", Scope: "Everything", Columns: []string{"Id", "PersonEmail"}, Filters: []listviews.Filter{{Field: "PersonEmail", Operation: "equals", Value: "zelda@example.org"}}}
	r, e := runReport(t, f, f.user, d, reports.RunOptions{})
	if e != nil || len(r.Rows) != 1 || r.Rows[0][0] != id || r.Rows[0][1] != a["PersonEmail"] {
		t.Error(e, r)
	}
	checkPersonSearch(t, f, id)
}
func checkPersonSearch(t *testing.T, f writeFixture, id string) {
	t.Helper()
	for _, term := range []string{"zelda@example.org", "Zelderson", "4155550187"} {
		rows := searchRows(t, f.readFixture, "search?q="+url.QueryEscape("FIND {"+term+"} RETURNING Account(Id), Contact(Id)"))
		if len(rows) != 1 || rows[0].(map[string]any)["Id"] != id {
			t.Errorf("SOSL %s got %v want only %s", term, rows, id)
		}
	}
}

func TestPersonAccountSearchRebuild(t *testing.T) {
	f, rt := personPlatform(t)
	id := personSeed(t, f, rt)
	ctx := t.Context()
	for _, stage := range []string{"Backfill", "IndexField"} {
		t.Run(stage, func(t *testing.T) {
			err := metadata.OwnerTx(ctx, f.s.pool, f.tenant, func(tx pgx.Tx) error {
				snap, err := metadata.Load(ctx, tx, f.tenant)
				if err != nil {
					return err
				}
				if stage == "Backfill" {
					if _, err := tx.Exec(ctx, "DELETE FROM sc_search.backfill WHERE tenant_id=$1", f.tenant); err != nil {
						return err
					}
					return search.Backfill(ctx, tx, f.tenant, snap)
				}
				contact, err := snap.Object("Contact")
				if err != nil {
					return err
				}
				email, err := snap.Field("Contact", "Email")
				if err != nil {
					return err
				}
				return search.IndexField(ctx, tx, f.tenant, contact, email)
			})
			if err != nil {
				t.Fatal(err)
			}
			checkPersonSearch(t, f, id)
		})
	}
}
