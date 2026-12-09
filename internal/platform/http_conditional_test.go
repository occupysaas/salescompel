package platform

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

var condThen = time.Date(2026, 12, 1, 10, 11, 12, 345000000, time.UTC)

// send runs a request with extra headers and returns the recorder.
func (f readFixture) send(method, path, body string, h map[string]string) *httptest.ResponseRecorder {
	f.t.Helper()
	r := httptest.NewRequest(method, apiBase+path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+f.token)
	for k, v := range h {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	return w
}

// stamped fixes the account's stamps to condThen, set in SQL.
func (f readFixture) stamped(id string) string {
	f.t.Helper()
	f.sqlAs("UPDATE public.accounts SET last_modified_date=$3,system_modstamp=$3 WHERE tenant_id=$1 AND id=$2", f.tenant, id, condThen)
	return recordETag(id, condThen)
}

func (f readFixture) name(id string) string {
	f.t.Helper()
	_, b := f.do("GET", "sobjects/Account/"+id, "", false)
	return b.(map[string]any)["Name"].(string)
}

func TestConditionalETagRecipe(t *testing.T) {
	f := newWriteFixture(t)
	id := f.created("Account", `{"Name":"Tag"}`)
	etag := f.stamped(id)
	w := f.send("GET", "sobjects/Account/"+id, "", nil)
	if w.Code != 200 || w.Header().Get("ETag") != etag || !strings.HasPrefix(etag, `"`) || len(etag) != 46 {
		t.Fatal(w.Code, w.Header(), etag)
	}
	if got := w.Header().Get("Last-Modified"); got != "Tue, 01 Dec 2026 10:11:12 GMT" {
		t.Fatal(got)
	}
	// The tag belongs to the record, not to the projection.
	if w = f.send("GET", "sobjects/Account/"+id+"?fields=Id", "", nil); w.Header().Get("ETag") != etag {
		t.Fatal(w.Header())
	}
	// A 15-character id gives the same tag.
	if w = f.send("GET", "sobjects/Account/"+id[:15], "", nil); w.Header().Get("ETag") != etag {
		t.Fatal(w.Header())
	}
	if w.Header().Get("Sforce-Limit-Info") == "" {
		t.Fatal("limit info lost")
	}
}

func TestConditionalGet(t *testing.T) {
	f := newWriteFixture(t)
	id := f.created("Account", `{"Name":"Get"}`)
	etag := f.stamped(id)
	lm := "Tue, 01 Dec 2026 10:11:12 GMT"
	future := time.Now().Add(48 * time.Hour).UTC().Format(http.TimeFormat)
	for _, c := range []struct {
		name    string
		h       map[string]string
		code    int
		etag    bool
		hasBody bool
	}{
		{"INM match", map[string]string{"If-None-Match": etag}, 304, true, false},
		{"INM list", map[string]string{"If-None-Match": `"x", ` + etag}, 304, true, false},
		{"INM star", map[string]string{"If-None-Match": "*"}, 304, true, false},
		{"INM gzip suffix", map[string]string{"If-None-Match": strings.TrimSuffix(etag, `"`) + `--gzip"`}, 304, true, false},
		{"INM weak", map[string]string{"If-None-Match": "W/" + etag}, 200, true, true},
		{"INM other", map[string]string{"If-None-Match": `"abc"`}, 200, true, true},
		{"IMS equal", map[string]string{"If-Modified-Since": lm}, 304, false, false},
		{"IMS later", map[string]string{"If-Modified-Since": "Wed, 02 Dec 2026 00:00:00 GMT"}, 304, false, false},
		{"IMS one second before", map[string]string{"If-Modified-Since": "Tue, 01 Dec 2026 10:11:11 GMT"}, 200, true, true},
		{"IMS future", map[string]string{"If-Modified-Since": future}, 200, true, true},
		{"IMS not a date", map[string]string{"If-Modified-Since": "yesterday"}, 200, true, true},
		{"If-Match ignored", map[string]string{"If-Match": `"abc"`}, 200, true, true},
		{"IUS ignored", map[string]string{"If-Unmodified-Since": "Mon, 01 Jan 2001 00:00:00 GMT"}, 200, true, true},
	} {
		w := f.send("GET", "sobjects/Account/"+id, "", c.h)
		if w.Code != c.code || (w.Header().Get("ETag") != "") != c.etag || (w.Body.Len() > 0) != c.hasBody || w.Header().Get("Last-Modified") != lm {
			t.Errorf("%s: %d etag=%q body=%d", c.name, w.Code, w.Header().Get("ETag"), w.Body.Len())
		}
		if w.Header().Get("Sforce-Limit-Info") == "" {
			t.Errorf("%s: Sforce-Limit-Info missing", c.name)
		}
	}
}

func TestConditionalPatch(t *testing.T) {
	f := newWriteFixture(t)
	id := f.created("Account", `{"Name":"Patch"}`)
	etag := f.stamped(id)
	future := time.Now().Add(48 * time.Hour).UTC().Format(http.TimeFormat)
	const (
		ifMatch   = `[{"message":"entity failed If-Match test on update","errorCode":"MATCH_PRECONDITION_FAILED","fields":[]}]`
		ifNone    = `[{"message":"entity failed If-None-Match test on update","errorCode":"MATCH_PRECONDITION_FAILED","fields":[]}]`
		ifUnmod   = `[{"message":"entity failed If-Unmodified-Since test on update","errorCode":"ENTITY_FAILED_IFLASTMODIFIED_ON_UPDATE","fields":[]}]`
		badHeader = `[{"errorCode":"BAD_HEADER","message":"[If-Unmodified-Since]"}]`
	)
	for _, c := range []struct {
		name string
		h    map[string]string
		code int
		body string
	}{
		{"If-Match wrong", map[string]string{"If-Match": `"abc"`}, 412, ifMatch},
		{"If-Match weak", map[string]string{"If-Match": "W/" + etag}, 412, ifMatch},
		{"If-None-Match star", map[string]string{"If-None-Match": "*"}, 412, ifNone},
		{"If-None-Match current", map[string]string{"If-None-Match": etag}, 412, ifNone},
		{"IUS before", map[string]string{"If-Unmodified-Since": "Tue, 01 Dec 2026 10:11:11 GMT"}, 412, ifUnmod},
		{"IUS future", map[string]string{"If-Unmodified-Since": future}, 400, badHeader},
		{"IUS not a date", map[string]string{"If-Unmodified-Since": "soon"}, 400, badHeader},
		{"If-Match first", map[string]string{"If-Match": `"abc"`, "If-None-Match": "*", "If-Unmodified-Since": "soon"}, 412, ifMatch},
	} {
		w := f.send("PATCH", "sobjects/Account/"+id, `{"Name":"Changed"}`, c.h)
		if w.Code != c.code || strings.TrimSpace(w.Body.String()) != c.body {
			t.Errorf("%s: %d %s", c.name, w.Code, w.Body.String())
		}
		if n := f.name(id); n != "Patch" {
			t.Fatalf("%s: record changed to %q", c.name, n)
		}
	}
	// The 412 body is the observed fixture.
	w := f.send("PATCH", "sobjects/Account/"+id, `{"Name":"x"}`, map[string]string{"If-Match": `"abc"`})
	if w.Code != 412 || !jsonEqual(t, w.Body.Bytes(), fixtureJSON(t, "precondition-failed.json")) || w.Header().Get("Content-Type") != "application/json" {
		t.Fatal(w.Code, w.Body.String())
	}
	for i, h := range []map[string]string{
		{"If-Match": etag},
		{"If-Match": "*"},
		{"If-Match": `"abc", ` + etag},
		{"If-None-Match": `"abc"`},
		{"If-Unmodified-Since": "Tue, 01 Dec 2026 10:11:12 GMT"},
		{"If-Unmodified-Since": "Wed, 02 Dec 2026 00:00:00 GMT"},
	} {
		etag = f.stamped(id)
		if w := f.send("PATCH", "sobjects/Account/"+id, `{"Name":"Ok"}`, h); w.Code != 204 {
			t.Fatalf("case %d: %d %s", i, w.Code, w.Body.String())
		}
	}
	// A successful write changes the tag, so the old one now fails.
	_, b := f.do("GET", "sobjects/Account/"+id, "", false)
	if b.(map[string]any)["Name"] != "Ok" {
		t.Fatal(b)
	}
	if w := f.send("PATCH", "sobjects/Account/"+id, `{"Name":"Late"}`, map[string]string{"If-Match": etag}); w.Code != 412 {
		t.Fatal(w.Code, w.Body.String())
	}
	// A 15-character id is checked against the same tag.
	f.stamped(id)
	if w := f.send("PATCH", "sobjects/Account/"+id[:15], `{"Name":"Short"}`, map[string]string{"If-Match": recordETag(id, condThen)}); w.Code != 204 {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestConditionalPatchOutsideRules(t *testing.T) {
	f := newWriteFixture(t)
	// An unknown record is 404, whatever the headers say.
	if w := f.send("PATCH", "sobjects/Account/001000000000000AAA", `{"Name":"x"}`, map[string]string{"If-Match": `"abc"`}); w.Code != 404 {
		t.Fatal(w.Code, w.Body.String())
	}
	// A caller who cannot edit gets the access error, not a precondition answer.
	id := f.created("Account", `{"Name":"Locked"}`)
	reader := f.newUser("cond", "Read Only")
	if w := reader.send("PATCH", "sobjects/Account/"+id, `{"Name":"x"}`, map[string]string{"If-Match": `"abc"`}); w.Code == 412 {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestConditionalDeleteIgnoresHeaders(t *testing.T) {
	f := newWriteFixture(t)
	for _, h := range []map[string]string{
		{"If-Match": `"abc"`},
		{"If-None-Match": "*"},
		{"If-Unmodified-Since": "Mon, 01 Jan 2001 00:00:00 GMT"},
		{"If-Modified-Since": "Wed, 02 Dec 2026 00:00:00 GMT"},
	} {
		id := f.created("Account", `{"Name":"Doomed"}`)
		f.stamped(id)
		if w := f.send("DELETE", "sobjects/Account/"+id, "", h); w.Code != 204 {
			t.Fatal(h, w.Code, w.Body.String())
		}
	}
}

func TestConditionalExternalIDUpsert(t *testing.T) {
	f := newWriteFixture(t)
	path := "sobjects/Account/Compat_Key__c/cond-key"
	// A new record: the conditions do not apply.
	w := f.send("PATCH", path, `{"Name":"Ext"}`, map[string]string{"If-Match": `"abc"`})
	if w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	_, b := f.do("GET", "query?q=SELECT+Id+FROM+Account+WHERE+Compat_Key__c%3D%27cond-key%27", "", false)
	id := b.(map[string]any)["records"].([]any)[0].(map[string]any)["Id"].(string)
	etag := f.stamped(id)
	if w = f.send("PATCH", path, `{"Name":"Changed"}`, map[string]string{"If-Match": `"abc"`}); w.Code != 412 || f.name(id) != "Ext" {
		t.Fatal(w.Code, w.Body.String(), f.name(id))
	}
	if w = f.send("PATCH", path, `{"Name":"Changed"}`, map[string]string{"If-None-Match": "*"}); w.Code != 412 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w = f.send("PATCH", path, `{"Name":"Changed"}`, map[string]string{"If-Match": etag}); w.Code != 200 || f.name(id) != "Changed" {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestConditionalDescribe(t *testing.T) {
	f := newWriteFixture(t)
	for _, path := range []string{"sobjects/Account/describe", "sobjects"} {
		w := f.send("GET", path, "", nil)
		etag, lm := w.Header().Get("ETag"), w.Header().Get("Last-Modified")
		if w.Code != 200 || !strings.HasPrefix(etag, `"`) || !strings.HasSuffix(etag, `"`) || lm == "" {
			t.Fatal(path, w.Code, w.Header())
		}
		if w2 := f.send("GET", path, "", nil); w2.Header().Get("ETag") != etag {
			t.Fatal(path, "tag not stable")
		}
		for _, v := range []string{etag, "*", `"zzz", ` + etag} {
			if w = f.send("GET", path, "", map[string]string{"If-None-Match": v}); w.Code != 304 || w.Body.Len() != 0 || w.Header().Get("ETag") != etag || w.Header().Get("Sforce-Limit-Info") == "" {
				t.Fatal(path, v, w.Code, w.Header())
			}
		}
		if w = f.send("GET", path, "", map[string]string{"If-None-Match": `"zzz"`}); w.Code != 200 {
			t.Fatal(path, w.Code)
		}
	}
	// A metadata change changes the tag.
	before := f.send("GET", "sobjects/Account/describe", "", nil).Header().Get("ETag")
	f.sqlAs(`UPDATE sc_catalog.objects SET label='Renamed' WHERE tenant_id=$1 AND api_name='Account'`, f.tenant)
	f.sqlAs(`UPDATE sc_catalog.revisions SET revision=revision+1 WHERE tenant_id=$1`, f.tenant)
	if after := f.send("GET", "sobjects/Account/describe", "", nil).Header().Get("ETag"); after == before {
		t.Fatal("tag did not change with the metadata")
	}
}

func jsonEqual(t *testing.T, raw []byte, want any) bool {
	t.Helper()
	return reflect.DeepEqual(decodeAny(t, raw), want)
}

// The tag is read before the body, so a write between the two never yields
// a tag newer than the body.
func TestConditionalStampBeforeBody(t *testing.T) {
	f := newWriteFixture(t)
	id := f.created("Account", `{"Name":"Before"}`)
	old := f.stamped(id)
	betweenStampAndRead = func() {
		f.sqlAs("UPDATE public.accounts SET name='After',last_modified_date=$3,system_modstamp=$3 WHERE tenant_id=$1 AND id=$2", f.tenant, id, condThen.Add(time.Hour))
	}
	defer func() { betweenStampAndRead = nil }()
	w := f.send("GET", "sobjects/Account/"+id, "", nil)
	betweenStampAndRead = nil
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"After"`) || w.Header().Get("ETag") != old {
		t.Fatal(w.Code, w.Header(), w.Body.String())
	}
	if w = f.send("GET", "sobjects/Account/"+id, "", nil); w.Header().Get("ETag") == old {
		t.Fatal("tag did not move with the write")
	}
}

// A hooked object answers the same order as the others: access, validation,
// then the precondition; a failed precondition writes nothing.
func TestConditionalPatchOfHookedObject(t *testing.T) {
	f := newWriteFixture(t)
	shop := newLineShop(t, f)
	line := newLineItem(t, f, shop.opportunity, shop.entry, "Quantity", "1", "UnitPrice", "10")
	path := "sobjects/OpportunityLineItem/" + line
	etag := f.send("GET", path, "", nil).Header().Get("ETag")
	if etag == "" {
		t.Fatal("no ETag")
	}
	if w := f.send("PATCH", path, `{"UnitPrice":7}`, map[string]string{"If-Match": `"stale"`}); w.Code != 412 {
		t.Fatal(w.Code, w.Body.String())
	}
	if n := f.setupCount("SELECT count(*) FROM public.opportunity_line_items WHERE tenant_id=$1 AND id=$2 AND unit_price=10", line); n != 1 {
		t.Fatal("the line changed")
	}
	if w := f.send("PATCH", path, `{"UnitPrice":7}`, map[string]string{"If-Match": etag}); w.Code != 204 {
		t.Fatal(w.Code, w.Body.String())
	}
	if n := f.setupCount("SELECT count(*) FROM public.opportunity_line_items WHERE tenant_id=$1 AND id=$2 AND unit_price=7", line); n != 1 {
		t.Fatal("the matching tag did not update")
	}
}
