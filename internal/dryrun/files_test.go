package dryrun

import (
	"slices"
	"testing"

	"salescompel/internal/bundle"
)

func TestFileMissing(t *testing.T) {
	in := csvInput(map[string]string{"Attachment": "Id,Name\n00P000000000001,a\n00P000000000002,b\n00P000000000003,c\n"})
	in.Binaries["Attachments/00P000000000001"] = csvEntry("Attachments/00P000000000001", "x")
	got := ClassifyFiles(in)
	missing := withCode(got, "file-missing")
	if len(missing) != 1 || missing[0].Severity != Blocker || *missing[0].Rows != 2 || !slices.Equal(missing[0].Lines, []int{2, 3}) {
		t.Fatalf("items = %+v", got)
	}
	var ok []Item
	for _, it := range got {
		if it.Code == "" {
			ok = append(ok, it)
		}
	}
	if len(ok) != 1 || ok[0].Classification != Supported || *ok[0].Rows != 1 || len(withCode(got, "file-orphan")) != 0 {
		t.Fatalf("items = %+v", got)
	}
}

func TestFileOrphan(t *testing.T) {
	in := csvInput(map[string]string{"ContentVersion": "Id\n068000000000001\n"})
	in.Binaries["ContentVersion/068000000000001"] = csvEntry("ContentVersion/068000000000001", "x")
	in.Binaries["ContentVersion/068000000000002"] = csvEntry("ContentVersion/068000000000002", "y")
	got := ClassifyFiles(in)
	orphan := withCode(got, "file-orphan")
	if len(orphan) != 1 || orphan[0].Severity != Warning || *orphan[0].Rows != 1 || len(withCode(got, "file-missing")) != 0 {
		t.Fatalf("items = %+v", got)
	}
}

func TestFileBundleSha(t *testing.T) {
	in := csvInput(map[string]string{"ContentVersion": "Id,SalesCompelFileSha256\n1,aaa\n2,bbb\n3,\n"})
	in.Kind = bundle.KindBundle
	in.Binaries["aaa"] = csvEntry("files/aaa", "x")
	in.Binaries["ccc"] = csvEntry("files/ccc", "x")
	got := ClassifyFiles(in)
	if m := withCode(got, "file-missing"); len(m) != 1 || !slices.Equal(m[0].Lines, []int{2, 3}) {
		t.Fatalf("items = %+v", got)
	}
	if o := withCode(got, "file-orphan"); len(o) != 1 || *o[0].Rows != 1 {
		t.Fatalf("items = %+v", got)
	}
}

func TestFileProblemSkipsOrphans(t *testing.T) {
	in := csvInput(map[string]string{"Attachment": "Id\n1,extra\n"})
	in.Binaries["Attachments/1"] = csvEntry("Attachments/1", "x")
	if got := ClassifyFiles(in); len(got) != 0 {
		t.Fatalf("items = %+v", got)
	}
}

func TestFileKeyColumnMissing(t *testing.T) {
	in := csvInput(map[string]string{"Attachment": "Name\na\nb\n"})
	got := ClassifyFiles(in)
	if m := withCode(got, "file-missing"); len(m) != 1 || m[0].Severity != Blocker || *m[0].Rows != 2 {
		t.Fatalf("items = %+v", got)
	}
	in = csvInput(map[string]string{"ContentVersion": "Id\n1\n"})
	in.Kind = bundle.KindBundle
	if m := withCode(ClassifyFiles(in), "file-missing"); len(m) != 1 || *m[0].Rows != 1 {
		t.Fatalf("items = %+v", m)
	}
}

func TestFileEmptyShaCell(t *testing.T) {
	in := csvInput(map[string]string{"Attachment": "Id,SalesCompelFileSha256\n1,\n"})
	in.Kind = bundle.KindBundle
	if m := withCode(ClassifyFiles(in), "file-missing"); len(m) != 1 || *m[0].Rows != 1 {
		t.Fatalf("attachment = %+v", m)
	}
	in = csvInput(map[string]string{"ContentVersion": "Id,SalesCompelFileSha256,ContentUrl\n1,,https://example.test/a\n2,,\n"})
	in.Kind = bundle.KindBundle
	m := withCode(ClassifyFiles(in), "file-missing")
	if len(m) != 1 || *m[0].Rows != 1 || !slices.Equal(m[0].Lines, []int{2}) {
		t.Fatalf("content version = %+v", m)
	}
}
