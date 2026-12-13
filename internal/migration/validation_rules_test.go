package migration

import "testing"

func TestValidationRulesMigration(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := up(ctx, p, manifest()[:25]); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('a'),('b')")
	const doc = `<validationRules xmlns="http://soap.sforce.com/2006/04/metadata"><fullName>Limit</fullName><active>true</active><description>A &amp; B</description><errorConditionFormula>Name &lt;&gt; ""</errorConditionFormula><errorMessage>Required</errorMessage><errorDisplayField>Name</errorDisplayField></validationRules>`
	for name, content := range map[string]string{"Limit": doc, "Broken": "<"} {
		_, err := p.Exec(ctx, `INSERT INTO sc_setup.metadata_components(tenant_id,type,full_name,path,content,sha256,modified_by) VALUES('a','ValidationRule',$1,'path',$2,'digest','actor')`, "Account."+name, []byte(content))
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	var ok bool
	if err := p.QueryRow(ctx, `SELECT active AND description='A & B' AND formula='Name <> ""' AND error_message='Required' AND error_display_field='Name' AND modified_by='actor' FROM sc_catalog.validation_rules WHERE tenant_id='a' AND object='Account' AND name='Limit'`).Scan(&ok); err != nil || !ok {
		t.Fatal(ok, err)
	}
	var left string
	if err := p.QueryRow(ctx, "SELECT full_name FROM sc_setup.metadata_components").Scan(&left); err != nil || left != "Account.Broken" {
		t.Fatal(left, err)
	}
	tx, err := p.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SET LOCAL ROLE salescompel_records"); err != nil {
		t.Fatal(err)
	}
	for tenant, want := range map[string]int{"a": 1, "b": 0} {
		if _, err = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
			t.Fatal(err)
		}
		var count int
		if err = tx.QueryRow(ctx, "SELECT count(*) FROM sc_catalog.validation_rules").Scan(&count); err != nil || count != want {
			t.Fatal(count, err)
		}
	}
	if _, err = tx.Exec(ctx, "INSERT INTO sc_catalog.validation_rules DEFAULT VALUES"); sqlState(err) != "42501" {
		t.Fatal(err)
	}
}
