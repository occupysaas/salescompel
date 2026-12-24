package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	apicontract "salescompel/api"
	"strings"
	"testing"
	"time"
)

func TestHTTPServedOpenAPI(t *testing.T) {
	s := testStore(t)
	a, b := principals(t, s)
	restricted := a
	restricted.Role = "restricted"
	restricted.User = "contract-reader"
	rt := "restricted-contract-" + a.Tenant
	if err := s.Provision(context.Background(), rt, restricted); err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir()) // The binary serves no files from the checkout or asset root.
	server := httptest.NewServer(NewHandler(s, ""))
	defer server.Close()
	request := func(method, path, token string) *http.Response {
		t.Helper()
		r, err := http.NewRequest(method, server.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		r.Header.Set("X-Forwarded-Host", "PRIVATE_MARKER.invalid")
		res, err := server.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	for _, token := range []string{"token-" + a.Tenant, rt, "token-" + b.Tenant} {
		res := request("GET", apicontract.CandidateOpenAPIPath, token)
		data, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != 200 || string(data) != apicontract.CandidateOpenAPI() {
			t.Fatalf("contract status/bytes: %d", res.StatusCode)
		}
		for k, want := range map[string]string{"Content-Type": "application/yaml; charset=utf-8", "Cache-Control": "no-store", "X-Content-Type-Options": "nosniff", "Referrer-Policy": "no-referrer"} {
			if res.Header.Get(k) != want {
				t.Fatalf("%s: %q", k, res.Header.Get(k))
			}
		}
		if res.Header.Get("Content-Security-Policy") == "" {
			t.Fatal("missing CSP")
		}
		for _, marker := range []string{token, a.Tenant, b.Tenant, restricted.User, "PRIVATE_MARKER"} {
			if strings.Contains(string(data), marker) {
				t.Fatal("dynamic value leaked into static contract")
			}
		}
	}
	for _, tc := range []struct {
		method, path, token string
		status              int
		allow               string
	}{
		{"GET", apicontract.CandidateOpenAPIPath, "", 401, ""},
		{"GET", apicontract.CandidateOpenAPIPath, "bad", 401, ""},
		{"POST", apicontract.CandidateOpenAPIPath, "token-" + a.Tenant, 405, "GET"},
		{"HEAD", apicontract.CandidateOpenAPIPath, "token-" + a.Tenant, 405, "GET"},
		{"GET", "/services/data/v99.0/openapi.yaml", "token-" + a.Tenant, 404, ""},
	} {
		res := request(tc.method, tc.path, tc.token)
		data, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != tc.status || res.Header.Get("Allow") != tc.allow {
			t.Fatalf("%s %s: status %d Allow %q", tc.method, tc.path, res.StatusCode, res.Header.Get("Allow"))
		}
		if tc.method == "HEAD" {
			if len(data) != 0 {
				t.Fatal("HEAD returned body")
			}
			continue
		}
		var errors []map[string]any
		if json.Unmarshal(data, &errors) != nil || len(errors) != 1 || errors[0]["errorCode"] == nil {
			t.Fatal("missing JSON error shape")
		}
	}
	res := request("GET", "/services/data/v65.0", "token-"+a.Tenant)
	defer res.Body.Close()
	var resources map[string]string
	if json.NewDecoder(res.Body).Decode(&resources) != nil {
		t.Fatal("bad discovery")
	}
	if len(resources) != 10 || resources["actions"] != apiBase+"actions" || resources["process"] != apiBase+"process" || resources["recent"] != apiBase+"recent" || resources["openapi"] != apicontract.CandidateOpenAPIPath || resources["search"] != apiBase+"search" || resources["parameterizedSearch"] != apiBase+"parameterizedSearch" || resources["graphql"] != apiBase+"graphql" {
		t.Fatal("missing or widened resource discovery")
	}
}

func TestHTTPServedOpenAPIOAuthScope(t *testing.T) {
	s, u, id, _, now := httpApp(t, []string{"client_credentials"})
	h := NewHandlerWithOptions(s, "", Options{PublicURL: "https://crm.example.com", Now: func() time.Time { return now }})
	for _, tc := range []struct {
		scope  string
		status int
	}{{"id", 403}, {"api", 200}, {"full", 200}} {
		tokens, err := s.IssueTokens(context.Background(), TokenGrant{ClientID: id, User: u, Scope: tc.scope}, now, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("GET", apicontract.CandidateOpenAPIPath, nil)
		r.Header.Set("Authorization", "Bearer "+tokens.Access)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("scope %s: %d", tc.scope, w.Code)
		}
		if w.Code == 200 && w.Body.String() != apicontract.CandidateOpenAPI() {
			t.Fatal("OAuth served contract differs")
		}
	}
}

// TestSearchOpenAPI validates real search and recent handler exchanges with the candidate traffic
// validator. Keep Node dependencies optional for Go-only contributor setups.
func TestSearchOpenAPI(t *testing.T) {
	nodeDir, e := filepath.Abs("../../compat/clients/node")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Join(nodeDir, "node_modules/tsx")); e != nil {
		t.Skip("install compat/clients/node dependencies for traffic validation")
	}
	f := newWriteFixture(t)
	id := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Wiremarker", "Email": "wire@example.com"})
	if code, out := f.query("SELECT Id FROM Contact WHERE Id = '" + id + "' FOR VIEW"); code != 200 {
		t.Fatal(code, out)
	}
	var exchanges []map[string]any
	for _, path := range []string{
		"recent",
		"recent?limit=1",
		"search?q=" + url.QueryEscape("FIND {wiremarker} RETURNING Contact(Name,Email)"),
		"search?q=" + url.QueryEscape("FIND {wiremarker}"),
		"parameterizedSearch?q=wiremarker&in=nAmE&sobject=Account&sobject=Contact&Contact.fields=Name,Email",
		"parameterizedSearch?q=x",
		"search?q=" + url.QueryEscape("FIND 'privatephrase'"),
	} {
		w := bodyValidationRequest(t, f.h, "GET", apiBase+path, "", f.token)
		if strings.Contains(path, "parameterizedSearch?q=wiremarker") {
			body := w.Body.String()
			if !strings.Contains(body, id) || strings.Index(body, `"Id":`) > strings.Index(body, `"Email":`) {
				t.Fatal("Id must precede requested fields", body)
			}
		}
		exchanges = append(exchanges, map[string]any{"method": "GET", "path": apiBase + path, "request": map[string]any{"contentType": nil}, "response": map[string]any{"status": w.Code, "contentType": w.Header().Get("Content-Type"), "body": w.Body.String()}})
	}
	input, e := json.Marshal(exchanges)
	if e != nil {
		t.Fatal(e)
	}
	script := `import {readFileSync} from 'node:fs';
import {loadCandidateOpenAPI} from './src/candidate-openapi-contract.ts';
import {createCandidateTrafficValidator} from './src/candidate-openapi-traffic.ts';
const validator=await createCandidateTrafficValidator(await loadCandidateOpenAPI());
for (const exchange of JSON.parse(readFileSync(0,'utf8'))) {
 exchange.response.body=new TextEncoder().encode(exchange.response.body);
 const result=validator.validate(exchange);
 if (result.requestIssues.length || result.responseIssues.length) throw new Error(JSON.stringify({path:exchange.path,...result}));
}
console.log('Seven search/recent handler exchanges validated');`
	cmd := exec.Command("node", "--import", "tsx", "--input-type=module", "-e", script)
	cmd.Dir = nodeDir
	cmd.Stdin = bytes.NewReader(input)
	out, e := cmd.CombinedOutput()
	if e != nil {
		t.Fatalf("candidate traffic: %v\n%s", e, out)
	}
	t.Log(string(out))
}
