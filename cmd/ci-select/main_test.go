package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"salescompel/internal/ciselect"
	"strings"
	"testing"
)

func TestNoBaseIsFull(t *testing.T)    { testFull(t, "--base=unknown", "no merge base") }
func TestLabelForcesFull(t *testing.T) { testFull(t, "--label-full", "full-ci") }
func testFull(t *testing.T, arg, reason string) {
	t.Chdir("../..")
	summary := t.TempDir() + "/summary"
	t.Setenv("GITHUB_STEP_SUMMARY", summary)
	var out bytes.Buffer
	err := run([]string{arg}, func(...string) ([]byte, error) { return nil, errors.New("missing base") }, &out)
	var s ciselect.Selection
	if err != nil || json.Unmarshal(out.Bytes(), &s) != nil || !s.Full || len(s.CoreRegex) == 0 {
		t.Fatalf("%s %v", out.Bytes(), err)
	}
	if s.GoShards < 1 || !strings.Contains(strings.Join(s.Groups, " "), "go-1") {
		t.Fatalf("no Go shards: %+v", s)
	}
	// A job's outputs are limited to 1 MiB; a large change's reasons exceed it.
	if len(s.Reasons) != 0 || strings.Contains(out.String(), "Reasons") {
		t.Fatalf("the reasons belong in the summary only: %s", out.Bytes())
	}
	data, err := os.ReadFile(summary)
	if err != nil || !strings.Contains(string(data), reason) {
		t.Fatalf("%s %v", data, err)
	}
}

func TestGraphFoldsVariantsIntoImportedPackage(t *testing.T) {
	graph, err := decodeGraph(strings.NewReader(`
{"ImportPath":"salescompel/b [salescompel/a.test]","ForTest":"salescompel/a","Imports":["salescompel/c"]}
{"ImportPath":"salescompel/a_test [salescompel/a.test]","ForTest":"salescompel/a","Imports":["salescompel/b [salescompel/a.test]"]}
{"ImportPath":"salescompel/a.test","Imports":["salescompel/a_test [salescompel/a.test]","testing"]}
`))
	if err != nil || len(graph) != 2 || strings.Join(graph["salescompel/b"], " ") != "salescompel/c" || strings.Join(graph["salescompel/a"], " ") != "salescompel/b" {
		t.Fatalf("%v %v", graph, err)
	}
}
