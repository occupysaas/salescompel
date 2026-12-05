package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"salescompel/internal/layout"
)

func TestLayoutCommands(t *testing.T) {
	adminFixture(t)
	var out bytes.Buffer
	if e := dispatch([]string{"user", "create"}, &out); e != nil {
		t.Fatal(e)
	}
	tenant := os.Getenv("SALESCOMPEL_TENANT")
	call := func(verb string, flags ...string) (string, error) {
		t.Helper()
		out.Reset()
		e := dispatch(append([]string{"layout", verb, "--tenant", tenant}, flags...), &out)
		return out.String(), e
	}
	account := []string{"--object", "Account", "--name", "Account Layout"}
	first, e := call("show", account...)
	if e != nil {
		t.Fatal(e)
	}
	expected, _ := json.MarshalIndent(layout.DefaultBody("Account"), "", "  ")
	if first != string(expected)+"\n" {
		t.Fatalf("show body: %s", first)
	}
	file := filepath.Join(t.TempDir(), "layout.json")
	if e = os.WriteFile(file, []byte(first), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = call("set", append(account, "--file", file)...); e != nil {
		t.Fatal(e)
	}
	second, e := call("show", account...)
	if e != nil || second != first {
		t.Fatalf("round trip %v: %s", e, second)
	}
	if _, e = call("assign", append(account, "--profile", "Nobody")...); e == nil || !strings.Contains(e.Error(), "unknown profile") {
		t.Fatalf("profile: %v", e)
	}
	if _, e = call("assign", "--object", "Account", "--name", "Missing", "--profile", "Standard User"); e == nil || !strings.Contains(e.Error(), "unknown layout") {
		t.Fatalf("layout: %v", e)
	}
	if _, e = call("assign", append(account, "--profile", "Standard User")...); e != nil {
		t.Fatal(e)
	}
	// Replacing an assigned layout preserves its identity and assignment.
	before, e := call("list")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = call("set", append(account, "--file", file)...); e != nil {
		t.Fatal(e)
	}
	after, e := call("list")
	if e != nil || after != before {
		t.Fatalf("replacement changed identity/assignments: %q -> %q (%v)", before, after, e)
	}
	lines := strings.Split(strings.TrimSpace(after), "\n")
	if len(lines) != 6 || !strings.Contains(lines[0], "\tAccount\tAccount Layout\tStandard User") || !strings.HasSuffix(strings.TrimSpace(lines[1]), "\tContact\tContact Layout") || !strings.HasSuffix(strings.TrimSpace(lines[2]), "\tLead\tLead Layout") || !strings.HasSuffix(strings.TrimSpace(lines[3]), "\tOpportunity\tOpportunity Layout") ||
		!strings.HasSuffix(strings.TrimSpace(lines[4]), "\tPricebook2\tPrice Book Layout") || !strings.HasSuffix(strings.TrimSpace(lines[5]), "\tProduct2\tProduct Layout") {
		t.Fatalf("list %q", after)
	}
	if _, e = call("delete", account...); e == nil || e.Error() != "layout is assigned to: Standard User" {
		t.Fatalf("delete: %v", e)
	}
	if e = os.WriteFile(file, []byte(`{"version":1,"detailSections":[{"columns":2,"rows":[["Missing"]]}]}`), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = call("set", "--object", "Account", "--name", "Invalid", "--file", file); e == nil || !strings.Contains(e.Error(), "INVALID_LAYOUT") {
		t.Fatalf("invalid: %v", e)
	}
	after, e = call("list")
	if e != nil || after != before {
		t.Fatalf("invalid write persisted: %q (%v)", after, e)
	}
	if got, e := call("list", "--object", "Contact"); e != nil || strings.Contains(got, "\tAccount\t") || !strings.Contains(got, "\tContact\t") {
		t.Fatalf("filter %q %v", got, e)
	}
}
