package migration

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/metadata"
)

// emailTemplatesAt is the manifest index of the email templates migration,
// so the tests stay right when it is renumbered at merge.
func emailTemplatesAt(t *testing.T) int {
	t.Helper()
	isTemplates := func(c change) bool { return c.entry.Name == "email templates" }
	m := manifest()
	at := slices.IndexFunc(m, isTemplates)
	if at < 0 || slices.IndexFunc(m[at+1:], isTemplates) >= 0 {
		t.Fatal("no single email templates migration in the manifest")
	}
	return at
}

// emailTemplateFolder inserts a folder row as the deploy worker would.
func emailTemplateFolder(p *pgxpool.Pool, tenant, id, developerName, accessType string) error {
	_, err := p.Exec(context.Background(), `INSERT INTO sc_setup.email_folders(tenant_id,id,developer_name,name,access_type,modified_by)
 VALUES($1,$2,$3::text,$3::text,$4,'005000000000001AAA')`, tenant, id, developerName, accessType)
	return err
}

// emailTemplateRow inserts a template row; folder nil files it in
// unfiled$public under the Organization ID.
func emailTemplateRow(p *pgxpool.Pool, tenant, id string, folder *string, developerName string) error {
	folderName, folderID := "unfiled$public", "00D000000000001AAA"
	if folder != nil {
		folderName, folderID = "Folder_"+*folder, *folder
	}
	_, err := p.Exec(context.Background(), `INSERT INTO sc_setup.email_templates(tenant_id,id,folder_name,folder_id,email_folder_id,developer_name,name,template_type,content,created_by,modified_by)
 VALUES($1,$2,$3,$4,$5,$6::text,$6::text,'text',convert_to('Hello there','UTF8'),'005000000000001AAA','005000000000001AAA')`,
		tenant, id, folderName, folderID, folder, developerName)
	return err
}

// TestEmailTemplatesUpgrade (Review Focus 6): an upgraded tenant's
// EmailTemplate catalog rows equal a tenant seeded after the migration,
// ignoring IDs. A component an earlier EmailTemplate deploy stored keeps its
// exact bytes, and no template or folder row is made from it (D79-19).
func TestEmailTemplatesUpgrade(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := up(ctx, p, manifest()[:1]); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('upgraded')")
	if err := up(ctx, p, manifest()[:emailTemplatesAt(t)]); err != nil {
		t.Fatal(err)
	}
	html := []byte("<html><body><p>Thanks for visiting our booth at the spring fair.</p></body></html>")
	if _, err := p.Exec(ctx, `INSERT INTO sc_setup.metadata_components(tenant_id,type,full_name,path,content,sha256,modified_by,modified_at)
 VALUES('upgraded','EmailTemplate','F/T','email/F/T.email',$1,'sha-legacy','actor','2026-01-02T03:04:05Z')`, html); err != nil {
		t.Fatal(err)
	}
	legacy := func() (string, []byte) {
		t.Helper()
		var row string
		var content []byte
		if err := p.QueryRow(ctx, `SELECT row(tenant_id,type,full_name,path,sha256,modified_by,modified_at)::text,content
 FROM sc_setup.metadata_components WHERE tenant_id='upgraded'`).Scan(&row, &content); err != nil {
			t.Fatal(err)
		}
		return row, content
	}
	beforeRow, beforeContent := legacy()
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	seedTenant(t, p, "fresh")

	for _, query := range []string{
		"SELECT jsonb_agg(to_jsonb(o)-'id'-'tenant_id') FROM sc_catalog.objects o WHERE tenant_id=$1 AND api_name='EmailTemplate'",
		"SELECT jsonb_agg(jsonb_build_array(f.api_name,f.physical_column,f.definition,f.ordinal) ORDER BY f.ordinal,f.api_name) FROM sc_catalog.fields f JOIN sc_catalog.objects o ON o.tenant_id=f.tenant_id AND o.id=f.object_id WHERE o.tenant_id=$1 AND o.api_name='EmailTemplate'",
	} {
		var upgraded, fresh []byte
		if err := p.QueryRow(ctx, query, "upgraded").Scan(&upgraded); err != nil {
			t.Fatal(err)
		}
		if err := p.QueryRow(ctx, query, "fresh").Scan(&fresh); err != nil {
			t.Fatal(err)
		}
		if len(upgraded) == 0 || string(upgraded) == "null" || string(upgraded) != string(fresh) {
			t.Errorf("%s\nupgraded %s\nfresh    %s", query, upgraded, fresh)
		}
	}
	// Both sides hold every field of the seed, and no storage-only column.
	want := -1
	for _, o := range metadata.SetupObjects() {
		if o.Name == "EmailTemplate" {
			want = len(o.Fields)
		}
	}
	for _, tenant := range []string{"upgraded", "fresh"} {
		var fields, storage int
		if err := p.QueryRow(ctx, `SELECT count(*),count(*) FILTER(WHERE f.physical_column IN ('content','email_folder_id','letterhead','has_attachments'))
 FROM sc_catalog.fields f JOIN sc_catalog.objects o ON o.tenant_id=f.tenant_id AND o.id=f.object_id
 WHERE o.tenant_id=$1 AND o.api_name='EmailTemplate' AND o.physical_schema='sc_setup' AND o.physical_table='email_templates' AND o.prefix='00X'`, tenant).Scan(&fields, &storage); err != nil {
			t.Fatal(err)
		}
		if want < 1 || fields != want || storage != 0 {
			t.Fatalf("%s: %d fields, want %d; %d storage-only", tenant, fields, want, storage)
		}
	}

	afterRow, afterContent := legacy()
	if afterRow != beforeRow || !bytes.Equal(afterContent, html) || !bytes.Equal(beforeContent, html) {
		t.Fatalf("legacy component changed:\nbefore %s\nafter  %s\n%q", beforeRow, afterRow, afterContent)
	}
	var templates, folders int
	if err := p.QueryRow(ctx, "SELECT (SELECT count(*) FROM sc_setup.email_templates),(SELECT count(*) FROM sc_setup.email_folders)").Scan(&templates, &folders); err != nil {
		t.Fatal(err)
	}
	if templates != 0 || folders != 0 {
		t.Fatalf("%d templates and %d folders made from stored components", templates, folders)
	}
}

// TestEmailTemplatesIsolation: the records login reads only its tenant's
// folders and templates and can write neither table.
func TestEmailTemplatesIsolation(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('t1'),('t2')")
	f1, f2 := "00l000000000001AAA", "00l000000000002AAA"
	for _, err := range []error{
		emailTemplateFolder(p, "t1", f1, "Sales", "Public"),
		emailTemplateFolder(p, "t2", f2, "Sales", "Public"),
		emailTemplateRow(p, "t1", "00X000000000001AAA", &f1, "Welcome"),
		emailTemplateRow(p, "t2", "00X000000000002AAA", &f2, "Welcome"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	asRecords := func() pgx.Tx {
		tx, err := p.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec(ctx, "SET LOCAL ROLE salescompel_records"); err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id','t1',true)"); err != nil {
			t.Fatal(err)
		}
		return tx
	}
	tx := asRecords()
	defer func() { tx.Rollback(ctx) }()
	for _, table := range []string{"sc_setup.email_folders", "sc_setup.email_templates"} {
		var seen string
		if err := tx.QueryRow(ctx, "SELECT coalesce(string_agg(tenant_id,','),'') FROM "+table).Scan(&seen); err != nil || seen != "t1" {
			t.Fatal(table, seen, err)
		}
	}
	if _, err := tx.Exec(ctx, "INSERT INTO sc_setup.email_folders(tenant_id,id,developer_name,name,access_type) VALUES('t1','00l000000000003AAA','Other','Other','Public')"); sqlState(err) != "42501" {
		t.Fatal(err)
	}
	tx.Rollback(ctx)
	tx = asRecords()
	if _, err := tx.Exec(ctx, `INSERT INTO sc_setup.email_templates(tenant_id,id,folder_name,folder_id,developer_name,name,template_type,content,created_by,modified_by)
 VALUES('t1','00X000000000003AAA','unfiled$public','00D000000000001AAA','Other','Other','text',convert_to('x','UTF8'),'a','a')`); sqlState(err) != "42501" {
		t.Fatal(err)
	}
}

// TestEmailTemplateFolderInUse: a folder that a template names can't be
// deleted; an empty one can, and a tenant delete removes both.
func TestEmailTemplateFolderInUse(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('f')")
	used, empty := "00l000000000001AAA", "00l000000000002AAA"
	for _, err := range []error{
		emailTemplateFolder(p, "f", used, "Used", "Public"),
		emailTemplateFolder(p, "f", empty, "Empty", "Public"),
		emailTemplateRow(p, "f", "00X000000000001AAA", &used, "Welcome"),
		emailTemplateRow(p, "f", "00X000000000002AAA", nil, "Unfiled"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.Exec(ctx, "DELETE FROM sc_setup.email_folders WHERE tenant_id='f' AND id=$1", used); sqlState(err) != "23503" {
		t.Fatal(err)
	}
	productExec(t, p, "DELETE FROM sc_setup.email_folders WHERE tenant_id='f' AND id='"+empty+"'",
		"DELETE FROM tenants WHERE id='f'")
	var left int
	if err := p.QueryRow(ctx, "SELECT (SELECT count(*) FROM sc_setup.email_folders)+(SELECT count(*) FROM sc_setup.email_templates)").Scan(&left); err != nil || left != 0 {
		t.Fatal(left, err)
	}
}

// TestEmailTemplateChecks: unknown types, access types and folder access
// fail, as does a folder key that differs from FolderId; Hidden is accepted.
func TestEmailTemplateChecks(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('c')")
	folder, other := "00l000000000001AAA", "00l000000000002AAA"
	for _, err := range []error{
		emailTemplateFolder(p, "c", folder, "Shown", "PublicInternal"),
		emailTemplateFolder(p, "c", other, "Hidden_Folder", "Hidden"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	productExec(t, p, "INSERT INTO sc_setup.email_folders(tenant_id,id,developer_name,name,access_type,public_folder_access) VALUES('c','00l000000000003AAA','Open','Open','Public','ReadWrite')")
	template := `INSERT INTO sc_setup.email_templates(tenant_id,id,folder_name,folder_id,email_folder_id,developer_name,name,template_type,ui_type,content,created_by,modified_by)
 VALUES('c',$1,'Shown',$2,$3,$4::text,$4::text,$5,$6,convert_to('x','UTF8'),'a','a')`
	filed := `INSERT INTO sc_setup.email_templates(tenant_id,id,folder_name,folder_id,email_folder_id,developer_name,name,template_type,content,created_by,modified_by)
 VALUES('c',$1,$2,$3,$4,$5::text,$5::text,'text',convert_to('x','UTF8'),'a','a')`
	for name, run := range map[string]func() error{
		"access type": func() error {
			return emailTemplateFolder(p, "c", "00l000000000004AAA", "Bad_Access", "Private")
		},
		"public folder access": func() error {
			_, err := p.Exec(ctx, "INSERT INTO sc_setup.email_folders(tenant_id,id,developer_name,name,access_type,public_folder_access) VALUES('c','00l000000000005AAA','Bad_Share','Bad','Public','Write')")
			return err
		},
		"folder id prefix": func() error {
			return emailTemplateFolder(p, "c", "00X000000000006AAA", "Bad_Prefix", "Public")
		},
		"template type": func() error {
			_, err := p.Exec(ctx, template, "00X000000000001AAA", folder, folder, "Bad_Type", "rich", "Aloha")
			return err
		},
		"ui type": func() error {
			_, err := p.Exec(ctx, template, "00X000000000002AAA", folder, folder, "Bad_Ui", "html", "Classic")
			return err
		},
		"folder key": func() error {
			_, err := p.Exec(ctx, template, "00X000000000003AAA", folder, other, "Bad_Folder", "html", "Aloha")
			return err
		},
		"null folder key, named folder": func() error {
			_, err := p.Exec(ctx, filed, "00X000000000008AAA", "Shown", "00D000000000001AAA", nil, "Bad_Null_Key")
			return err
		},
		"unfiled with a folder key": func() error {
			_, err := p.Exec(ctx, filed, "00X000000000009AAA", "unfiled$public", folder, folder, "Bad_Unfiled_Key")
			return err
		},
		"unfiled under a folder id": func() error {
			_, err := p.Exec(ctx, filed, "00X00000000000AAAA", "unfiled$public", folder, nil, "Bad_Unfiled_Id")
			return err
		},
		"folder named unfiled": func() error {
			return emailTemplateFolder(p, "c", "00l000000000008AAA", "UNFILED$PUBLIC", "Public")
		},
		"template id prefix": func() error {
			_, err := p.Exec(ctx, template, "00l000000000007AAA", folder, folder, "Bad_Id", "text", "Aloha")
			return err
		},
	} {
		if err := run(); sqlState(err) != "23514" {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Every documented value is accepted.
	for i, kind := range []struct{ templateType, uiType string }{{"text", "Aloha"}, {"html", "SFX"}, {"custom", "SFX_Sample"}, {"visualforce", "Aloha"}} {
		id := "00X00000000001" + string(rune('0'+i)) + "AAA"
		if _, err := p.Exec(ctx, template, id, folder, folder, "Good_"+kind.templateType, kind.templateType, kind.uiType); err != nil {
			t.Fatal(kind, err)
		}
	}
	if err := emailTemplateRow(p, "c", "00X000000000020AAA", &other, "In_Hidden"); err != nil {
		t.Fatal(err)
	}
	if err := emailTemplateRow(p, "c", "00X000000000021AAA", nil, "Unfiled"); err != nil {
		t.Fatal(err)
	}
}

// TestEmailTemplateDeveloperNameUnique: a developer name is unique in a
// tenant across folders and in any case; another tenant may use it.
func TestEmailTemplateDeveloperNameUnique(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('u1'),('u2')")
	a, b, c := "00l000000000001AAA", "00l000000000002AAA", "00l000000000003AAA"
	for _, err := range []error{
		emailTemplateFolder(p, "u1", a, "A", "Public"),
		emailTemplateFolder(p, "u1", b, "B", "Public"),
		emailTemplateFolder(p, "u2", c, "A", "Public"),
		emailTemplateRow(p, "u1", "00X000000000001AAA", &a, "Welcome"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := emailTemplateRow(p, "u1", "00X000000000002AAA", &b, "WELCOME"); sqlState(err) != "23505" {
		t.Fatal("other folder, other case:", err)
	}
	if err := emailTemplateRow(p, "u1", "00X000000000003AAA", nil, "welcome"); sqlState(err) != "23505" {
		t.Fatal("unfiled:", err)
	}
	if err := emailTemplateRow(p, "u2", "00X000000000004AAA", &c, "Welcome"); err != nil {
		t.Fatal("other tenant:", err)
	}
	// Folder developer names are unique per tenant in any case, too.
	if err := emailTemplateFolder(p, "u1", "00l000000000004AAA", "a", "Public"); sqlState(err) != "23505" {
		t.Fatal("folder:", err)
	}
}

// TestEmailTemplatePrefixClash: a custom object that adopted 00X before this
// migration stops it with a message naming the tenant and the object.
func TestEmailTemplatePrefixClash(t *testing.T) {
	p := testPool(t)
	if err := up(t.Context(), p, manifest()[:1]); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('templates-clash')")
	if err := up(t.Context(), p, manifest()[:emailTemplatesAt(t)]); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, `INSERT INTO sc_catalog.objects(id,tenant_id,api_name,label,plural_label,standard,physical_schema,physical_table,prefix,searchable)
 VALUES(md5('object:templates-clash:Clash__c'),'templates-clash','Clash__c','Clash','Clashes',false,'sc_custom','clash','00X',false)`)
	err := Up(t.Context(), p)
	if err == nil || !strings.Contains(err.Error(), "templates-clash") || !strings.Contains(err.Error(), "Clash__c") || !strings.Contains(err.Error(), "00X") {
		t.Fatalf("Up = %v, want the 00X clash named", err)
	}
}
