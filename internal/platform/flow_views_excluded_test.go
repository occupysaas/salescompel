package platform

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"salescompel/internal/metadata"
)

// TestFlowViewsNoSharingSettings: the flow views have no owners, so no
// org-wide default, sharing rule or layout setting resolves them.
func TestFlowViewsNoSharingSettings(t *testing.T) {
	snap := metadata.Snapshot{Tenant: "t", Objects: append([]metadata.Object{{Name: "Account", Schema: "public", Table: "accounts"}}, metadata.FlowViews("t")...)}
	for _, name := range []string{metadata.FlowDefinitionViewObject, metadata.FlowVersionViewObject} {
		if _, e := snap.Object(name); e != nil {
			t.Fatalf("%s not in the snapshot: the test proves nothing", name)
		}
		if _, e := recordObject(snap, name); e == nil || !strings.Contains(e.Error(), "unknown record object") {
			t.Errorf("%s: %v", name, e)
		}
	}
	if _, e := recordObject(snap, "Account"); e != nil {
		t.Fatal(e)
	}
}

// changeWindow is a getUpdated/getDeleted query string around now.
func changeWindow() string {
	now := time.Now().UTC()
	return "?start=" + url.QueryEscape(now.Add(-time.Hour).Format("2006-01-02T15:04:05.000Z")) +
		"&end=" + url.QueryEscape(now.Add(time.Hour).Format("2006-01-02T15:04:05.000Z"))
}

// TestFlowViewsChangesEmpty: the flow views are not replicateable, so
// getUpdated and getDeleted list nothing for a reader, even with flows
// stored, and never read a bin; a user who can't read them gets NOT_FOUND.
func TestFlowViewsChangesEmpty(t *testing.T) {
	f := newWriteFixture(t)
	f.sqlAs("UPDATE sc_catalog.settings SET created_at=now()-interval '10 days' WHERE tenant_id=$1", f.tenant)
	deployFlowVersions(t, f.readFixture, "Flow_View_Changes", "One", "Two")
	standard := f.newUser("flow-changes-standard", "Standard User")
	for _, name := range []string{metadata.FlowDefinitionViewObject, metadata.FlowVersionViewObject} {
		code, body := f.do("GET", "sobjects/"+name+"/updated"+changeWindow(), "", false)
		if got, ok := asMap(t, body)["ids"].([]any); code != 200 || !ok || len(got) != 0 {
			t.Fatalf("%s getUpdated: %d %v", name, code, body)
		}
		code, body = f.do("GET", "sobjects/"+name+"/deleted"+changeWindow(), "", false)
		if got, ok := asMap(t, body)["deletedRecords"].([]any); code != 200 || !ok || len(got) != 0 {
			t.Fatalf("%s getDeleted: %d %v", name, code, body)
		}
		for _, kind := range []string{"updated", "deleted"} {
			code, body = standard.do("GET", "sobjects/"+name+"/"+kind+changeWindow(), "", false)
			wantFailure(t, "standard user "+name+" "+kind, code, body, 404, "NOT_FOUND")
		}
	}
}

// TestFlowViewsRecordBinUnaffected: with the flow views in the catalog, a
// record delete, getDeleted and undelete still work. Each walks the bins of
// the recyclable objects, and the views have none.
func TestFlowViewsRecordBinUnaffected(t *testing.T) {
	f := newWriteFixture(t)
	f.sqlAs("UPDATE sc_catalog.settings SET created_at=now()-interval '10 days' WHERE tenant_id=$1", f.tenant)
	deployFlowVersions(t, f.readFixture, "Flow_View_Bin", "One")
	id := deletedAccount(t, f, "Flow View Bin")
	code, body := f.do("GET", "sobjects/Account/deleted"+changeWindow(), "", false)
	recs, _ := asMap(t, body)["deletedRecords"].([]any)
	if code != 200 || len(recs) != 1 || recs[0].(map[string]any)["id"] != id {
		t.Fatalf("getDeleted: %d %v", code, body)
	}
	code, text := f.partner(f.token, "undelete", ids(id))
	if code != 200 || !strings.Contains(text, "<id>"+id+"</id><success>true</success>") {
		t.Fatal("undelete", code, text)
	}
}
