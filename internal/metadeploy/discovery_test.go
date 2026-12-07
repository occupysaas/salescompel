package metadeploy

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"os"
	"salescompel/internal/mdapi"
	"strings"
	"testing"
)

func TestDiscoveryRecordsRole(t *testing.T) {
	f := setup(t)
	r := f.component("Flow", "flows/Example.flow", "<Flow/>")
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	pool, err := pgxpool.New(f.ctx, os.Getenv("TEST_RECORDS_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	tx, err := pool.Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(f.ctx)
	if _, err = tx.Exec(f.ctx, "select set_config('salescompel.tenant_id',$1,true)", f.tenant); err != nil {
		t.Fatal(err)
	}
	d, err := DescribeMetadata(f.ctx, tx, f.tenant)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][2]string{"Profile": {"profiles", "profile"}, "Layout": {"layouts", "layout"}, "PermissionSet": {"permissionsets", "permissionset"}, "Flow": {"flows", "flow"}, "CustomObjectTranslation": {"objectTranslations", "objectTranslation"}, "Translations": {"translations", "translation"}, "CustomObject": {"objects", "object"}}
	for _, typ := range d.MetadataObjects {
		if expected, ok := want[typ.XMLNameValue]; ok {
			if typ.DirectoryName != expected[0] || typ.Suffix != expected[1] {
				t.Fatal(typ)
			}
			delete(want, typ.XMLNameValue)
		}
	}
	if len(want) > 0 {
		t.Fatal(want)
	}
	for _, kind := range []string{"Flow", "Profile", "PermissionSet", "CustomObject", "CustomField", "RecordType", "Layout", "Translations"} {
		props, err := ListMetadata(f.ctx, tx, f.tenant, []mdapi.ListQuery{{Type: kind}})
		if err != nil || kind == "Flow" && len(props) != 1 || kind == "Translations" && len(props) != 0 {
			t.Fatal(kind, props, err)
		}
	}
}
func TestStoredObjectChildDiscovery(t *testing.T) {
	f := setup(t)
	r := f.files(map[string]string{"objects/Account.object": "<CustomObject><listViews><fullName>Example</fullName><columns>Name</columns></listViews></CustomObject>"})
	if !r.Success {
		t.Fatal(r.Details)
	}
	p, err := ListMetadata(f.ctx, f.Pool, f.tenant, []mdapi.ListQuery{{Type: "ListView"}})
	if err != nil || len(p) != 1 || p[0].FullName != "Account.Example" {
		t.Fatal(p, err)
	}
	a, rres := f.retrieve(member("ListView", "Account.Example"))
	if len(rres.Messages) != 0 || !strings.Contains(string(a.Files["objects/Account.object"]), "<listViews>") {
		t.Fatal(rres.Messages, a.Files)
	}
}
