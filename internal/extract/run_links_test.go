package extract

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"salescompel/internal/bundle"
)

func manifestEntries(t *testing.T, out string) []bundle.InaccessibleEntry {
	t.Helper()
	in, err := bundle.Open([]string{out}, bundle.DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	return in.Manifest.Inaccessible
}

var needsVersions = bundle.InaccessibleEntry{Area: "data", Object: "ContentDocumentLink", Reason: "needs ContentVersion"}

func hasEntry(es []bundle.InaccessibleEntry, want bundle.InaccessibleEntry) bool {
	for _, e := range es {
		if e == want {
			return true
		}
	}
	return false
}

func TestLinksWithoutContentVersionSelected(t *testing.T) {
	o := newOrg(t)
	opts := runOpts(t.TempDir())
	opts.Objects = []string{"Account", "ContentDocumentLink"}
	opts.NoMetadata = true
	sum, err := Run(context.Background(), o.client(t), opts)
	if err != nil || sum.Inaccessible != 1 {
		t.Fatalf("%v %+v", err, sum)
	}
	if es := manifestEntries(t, opts.Out); !hasEntry(es, needsVersions) {
		t.Fatalf("entries %+v", es)
	}
	if _, err := os.Stat(filepath.Join(opts.Out, "data", "ContentDocumentLink.csv")); !os.IsNotExist(err) {
		t.Fatalf("links written: %v", err)
	}
}

func TestLinksWhenContentVersionInaccessible(t *testing.T) {
	o := newOrg(t)
	o.denyDescribe = "ContentVersion"
	opts := runOpts(t.TempDir())
	opts.NoMetadata = true
	sum, err := Run(context.Background(), o.client(t), opts)
	if err != nil || sum.Inaccessible != 2 {
		t.Fatalf("%v %+v", err, sum)
	}
	es := manifestEntries(t, opts.Out)
	cv := bundle.InaccessibleEntry{Area: "data", Object: "ContentVersion", Reason: "INSUFFICIENT_ACCESS"}
	if !hasEntry(es, needsVersions) || !hasEntry(es, cv) {
		t.Fatalf("entries %+v", es)
	}
}

func TestLinksWithNoContentVersionRows(t *testing.T) {
	o := newOrg(t)
	o.emptyObject = "ContentVersion"
	opts := runOpts(t.TempDir())
	opts.NoMetadata = true
	sum, err := Run(context.Background(), o.client(t), opts)
	if err != nil || sum.Inaccessible != 0 || sum.Objects != 5 {
		t.Fatalf("%v %+v", err, sum)
	}
	if _, err := os.Stat(filepath.Join(opts.Out, "data", "ContentDocumentLink.csv")); err != nil {
		t.Fatal(err)
	}
}
