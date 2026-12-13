package migration

import (
	"salescompel/internal/mdapi"
	"strings"
	"testing"
)

func TestValidationRulesMigration(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := up(ctx, p, manifest()[:25]); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('a'),('b')")
	productExec(t, p, "INSERT INTO sc_catalog.objects(id,tenant_id,api_name,label,plural_label,standard,physical_schema,physical_table,prefix) VALUES('account','a','Account','Account','Accounts',true,'public','accounts','001')")
	const source = `<CustomObject xmlns="http://soap.sforce.com/2006/04/metadata"><validationRules><fullName>Limit</fullName><active>true</active><description>A &amp; B</description><errorConditionFormula>Name &lt;&gt; ""</errorConditionFormula><errorMessage>Required</errorMessage><errorDisplayField>Name</errorDisplayField></validationRules></CustomObject>`
	component := func(source string) string {
		n, err := mdapi.ParseTree("objects/Account.object", []byte(source))
		if err != nil {
			t.Fatal(err)
		}
		return string(n.Children[0].Marshal())
	}
	doc := component(source)
	for name, content := range map[string]string{"Case.Stored": doc, "Account.Limit": doc, "Account.LIMIT": doc, "Account.Broken": "<", "Account": doc, "Account.a.b": doc,
		"Account.Invalid": component(strings.Replace(source, "<active>true", "<active>maybe", 1)),
		"Account.Double":  component(strings.Replace(source, "</active>", "</active><active>true</active>", 1))} {
		_, err := p.Exec(ctx, `INSERT INTO sc_setup.metadata_components(tenant_id,type,full_name,path,content,sha256,modified_by) VALUES('a','ValidationRule',$1,'path',$2,'digest','actor')`, name, []byte(content))
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	var ok bool
	if err := p.QueryRow(ctx, `SELECT active AND description='A & B' AND formula='Name <> ""' AND error_message='Required' AND error_display_field='Name' AND modified_by='actor' FROM sc_catalog.validation_rules WHERE tenant_id='a' AND object='Account' AND name IN ('Limit','LIMIT')`).Scan(&ok); err != nil || !ok {
		t.Fatal(ok, err)
	}
	var left string
	if err := p.QueryRow(ctx, `SELECT string_agg(full_name, ',' ORDER BY full_name COLLATE "C") FROM sc_setup.metadata_components`).Scan(&left); err != nil || (left != "Account,Account.Broken,Account.Double,Account.Invalid,Account.LIMIT,Account.a.b,Case.Stored" && left != "Account,Account.Broken,Account.Double,Account.Invalid,Account.Limit,Account.a.b,Case.Stored") {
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
