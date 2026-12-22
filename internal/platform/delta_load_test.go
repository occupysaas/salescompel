package platform

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"salescompel/internal/extract"
	"salescompel/internal/reconcile"
)

// A base is extracted from one SalesCompel tenant and loaded into another.
// Then the source changes, a delta is extracted since the base and loaded,
// and the target equals base plus delta. Reconcile --base agrees.
func TestDeltaLoadEndToEnd(t *testing.T) {
	ctx := context.Background()
	srcFx, dstFx := newWriteFixture(t), newWriteFixture(t)
	s := dstFx.s
	setTestBlobStore(t, s)
	dst := Principal{Tenant: dstFx.tenant}
	h, srcH := dstFx.h, srcFx.h
	srcToken, dstToken := srcFx.token, dstFx.token
	for _, tenant := range []string{srcFx.tenant, dstFx.tenant} {
		if _, err := s.pool.Exec(ctx, "UPDATE sc_catalog.settings SET created_at=now()-interval '2 days' WHERE tenant_id=$1", tenant); err != nil {
			t.Fatal(err)
		}
	}
	api := func(token, method, path, body string, want int) map[string]any {
		t.Helper()
		hh := h
		if token == srcToken {
			hh = srcH
		}
		w := bodyValidationRequest(t, hh, method, apiBase+path, body, token)
		if w.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
		out := map[string]any{}
		json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	create := func(object, body string) string {
		t.Helper()
		id, _ := api(srcToken, "POST", "sobjects/"+object, body, http.StatusCreated)["id"].(string)
		return id
	}
	// rows reads the target through its API, deleted rows included.
	rows := func(soql string) []map[string]any {
		t.Helper()
		w := bodyValidationRequest(t, h, "GET", apiBase+"queryAll?q="+url.QueryEscape(soql), "", dstToken)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", soql, w.Code, w.Body)
		}
		var out struct {
			Records []map[string]any `json:"records"`
		}
		json.Unmarshal(w.Body.Bytes(), &out)
		return out.Records
	}
	one := func(soql string) map[string]any {
		t.Helper()
		r := rows(soql)
		if len(r) != 1 {
			t.Fatalf("%s: %v", soql, r)
		}
		return r[0]
	}
	b64 := func(v string) string { return base64.StdEncoding.EncodeToString([]byte(v)) }

	// The target starts empty, so reconcile finds no record of its own.
	api(dstToken, "DELETE", "sobjects/Account/"+dstFx.account, "", http.StatusNoContent)
	changed := create("Account", `{"Name":"Before"}`)
	gone := create("Account", `{"Name":"Gone"}`)
	home := create("Account", `{"Name":"Home"}`)
	newHome := create("Account", `{"Name":"New Home"}`)
	create("Contact", `{"LastName":"Orphan","AccountId":"`+gone+`"}`)
	mover := create("Contact", `{"LastName":"Mover","AccountId":"`+home+`"}`)
	v1 := create("ContentVersion", `{"Title":"Brief","PathOnClient":"brief.txt","VersionData":"`+b64("one")+`"}`)
	doc, _ := api(srcToken, "GET", "sobjects/ContentVersion/"+v1, "", http.StatusOK)["ContentDocumentId"].(string)
	if doc == "" {
		t.Fatal("no document for the first version")
	}
	oldDoc := create("ContentVersion", `{"Title":"Old","PathOnClient":"old.txt","VersionData":"`+b64("old")+`"}`)
	oldDocID, _ := api(srcToken, "GET", "sobjects/ContentVersion/"+oldDoc, "", http.StatusOK)["ContentDocumentId"].(string)

	server := httptest.NewServer(srcH)
	defer server.Close()
	c, err := extract.NewClient(server.URL, srcToken, "65.0", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	base, out := filepath.Join(dir, "base"), filepath.Join(dir, "delta")
	only := []string{"Account", "Contact", "ContentDocument", "ContentVersion", "ContentDocumentLink"}
	if _, err := extract.Run(ctx, c, extract.Options{Out: base, Objects: only, NoMetadata: true}); err != nil {
		t.Fatal(err)
	}
	loadOut := filepath.Join(dir, "load")
	res, err := s.Load(ctx, LoadOptions{Tenant: dst.Tenant, Inputs: []string{base}, Out: filepath.Join(loadOut, "base"), AcceptBlockers: true})
	if err != nil || res.Exit != 0 {
		t.Fatalf("base load: exit %d, %v", res.Exit, err)
	}
	if got := one("SELECT Id FROM Account WHERE Name='Gone'"); got == nil {
		t.Fatal("base not loaded")
	}

	// The base is the older bundle; the changes below fall after it.
	time.Sleep(1100 * time.Millisecond)
	api(srcToken, "PATCH", "sobjects/Account/"+changed, `{"Name":"After"}`, http.StatusNoContent)
	create("Account", `{"Name":"Added"}`)
	api(srcToken, "DELETE", "sobjects/Account/"+gone, "", http.StatusNoContent)
	api(srcToken, "PATCH", "sobjects/Contact/"+mover, `{"AccountId":"`+newHome+`"}`, http.StatusNoContent)
	create("ContentVersion", `{"Title":"Brief","PathOnClient":"brief.txt","ContentDocumentId":"`+doc+`","VersionData":"`+b64("two")+`"}`)
	create("ContentDocumentLink", `{"ContentDocumentId":"`+oldDocID+`","LinkedEntityId":"`+home+`","ShareType":"V"}`)

	delta, err := extract.DeltaFrom(base)
	if err != nil {
		t.Fatal(err)
	}
	sum, err := extract.Run(ctx, c, extract.Options{Out: out, Objects: only, NoMetadata: true, Delta: delta})
	if err != nil {
		t.Fatal(err)
	}
	if sum.Deleted != 2 || sum.DeletionGaps != 0 {
		t.Fatalf("the Account and its Contact are listed as deleted: %+v", sum)
	}
	res, err = s.Load(ctx, LoadOptions{Tenant: dst.Tenant, Inputs: []string{out}, Out: filepath.Join(loadOut, "delta"), AcceptBlockers: true})
	if err != nil || res.Exit != 0 {
		t.Fatalf("delta load: exit %d, %v", res.Exit, err)
	}
	rec, err := s.Reconcile(ctx, reconcile.Options{Tenant: dst.Tenant, Inputs: []string{out}, Bases: []string{base}, Out: filepath.Join(dir, "reconcile")})
	if err != nil || rec.Exit != 0 {
		t.Fatalf("reconcile --base: exit %d, %+v, %v", rec.Exit, rec.Report, err)
	}

	if one("SELECT Id FROM Account WHERE Name='After'") == nil || len(rows("SELECT Id FROM Account WHERE Name='Before'")) != 0 {
		t.Error("the changed Account is not updated")
	}
	if one("SELECT Id FROM Account WHERE Name='Added'") == nil {
		t.Error("the new Account is missing")
	}
	if g := one("SELECT Id, IsDeleted FROM Account WHERE Name='Gone'"); g["IsDeleted"] != true {
		t.Errorf("the Account is not in the recycle bin: %v", g)
	}
	if o := one("SELECT Id, IsDeleted FROM Contact WHERE LastName='Orphan'"); o["IsDeleted"] != true {
		t.Errorf("the child Contact is not in the recycle bin: %v", o)
	}
	m := one("SELECT Id, Account.Name FROM Contact WHERE LastName='Mover'")
	if a, _ := m["Account"].(map[string]any); a["Name"] != "New Home" {
		t.Errorf("the Contact is not under its new Account: %v", m)
	}
	versions := rows("SELECT Id, VersionNumber, IsLatest, ContentDocumentId FROM ContentVersion WHERE Title='Brief' ORDER BY VersionNumber")
	if len(versions) != 2 || versions[0]["IsLatest"] != false || versions[1]["IsLatest"] != true ||
		versions[0]["ContentDocumentId"] != versions[1]["ContentDocumentId"] {
		t.Errorf("the document's versions: %v", versions)
	}
	if latest := one("SELECT Id, LatestPublishedVersionId FROM ContentDocument WHERE Id='" + versions[0]["ContentDocumentId"].(string) + "'"); latest["LatestPublishedVersionId"] != versions[1]["Id"] {
		t.Errorf("the document's latest version did not move: %v", latest)
	}
	if body := bodyValidationRequest(t, h, "GET", apiBase+"sobjects/ContentVersion/"+versions[1]["Id"].(string)+"/VersionData", "", dstToken); body.Body.String() != "two" {
		t.Errorf("latest version bytes %q", body.Body.String())
	}
	homeID := one("SELECT Id FROM Account WHERE Name='Home'")["Id"]
	oldVer := one("SELECT ContentDocumentId FROM ContentVersion WHERE Title='Old'")
	links := rows("SELECT Id FROM ContentDocumentLink WHERE LinkedEntityId='" + homeID.(string) + "' AND ContentDocumentId='" + oldVer["ContentDocumentId"].(string) + "'")
	if len(links) != 1 {
		t.Errorf("the new link: %v", links)
	}
}
