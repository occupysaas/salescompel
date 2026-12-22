package platform

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"salescompel/internal/extract"
	"salescompel/internal/load"
)

// A full bundle and then a delta are extracted from SalesCompel itself, and
// the dry run reports the delta against its base.
func TestDeltaExtractFromSalesCompel(t *testing.T) {
	s := testStore(t)
	a, _ := principals(t, s)
	h := NewHandler(s, "")
	token := "token-" + a.Tenant
	call := func(method, path, body string, want int) string {
		t.Helper()
		w := bodyValidationRequest(t, h, method, apiBase+path, body, token)
		if w.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
		var out struct {
			ID string `json:"id"`
		}
		json.Unmarshal(w.Body.Bytes(), &out)
		return out.ID
	}
	// The tenant is older than the delta reaches back, as a real one is.
	if _, err := s.pool.Exec(context.Background(), "UPDATE sc_catalog.settings SET created_at=now()-interval '2 days' WHERE tenant_id=$1", a.Tenant); err != nil {
		t.Fatal(err)
	}
	kept := call("POST", "sobjects/Account", `{"Name":"Kept"}`, http.StatusCreated)
	changed := call("POST", "sobjects/Account", `{"Name":"Before"}`, http.StatusCreated)
	gone := call("POST", "sobjects/Account", `{"Name":"Gone"}`, http.StatusCreated)
	server := httptest.NewServer(h)
	defer server.Close()
	c, err := extract.NewClient(server.URL, token, "65.0", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	base, out := filepath.Join(dir, "base"), filepath.Join(dir, "delta")
	only := []string{"Account", "Contact"}
	if _, err := extract.Run(context.Background(), c, extract.Options{Out: base, Objects: only, NoMetadata: true}); err != nil {
		t.Fatal(err)
	}

	call("PATCH", "sobjects/Account/"+changed, `{"Name":"After"}`, http.StatusNoContent)
	call("DELETE", "sobjects/Account/"+gone, "", http.StatusNoContent)
	added := call("POST", "sobjects/Account", `{"Name":"Added"}`, http.StatusCreated)
	delta, err := extract.DeltaFrom(base)
	if err != nil {
		t.Fatal(err)
	}
	sum, err := extract.Run(context.Background(), c, extract.Options{Out: out, Objects: only, NoMetadata: true, Delta: delta})
	if err != nil {
		t.Fatal(err)
	}
	if sum.Deleted != 1 || sum.DeletionGaps != 0 {
		t.Fatalf("%+v", sum)
	}
	rows, err := os.ReadFile(filepath.Join(out, "data", "Account.csv"))
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]bool{kept: true, changed: true, added: true, gone: false} {
		if strings.Contains(string(rows), id) != want {
			t.Errorf("Account.csv holds %s: %v, want %v", id, !want, want)
		}
	}
	if !strings.Contains(string(rows), "After") || strings.Contains(string(rows), "Before") {
		t.Fatal(string(rows))
	}
	deleted, err := os.ReadFile(filepath.Join(out, "deleted", "Account.csv"))
	if err != nil || !strings.HasPrefix(string(deleted), "Id,DeletedDate\n"+gone+",20") || strings.Count(string(deleted), "\n") != 2 {
		t.Fatal(string(deleted), err)
	}

	rep, err := s.DryRun(context.Background(), DryRunOptions{Tenant: a.Tenant, Inputs: []string{out}, Base: base})
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]string{}
	for _, it := range rep.Items {
		if strings.HasPrefix(it.Code, "delta-") {
			found[it.Code+" "+it.Name] = it.Message
		}
		switch it.Code {
		case "manifest-invalid", "hash-mismatch", "file-unlisted", "folder-unknown", "delta-base-mismatch", "delta-deletions-incomplete":
			t.Fatalf("item %s: %s", it.Code, it.Message)
		}
	}
	if rep.Verdict == "invalid" || len(rep.Inputs) != 2 || found["delta-bundle "] == "" ||
		!strings.HasSuffix(found["delta-object Account"], " 2 changed and 1 new records, 1 deleted. The base holds 3 records.") {
		t.Fatal(rep.Verdict, rep.Inputs, found)
	}
	if _, err := s.DryRun(context.Background(), DryRunOptions{Tenant: a.Tenant, Inputs: []string{base}, Base: base}); err == nil || !strings.Contains(err.Error(), "not a delta bundle") {
		t.Fatal(err)
	}
	// Extracting the base doesn't count as loading it.
	target := newLoadFixture(t, nil)
	res, err := target.s.Load(target.ctx, LoadOptions{Tenant: target.p.Tenant, Inputs: []string{out}, Out: target.out})
	if !errors.Is(err, load.ErrDeltaOutOfOrder) || res.Exit != 3 {
		t.Fatalf("delta before base: exit %d, error %v", res.Exit, err)
	}
}
