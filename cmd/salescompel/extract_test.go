package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

const extractToken = "extract-secret-token"

// extractFake answers just enough of the REST API for --no-metadata runs.
func extractFake(t *testing.T, status int) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		if status != 0 {
			w.WriteHeader(status)
			fmt.Fprint(w, `[{"message":"m","errorCode":"INVALID_SESSION_ID"}]`)
			return
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/sobjects"):
			fmt.Fprint(w, `{"sobjects":[{"name":"Account","queryable":true}]}`)
		case strings.HasSuffix(r.URL.Path, "/describe"):
			fmt.Fprint(w, `{"fields":[{"name":"Id","type":"id"}]}`)
		default:
			fmt.Fprint(w, `{"done":true,"records":[{"Id":"001AAAAAAAAAAAA"}]}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &n
}

func runExtract(args ...string) (int, string, error) {
	var out, errb bytes.Buffer
	code, err := extractEntry(append([]string{"extract"}, args...), &out, &errb)
	return code, out.String() + errb.String(), err
}

func TestExtractFlagRules(t *testing.T) {
	srv, hits := extractFake(t, 0)
	t.Setenv("SALESCOMPEL_SOURCE_TOKEN", extractToken)
	dir := t.TempDir()
	out := filepath.Join(dir, "b")
	for name, args := range map[string][]string{
		"neither": {"--out", out},
		"both":    {"--out", out, "--instance-url", srv.URL, "--sf-org", "x"},
		"no out":  {"--instance-url", srv.URL},
		"http":    {"--out", out, "--instance-url", "http://example.com"},
	} {
		code, text, err := runExtract(args...)
		if code != 1 || err == nil {
			t.Errorf("%s: code %d err %v", name, code, err)
		}
		if strings.Contains(text, extractToken) {
			t.Errorf("%s: token printed", name)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "full"), 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "full", "x"), []byte("x"), 0o600)
	code, _, err := runExtract("--out", filepath.Join(dir, "full"), "--instance-url", srv.URL)
	if code != 1 || err == nil || hits.Load() != 0 {
		t.Fatalf("non-empty out: code %d err %v hits %d", code, err, hits.Load())
	}
}

func TestExtractOutRules(t *testing.T) {
	srv, hits := extractFake(t, 0)
	t.Setenv("SALESCOMPEL_SOURCE_TOKEN", extractToken)
	dir := t.TempDir()
	file := filepath.Join(dir, "afile")
	os.WriteFile(file, []byte("keep"), 0o600)
	for _, args := range [][]string{
		{"--out", file}, {"--out", file, "--force"}, {"--out", "."}, {"--out", "./"},
	} {
		code, _, err := runExtract(append(args, "--instance-url", srv.URL)...)
		if code != 1 || err == nil {
			t.Errorf("%v: code %d err %v", args, code, err)
		}
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != "keep" || hits.Load() != 0 {
		t.Fatalf("file %q %v hits %d", b, err, hits.Load())
	}
	out := filepath.Join(dir, "b")
	code, text, err := runExtract("--out", out+"/", "--instance-url", srv.URL, "--no-metadata")
	if code != 0 || err != nil || !strings.Contains(text, "Wrote "+out+":") {
		t.Fatalf("code %d err %v\n%s", code, err, text)
	}
}

func TestExtractSFOrg(t *testing.T) {
	srv, _ := extractFake(t, 0)
	old := runSF
	t.Cleanup(func() { runSF = old })
	runSF = func(ctx context.Context, alias string) (string, string, error) {
		if alias != "myorg" {
			t.Errorf("alias %q", alias)
		}
		return extractToken, srv.URL, nil
	}
	t.Setenv("SALESCOMPEL_SOURCE_TOKEN", "")
	out := filepath.Join(t.TempDir(), "b")
	code, text, err := runExtract("--out", out, "--sf-org", "myorg", "--no-metadata")
	if code != 0 || err != nil {
		t.Fatalf("code %d err %v\n%s", code, err, text)
	}
	if !strings.Contains(text, "The bundle holds what the signed-in user can see; use an administrator with View All Data for a full copy.\n") ||
		!strings.Contains(text, "Next: salescompel import dry-run --tenant <tenant> "+out+"\n") {
		t.Fatalf("no next line:\n%s", text)
	}
	if _, err := os.Stat(filepath.Join(out, "manifest.json")); err != nil {
		t.Fatal(err)
	}
}

func TestExtractSFMaskedToken(t *testing.T) {
	srv, hits := extractFake(t, 0)
	old := sfOutput
	t.Cleanup(func() { sfOutput = old })
	for _, tok := range []string{"00D0000000000AB!AQ****", ""} {
		sfOutput = func(ctx context.Context, alias string) ([]byte, error) {
			return []byte(`{"result":{"accessToken":"` + tok + `","instanceUrl":"` + srv.URL + `"}}`), nil
		}
		code, text, err := runExtract("--out", filepath.Join(t.TempDir(), "b"), "--sf-org", "myorg")
		if code != 1 || err == nil || !strings.Contains(err.Error(), "did not reveal an access token") {
			t.Fatalf("%q: code %d err %v", tok, code, err)
		}
		if tok != "" && strings.Contains(text+err.Error(), tok) {
			t.Fatalf("token echoed")
		}
	}
	if hits.Load() != 0 {
		t.Fatalf("network calls: %d", hits.Load())
	}
}

func TestExtractTokenNeverPrinted(t *testing.T) {
	t.Setenv("SALESCOMPEL_SOURCE_TOKEN", extractToken)
	ok, _ := extractFake(t, 0)
	code, text, err := runExtract("--out", filepath.Join(t.TempDir(), "b"), "--instance-url", ok.URL, "--no-metadata")
	if code != 0 || err != nil || strings.Contains(text, extractToken) {
		t.Fatalf("success: code %d err %v\n%s", code, err, text)
	}
	bad, _ := extractFake(t, http.StatusUnauthorized)
	code, text, err = runExtract("--out", filepath.Join(t.TempDir(), "b"), "--instance-url", bad.URL, "--no-metadata")
	if err != nil && !strings.Contains(err.Error(), "the source session expired or the access token is invalid; sign in again and rerun") {
		t.Fatalf("wording: %v", err)
	}
	if code != 1 || err == nil || strings.Contains(text+err.Error(), extractToken) {
		t.Fatalf("401: code %d err %v\n%s", code, err, text)
	}
}

func TestExtractConnectionErrorHint(t *testing.T) {
	t.Setenv("SALESCOMPEL_SOURCE_TOKEN", extractToken)
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	code, _, err := runExtract("--out", filepath.Join(t.TempDir(), "b"), "--instance-url", url, "--no-metadata")
	hint := "could not connect to the source; check the instance URL and, for a private certificate, SSL_CERT_FILE"
	if code != 1 || err == nil || !strings.HasSuffix(err.Error(), "\n"+hint) {
		t.Fatalf("code %d err %v", code, err)
	}
}
