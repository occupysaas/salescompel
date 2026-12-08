package platform

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"salescompel/internal/extract"
	"salescompel/internal/metadeploy"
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
	defer stop()
	engine := &metadeploy.Engine{Pool: s.pool}
	go func() {
		for ectx.Err() == nil {
			if ran, err := engine.RunOnce(ectx); err != nil || !ran {
				time.Sleep(10 * time.Millisecond)
			}
		}
	}()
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
	csv, err := os.ReadFile(filepath.Join(out, "data", "Account.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(strings.TrimSpace(string(csv)), "\n"); len(lines) != 4 {
		t.Fatalf("Account.csv lines = %d", len(lines))
	}
	if _, err := os.Stat(filepath.Join(out, "metadata", "objects", "Account.object")); err != nil {
		t.Fatal(err)
	}
	if m, err := os.ReadFile(filepath.Join(out, "manifest.json")); err == nil {
		for _, l := range strings.Split(string(m), "\n") {
			if strings.Contains(l, "inaccessible") {
				t.Log(strings.TrimSpace(l))
			}
		}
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
