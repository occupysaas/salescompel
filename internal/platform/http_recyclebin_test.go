package platform

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func binList(t *testing.T, f readFixture, query string) (records []any, next any) {
	t.Helper()
	code, body := f.do("GET", "candidate/recyclebin"+query, "", false)
	m, _ := body.(map[string]any)
	if code != 200 || m == nil {
		t.Fatal(code, body)
	}
	return m["records"].([]any), m["next"]
}

func binIDs(list []any) (ids []string) {
	for _, r := range list {
		ids = append(ids, r.(map[string]any)["id"].(string))
	}
	return
}

func binContains(list []string, id string) bool {
	for _, x := range list {
		if x == id {
			return true
		}
	}
	return false
}

func binDeleted(t *testing.T, f readFixture, name string) string {
	t.Helper()
	id := f.created("Account", `{"Name":"`+name+`"}`)
	if code, body := f.do("DELETE", "sobjects/Account/"+id, "", false); code != 204 {
		t.Fatal(code, body)
	}
	return id
}

// The list shows the caller's own deleted roots; Modify All Data sees every
// root of the tenant (D30 visibility); nobody sees another user's.
func TestRecycleBinListVisibility(t *testing.T) {
	w := newWriteFixture(t)
	alice, bob := w.newUser("alice", "Standard User"), w.newUser("bob", "Standard User")
	mine := binDeleted(t, alice, "Alice Co")
	theirs := binDeleted(t, bob, "Bob Co")
	list, next := binList(t, alice, "")
	if got := binIDs(list); !binContains(got, mine) || binContains(got, theirs) || next != nil {
		t.Fatalf("alice sees %v next %v", got, next)
	}
	first := list[0].(map[string]any)
	if first["object"] != "Account" || first["name"] != "Alice Co" || first["deletedById"] != alice.user || len(first) != 5 {
		t.Fatalf("entry %v", first)
	}
	if d, _ := first["deletedDate"].(string); !strings.HasSuffix(d, "Z") || len(d) != 24 {
		t.Fatalf("deletedDate %q", d)
	}
	all, _ := binList(t, w.readFixture, "")
	if got := binIDs(all); !binContains(got, mine) || !binContains(got, theirs) {
		t.Fatalf("Modify All Data sees %v", got)
	}
}

// 201 roots page by 200 with an opaque cursor, newest first, no repeats.
func TestRecycleBinListPaging(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	p := Principal{Tenant: f.tenant, User: f.user}
	for i := range 201 {
		id, e := f.s.Create(ctx, p, "Account", map[string]any{"Name": fmt.Sprintf("Page %03d", i)})
		if e != nil {
			t.Fatal(e)
		}
		if e = f.s.Delete(ctx, p, "Account", id); e != nil {
			t.Fatal(e)
		}
	}
	first, next := binList(t, f.readFixture, "")
	cursor, _ := next.(string)
	if len(first) != 200 || cursor == "" {
		t.Fatal(len(first), next)
	}
	rest, next2 := binList(t, f.readFixture, "?after="+strings.NewReplacer("+", "%2B", "/", "%2F", ":", "%3A").Replace(cursor))
	if len(rest) != 1 || next2 != nil || binContains(binIDs(first), binIDs(rest)[0]) {
		t.Fatal(len(rest), next2)
	}
	if code, _ := f.do("GET", "candidate/recyclebin?after=garbage", "", false); code != 400 {
		t.Fatal("bad cursor", code)
	}
}

// Undelete and empty answer per id, in request order, with the SOAP path's
// status codes and messages; more than 200 ids is a 400.
func TestRecycleBinUndeleteAndEmpty(t *testing.T) {
	w := newWriteFixture(t)
	alice, bob := w.newUser("alice", "Standard User"), w.newUser("bob", "Standard User")
	a1, a2, b1 := binDeleted(t, alice, "A1"), binDeleted(t, alice, "A2"), binDeleted(t, bob, "B1")
	code, body := alice.do("POST", "candidate/recyclebin/undelete", fmt.Sprintf(`{"ids":["%s","%s","001000000000000"]}`, a1, b1), false)
	res, _ := body.(map[string]any)["results"].([]any)
	if code != 200 || len(res) != 3 {
		t.Fatal(code, body)
	}
	r0, r1, r2 := res[0].(map[string]any), res[1].(map[string]any), res[2].(map[string]any)
	if r0["id"] != a1 || r0["success"] != true || len(r0["errors"].([]any)) != 0 {
		t.Fatal(r0)
	}
	e1 := r1["errors"].([]any)[0].(map[string]any)
	if r1["success"] != false || e1["statusCode"] != "INSUFFICIENT_ACCESS_OR_READONLY" || e1["message"] == "" {
		t.Fatal("another user's readable root is refused as on the SOAP path", r1)
	}
	if e2 := r2["errors"].([]any)[0].(map[string]any); r2["success"] != false || e2["statusCode"] != "UNDELETE_FAILED" {
		t.Fatal(r2)
	}
	if code, _ = alice.do("GET", "sobjects/Account/"+a1, "", false); code != 200 {
		t.Fatal("restored account not readable", code)
	}
	code, body = alice.do("POST", "candidate/recyclebin/empty", fmt.Sprintf(`{"ids":["%s","%s"]}`, a2, b1), false)
	res = body.(map[string]any)["results"].([]any)
	if code != 200 || res[0].(map[string]any)["success"] != true || res[1].(map[string]any)["errors"].([]any)[0].(map[string]any)["statusCode"] != "INSUFFICIENT_ACCESS_OR_READONLY" {
		t.Fatal(code, body)
	}
	if list, _ := binList(t, alice, ""); binContains(binIDs(list), a2) {
		t.Fatal("emptied root still listed")
	}
	if list, _ := binList(t, w.readFixture, ""); !binContains(binIDs(list), b1) {
		t.Fatal("bob's root was emptied by alice")
	}
	ids := `"` + strings.Repeat(`001000000000000",  "`, 200) + `001000000000000"`
	for _, path := range []string{"undelete", "empty"} {
		if code, _ = alice.do("POST", "candidate/recyclebin/"+path, `{"ids":[`+ids+`]}`, false); code != 400 {
			t.Fatal(path, "201 ids", code)
		}
		for _, bad := range []string{`{}`, `{"ids":[]}`, `{"ids":"x"}`, `[]`, `{"ids":["a"],"x":1}`} {
			if code, _ = alice.do("POST", "candidate/recyclebin/"+path, bad, false); code != 400 {
				t.Fatal(path, bad, code)
			}
		}
	}
	if code, _ = alice.do("PUT", "candidate/recyclebin", "", false); code != 405 {
		t.Fatal(code)
	}
	if code, _ = alice.do("GET", "candidate/recyclebin/nope", "", false); code != 404 {
		t.Fatal(code)
	}
}
