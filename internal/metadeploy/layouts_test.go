package metadeploy

import (
	"reflect"
	"salescompel/internal/layout"
	"strings"
	"testing"
)

func TestDeployLayout(t *testing.T) {
	f := setup(t)
	const src = "<Layout><layoutSections><label>Basics</label><layoutColumns><layoutItems><field>Name</field><behavior>Required</behavior></layoutItems><layoutItems><emptySpace>true</emptySpace></layoutItems><layoutItems><field>Phone</field></layoutItems></layoutColumns><layoutColumns><layoutItems><field>Website</field></layoutItems><layoutItems><field>MissingStandard</field></layoutItems></layoutColumns></layoutSections></Layout>"
	r := f.component("Layout", "layouts/Account-Example.layout", src)
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	var b layout.Body
	if err := f.Pool.QueryRow(f.ctx, "select body from sc_setup.layouts where tenant_id=$1 and name='Example'", f.tenant).Scan(&b); err != nil {
		t.Fatal(err)
	}
	if len(b.Detail) != 1 || !reflect.DeepEqual(b.Detail[0].Rows, [][]string{{"Name", "Website"}, {"Phone"}}) {
		t.Fatal(b)
	}
	b.Detail[0].Rows = b.Detail[0].Rows[:1]
	tx, err := f.Pool.Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(f.ctx)
	if _, err = layout.SetBodyTx(f.ctx, tx, f.tenant, "Account", "Example", b); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(f.ctx); err != nil {
		t.Fatal(err)
	}
	a, _ := f.retrieve(member("Layout", "Account-Example"))
	v := string(a.Files["layouts/Account-Example.layout"])
	if strings.Contains(v, ">Phone<") || !strings.Contains(v, ">Required<") || !strings.Contains(v, "emptySpace") {
		t.Fatal(v)
	}
}
func TestLayoutInsertedFieldPosition(t *testing.T) {
	f := setup(t)
	r := f.component("Layout", "layouts/Account-Example.layout", "<Layout><layoutSections><label>Info</label><layoutColumns><layoutItems><field>Name</field><behavior>Required</behavior></layoutItems></layoutColumns></layoutSections><relatedLists><relatedList>Contacts</relatedList><fields>Name</fields></relatedLists></Layout>")
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	var b layout.Body
	if err := f.Pool.QueryRow(f.ctx, "select body from sc_setup.layouts where tenant_id=$1 and name='Example'", f.tenant).Scan(&b); err != nil {
		t.Fatal(err)
	}
	if len(b.Related) != 1 || b.Related[0].Relationship != "Contacts" {
		t.Fatal(b.Related)
	}
	b.Detail[0].Rows = [][]string{{"Phone"}, {"Name"}}
	tx, err := f.Pool.Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(f.ctx)
	if _, err = layout.SetBodyTx(f.ctx, tx, f.tenant, "Account", "Example", b); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(f.ctx); err != nil {
		t.Fatal(err)
	}
	a, _ := f.retrieve(member("Layout", "Account-Example"))
	v := string(a.Files["layouts/Account-Example.layout"])
	if strings.Index(v, ">Phone<") < 0 || strings.Index(v, ">Phone<") > strings.Index(v, ">Name<") {
		t.Fatal(v)
	}
}
