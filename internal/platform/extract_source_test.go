package platform

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"salescompel/internal/bundle"
	"salescompel/internal/extract"
)

func TestExtractFromSalesCompel(t *testing.T) {
	s := testStore(t)
	a, _ := principals(t, s)
	h := NewHandler(s, "")
	token := "token-" + a.Tenant
	post := func(object, body string) {
		t.Helper()
		w := bodyValidationRequest(t, h, "POST", apiBase+"sobjects/"+object, body, token)
		if w.Code != http.StatusCreated {
			t.Fatalf("create %s: %d", object, w.Code)
		}
	}
	for _, n := range []string{"One", "Two", "Three"} {
		post("Account", `{"Name":"`+n+`"}`)
	}
	for _, n := range []string{"Ann", "Bob"} {
		post("Contact", `{"LastName":"`+n+`"}`)
	}
	server := httptest.NewServer(h)
	defer server.Close()
	// The metadata job worker runs beside the server in production.
	ectx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := s.RunMetadataWorker(ectx); err != nil && ectx.Err() == nil {
			t.Log("metadata worker:", err)
		}
	}()
	defer func() { stop(); <-done }()
	c, err := extract.NewClient(server.URL, token, "65.0", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "b")
	sum, err := extract.Run(context.Background(), c, extract.Options{
		Out: out, NoFiles: true, RetrievePoll: 10 * time.Millisecond, RetrieveDeadline: 2 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("summary: objects=%d rows=%d components=%d inaccessible=%d", sum.Objects, sum.Rows, sum.Components, sum.Inaccessible)
	if sum.Rows < 5 {
		t.Fatalf("rows = %d", sum.Rows)
	}
	f, err := os.Open(filepath.Join(out, "data", "Account.csv"))
	if err != nil {
		t.Fatal(err)
	}
	recs, err := csv.NewReader(f).ReadAll()
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if len(recs)-1 != 3 {
		t.Fatalf("Account.csv data rows = %d", len(recs)-1)
	}
	if _, err := os.Stat(filepath.Join(out, "metadata", "objects", "Account.object")); err != nil {
		t.Fatal(err)
	}
	mb, err := os.ReadFile(filepath.Join(out, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var man bundle.Manifest
	if err := json.Unmarshal(mb, &man); err != nil {
		t.Fatal(err)
	}
	for _, e := range man.Inaccessible {
		t.Logf("inaccessible: object=%s type=%s name=%s reason=%s", e.Object, e.Type, e.Name, e.Reason)
	}
	rep, err := s.DryRun(context.Background(), DryRunOptions{Tenant: a.Tenant, Inputs: []string{out}})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("verdict: %s", rep.Verdict)
	if rep.Verdict == "invalid" {
		t.Fatal("verdict invalid")
	}
	for _, it := range rep.Items {
		switch it.Code {
		case "manifest-invalid", "hash-mismatch", "file-unlisted":
			t.Fatalf("item %s: %s", it.Code, it.Message)
		}
	}
}
