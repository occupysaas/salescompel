package platform

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bulk"
	"salescompel/internal/metadata"
)

// emailTemplateFolders are the folder kinds seedEmailTemplates fills: one
// folder row per access type, and unfiled$public, which has none (D79-09).
var emailTemplateFolders = []string{"Public", "PublicInternal", "Shared", "Hidden", "unfiled$public"}

// seedEmailTemplates stores one text template per folder kind in f's
// tenant with the owner role, as a deploy does (EmailTemplate has no write
// API), and returns the template IDs by kind and the Organization ID that
// the unfiled template's FolderId holds.
func seedEmailTemplates(t *testing.T, f readFixture) (map[string]string, string) {
	t.Helper()
	ctx := context.Background()
	org := f.one("SELECT Id FROM Organization", "Id")
	ids := map[string]string{}
	err := metadata.OwnerTx(ctx, f.s.pool, f.tenant, func(tx pgx.Tx) error {
		for _, kind := range emailTemplateFolders {
			folderName, folderID := "unfiled$public", org
			var emailFolder any // null for unfiled$public
			if kind != "unfiled$public" {
				folderName, folderID = kind+"_Folder", testID("00l")
				emailFolder = folderID
				if _, e := tx.Exec(ctx, `INSERT INTO sc_setup.email_folders(tenant_id,id,developer_name,name,access_type,modified_by)
					VALUES($1,$2,$3::text,$3::text,$4,$5)`, f.tenant, folderID, folderName, kind, f.user); e != nil {
					return e
				}
			}
			id := testID("00X")
			if _, e := tx.Exec(ctx, `INSERT INTO sc_setup.email_templates(tenant_id,id,folder_name,folder_id,email_folder_id,developer_name,name,template_type,is_active,subject,body,content,created_by,modified_by)
				VALUES($1,$2,$3,$4,$5,$6::text,$6::text,'text',true,'Hello','Hello there',$7,$8,$8)`,
				f.tenant, id, folderName, folderID, emailFolder, "Template_"+strings.ReplaceAll(kind, "$", "_"), []byte("Hello there"), f.user); e != nil {
				return e
			}
			ids[kind] = id
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return ids, org
}

// sameIDs reports whether got and want hold the same IDs in any order.
func sameIDs(got, want []string) bool {
	got, want = slices.Clone(got), slices.Clone(want)
	slices.Sort(got)
	slices.Sort(want)
	return slices.Equal(got, want)
}

// templateRowIDs lists the Id of each row.
func templateRowIDs(rows []map[string]any) []string {
	out := []string{}
	for _, r := range rows {
		id, _ := r["Id"].(string)
		out = append(out, id)
	}
	return out
}

// emailTemplateBulkIDs runs q as a Bulk query job for u and returns the IDs
// in its results.
func emailTemplateBulkIDs(t *testing.T, u readFixture, q string) []string {
	t.Helper()
	ctx := context.Background()
	job := u.bulkMap(u.bulkJSON("POST", "jobs/query", `{"operation":"query","query":"`+q+`"}`), 200)["id"].(string)
	svc := u.s.Bulk()
	j, e := svc.Get(ctx, Principal{Tenant: u.tenant, User: u.user}, bulk.KindQuery, job)
	if e == nil {
		e = svc.ProcessQuery(ctx, &j, nil)
	}
	if e != nil {
		t.Fatal(e)
	}
	w := u.bulkJSON("GET", "jobs/query/"+job+"/results", "")
	lines := strings.Split(strings.TrimSpace(w.Body.String()), "\n")
	if w.Code != 200 || lines[0] != `"Id"` {
		t.Fatalf("bulk %s: %d %q", q, w.Code, w.Body.String())
	}
	out := []string{}
	for _, l := range lines[1:] {
		out = append(out, strings.Trim(l, `"`))
	}
	return out
}

// emailTemplateReads are the by-ID reads of one template: REST, a
// Composite subrequest and a Collections retrieve.
func emailTemplateReads(u readFixture, id string) map[string]func() (int, any) {
	return map[string]func() (int, any){
		"REST": func() (int, any) {
			return u.do("GET", "sobjects/EmailTemplate/"+id, "", false)
		},
		"Composite": func() (int, any) {
			return u.do("POST", "composite", `{"allOrNone":false,"compositeRequest":[{"method":"GET","url":"/services/data/v65.0/sobjects/EmailTemplate/`+id+`","referenceId":"r"}]}`, false)
		},
		"Collections": func() (int, any) {
			return u.do("GET", "composite/sobjects/EmailTemplate?ids="+id+"&fields=Id,Name", "", false)
		},
	}
}

// emailTemplateShown checks that u reads id on every path.
func emailTemplateShown(t *testing.T, u readFixture, what, id string) {
	t.Helper()
	if rows := flowRows(u, "SELECT Id FROM EmailTemplate WHERE Id = '"+id+"'"); len(rows) != 1 {
		t.Errorf("%s SOQL: %v", what, rows)
	}
	for path, read := range emailTemplateReads(u, id) {
		code, body := read()
		raw, _ := json.Marshal(body)
		if code != 200 || !strings.Contains(string(raw), `"Id":"`+id+`"`) || strings.Contains(string(raw), "errorCode") {
			t.Errorf("%s %s: %d %s", what, path, code, raw)
		}
	}
}

// emailTemplateHidden checks that u gets id on every path exactly as an ID
// that names no template (shr-11): hidden and missing look alike.
func emailTemplateHidden(t *testing.T, u readFixture, what, id string) {
	t.Helper()
	if rows := flowRows(u, "SELECT Id FROM EmailTemplate WHERE Id = '"+id+"'"); len(rows) != 0 {
		t.Errorf("%s SOQL: %v", what, rows)
	}
	unknown := testID("00X")
	hidden, missing := emailTemplateReads(u, id), emailTemplateReads(u, unknown)
	for path := range hidden {
		c1, b1 := hidden[path]()
		c2, b2 := missing[path]()
		j1, _ := json.Marshal(b1)
		j2, _ := json.Marshal(b2)
		if c1 != c2 || strings.ReplaceAll(string(j1), id, "ID") != strings.ReplaceAll(string(j2), unknown, "ID") {
			t.Errorf("%s %s differs from a missing ID: %d %s vs %d %s", what, path, c1, j1, c2, j2)
		}
	}
	if code, body := u.do("GET", "sobjects/EmailTemplate/"+id, "", false); code != 404 {
		t.Errorf("%s REST: %d %v, want 404", what, code, body)
	}
}

// TestEmailTemplateVisibilityEveryPath (Review Focus 2, D79-08): a standard
// user reads the templates of Public and PublicInternal folders and of
// unfiled$public, and gets the Shared and Hidden ones as not found, in
// SOQL, REST by ID, Composite, Collections retrieve and a Bulk query job.
// View All Data reads all of them. Another tenant's never appear.
func TestEmailTemplateVisibilityEveryPath(t *testing.T) {
	f, two := newWriteFixture(t), newWriteFixture(t)
	if f.tenant == two.tenant {
		t.Fatal("one tenant")
	}
	ids, org := seedEmailTemplates(t, f.readFixture)
	theirs, _ := seedEmailTemplates(t, two.readFixture)
	standard := f.newUser("template-standard", "Standard User")
	viewAll := flowViewUser(f, "template-view-all", "Template_View_All", "PermissionsViewAllData")
	readable := map[string]bool{"Public": true, "PublicInternal": true, "unfiled$public": true}
	for who, u := range map[string]readFixture{"standard": standard, "View All Data": viewAll} {
		var want []string
		for _, kind := range emailTemplateFolders {
			if who == "standard" && !readable[kind] {
				emailTemplateHidden(t, u, who+" "+kind, ids[kind])
			} else {
				emailTemplateShown(t, u, who+" "+kind, ids[kind])
				want = append(want, ids[kind])
			}
			emailTemplateHidden(t, u, who+" other tenant "+kind, theirs[kind])
		}
		if got := templateRowIDs(flowRows(u, "SELECT Id FROM EmailTemplate")); !sameIDs(got, want) {
			t.Errorf("%s SOQL: %v, want %v", who, got, want)
		}
		if got := emailTemplateBulkIDs(t, u, "SELECT Id FROM EmailTemplate"); !sameIDs(got, want) {
			t.Errorf("%s Bulk query: %v, want %v", who, got, want)
		}
	}
	// The unfiled template's FolderId is the Organization ID (D79-09).
	rows := flowRows(standard, "SELECT FolderId, FolderName FROM EmailTemplate WHERE Id = '"+ids["unfiled$public"]+"'")
	if len(rows) != 1 || rows[0]["FolderId"] != org || rows[0]["FolderName"] != "unfiled$public" {
		t.Errorf("unfiled template: %v, want FolderId %s", rows, org)
	}
}

// TestEmailTemplateObjectReadOnly (G79-06): EmailTemplate is queryable and
// neither createable, updateable nor deletable, and REST, Composite,
// Collections and Bulk refuse every write even with Modify All Data, with
// the codes those paths give an object that is not writable (D33-31).
func TestEmailTemplateObjectReadOnly(t *testing.T) {
	f := newWriteFixture(t)
	ids, _ := seedEmailTemplates(t, f.readFixture)
	id := ids["Public"]
	standard := f.newUser("template-describe", "Standard User")
	for who, u := range map[string]readFixture{"Modify All Data": f.readFixture, "standard": standard} {
		code, body := u.do("GET", "sobjects/EmailTemplate/describe", "", false)
		d, _ := body.(map[string]any)
		if code != 200 || d["name"] != "EmailTemplate" || d["queryable"] != true || d["createable"] != false || d["updateable"] != false || d["deletable"] != false {
			t.Fatalf("%s describe: %d %v", who, code, body)
		}
		for _, x := range d["fields"].([]any) {
			if fd := x.(map[string]any); fd["createable"] != false || fd["updateable"] != false {
				t.Fatalf("%s: EmailTemplate.%s is writable", who, fd["name"])
			}
		}
	}
	unchanged := "SELECT count(*)::int FROM sc_setup.email_templates WHERE tenant_id=$1 AND name LIKE 'Template_%' AND subject='Hello'"
	before := f.setupCount(unchanged)
	data := `{"Name":"Changed","Subject":"Changed"}`
	code, body := f.do("POST", "sobjects/EmailTemplate", data, false)
	wantFailure(t, "REST create", code, body, 403, "INSUFFICIENT_ACCESS_OR_READONLY")
	code, body = f.do("PATCH", "sobjects/EmailTemplate/"+id, data, false)
	wantFailure(t, "REST update", code, body, 403, "INSUFFICIENT_ACCESS_OR_READONLY")
	code, body = f.do("DELETE", "sobjects/EmailTemplate/"+id, "", false)
	wantFailure(t, "REST delete", code, body, 403, "INSUFFICIENT_ACCESS_OR_READONLY")
	for _, s := range []struct{ method, path, data string }{
		{"POST", "EmailTemplate", data},
		{"PATCH", "EmailTemplate/" + id, data},
		{"DELETE", "EmailTemplate/" + id, ""},
	} {
		req := `{"allOrNone":false,"compositeRequest":[{"method":"` + s.method + `","url":"/services/data/v65.0/sobjects/` + s.path + `","referenceId":"r"`
		if s.data != "" {
			req += `,"body":` + s.data
		}
		code, body = f.do("POST", "composite", req+`}]}`, false)
		if status, errorCode := compositeFailure(t, code, body); status != 403 || errorCode != "INSUFFICIENT_ACCESS_OR_READONLY" {
			t.Fatalf("Composite %s: %d %s", s.method, status, errorCode)
		}
	}
	code, body = f.do("POST", "composite/sobjects", `{"allOrNone":false,"records":[{"attributes":{"type":"EmailTemplate"},"Name":"Changed"}]}`, false)
	if got := collectionsFailure(t, code, body); got != "INSUFFICIENT_ACCESS_OR_READONLY" {
		t.Fatalf("Collections create: %s", got)
	}
	code, body = f.do("PATCH", "composite/sobjects", `{"allOrNone":false,"records":[{"attributes":{"type":"EmailTemplate"},"Id":"`+id+`","Name":"Changed"}]}`, false)
	if got := collectionsFailure(t, code, body); got != "INSUFFICIENT_ACCESS_OR_READONLY" {
		t.Fatalf("Collections update: %s", got)
	}
	code, body = f.do("DELETE", "composite/sobjects?ids="+id, "", false)
	if got := collectionsFailure(t, code, body); got != "INSUFFICIENT_ACCESS_OR_READONLY" {
		t.Fatalf("Collections delete: %s", got)
	}
	for operation, need := range map[string]string{"insert": "create", "update": "update", "delete": "delete"} {
		w := f.bulkJSON("POST", "jobs/ingest", `{"object":"EmailTemplate","operation":"`+operation+`"}`)
		var out any
		if e := json.Unmarshal(w.Body.Bytes(), &out); e != nil {
			t.Fatalf("bulk %s: %s", operation, w.Body.String())
		}
		wantFailure(t, "Bulk "+operation, w.Code, out, 400, "INVALIDJOB")
		if !strings.Contains(w.Body.String(), "No "+need+" access for object:EmailTemplate") {
			t.Fatalf("bulk %s: %s", operation, w.Body.String())
		}
	}
	if after := f.setupCount(unchanged); before != len(emailTemplateFolders) || after != before {
		t.Fatalf("templates %d, then %d", before, after)
	}
}
