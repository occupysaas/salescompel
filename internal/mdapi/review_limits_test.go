package mdapi

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func heapBytes() uint64 {
	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	return stats.HeapAlloc
}

func TestEnvelopeBudgets(t *testing.T) {
	body := []byte(envelope("<retrieve><request><apiVersion>65</apiVersion></request></retrieve>"))
	old := DefaultLimits.Compressed
	defer func() { DefaultLimits.Compressed = old }()
	DefaultLimits.Compressed = int64(len(body))
	if _, _, _, err := ParseEnvelope(body); err != nil {
		t.Fatal(err)
	}
	DefaultLimits.Compressed--
	_, _, _, err := ParseEnvelope(body)
	var p *ParseError
	if !errors.As(err, &p) {
		t.Fatalf("over byte cap: %v", err)
	}
}

func TestReviewWireShapes(t *testing.T) {
	for _, tc := range []struct{ status, want string }{{"Pending", "null"}, {"InProgress", "[]"}, {"Succeeded", "[]"}} {
		r := DeployResult{Status: tc.status, Done: tc.status == "Succeeded"}
		if tc.status == "Pending" {
			r.Notifications = []string{}
			r.DeployExtensionResults = []string{}
		}
		for _, key := range []string{"notifications", "deployExtensionResults"} {
			b, e := json.Marshal(r.REST()[key])
			if e != nil || string(b) != tc.want {
				t.Errorf("%s %s = %s, want %s", tc.status, key, b, tc.want)
			}
		}
	}
	props := FileProperties{NamespacePrefix: "Compat_P35"}
	for _, value := range []any{props, RetrieveResult{FileProperties: []FileProperties{props}}} {
		b, e := xml.Marshal(value)
		if e != nil {
			t.Fatal(e)
		}
		_, list := value.(FileProperties)
		if strings.Contains(string(b), "<namespacePrefix>") != list {
			t.Errorf("%T: %s", value, b)
		}
	}
}

func TestReviewDirectoryLimit(t *testing.T) {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	if _, err := w.Create("layouts/"); err != nil {
		t.Fatal(err)
	}
	f, err := w.Create("package.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Write([]byte("<Package/>")); err != nil {
		t.Fatal(err)
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	lim := DefaultLimits
	lim.Files = 1
	_, err = ReadZip(b.Bytes(), lim)
	var bad *InvalidPackageError
	if !errors.As(err, &bad) {
		t.Fatalf("expected entry count error, got %v", err)
	}
}

func TestReviewSuffix(t *testing.T) {
	file := "layouts/Compat_P35.xml"
	c, m := Split(&Archive{Files: map[string][]byte{file: []byte("<")}})
	if len(c) != 0 || len(m) != 1 || m[0].FileName != file || m[0].ProblemType != "Error" || !strings.Contains(m[0].Problem, "suffix") {
		t.Fatalf("%v %v", c, m)
	}
}

func TestReviewRetainedPaths(t *testing.T) {
	var paths [][]string
	Merge(tree(t, "<r><x><y><z><a/><b/></z></y></x></r>"), tree(t, "<r><x><y><z/></y></x></r>"), func(p []string) bool { paths = append(paths, p); return false })
	if !reflect.DeepEqual(paths, [][]string{{"x", "y", "z", "a"}, {"x", "y", "z", "b"}}) {
		t.Fatal(paths)
	}
}

// Use a small budget with ordinary metadata so a regression is inexpensive.
func TestReviewElementBudgets(t *testing.T) {
	body := []byte(envelope("<retrieve><request/></retrieve>"))
	before := heapBytes()
	_, _, node, err := parseEnvelope(body, 3)
	after := heapBytes()
	runtime.KeepAlive(node)
	t.Logf("envelope retained heap %d -> %d bytes", before, after)
	var p *ParseError
	if !errors.As(err, &p) || p.Msg != "too many XML elements" || after > before+64<<20 {
		t.Fatalf("error %v, retained heap %d -> %d", err, before, after)
	}
	if _, _, _, err := parseEnvelope(body, 4); err != nil {
		t.Fatal(err)
	}
	a := &Archive{Files: map[string][]byte{}}
	for i := range 20 {
		a.Files[fmt.Sprintf("layouts/Compat_P35_%02d.layout", i)] = []byte("<Layout><layoutSections/></Layout>")
	}
	for _, tc := range []struct{ file, total int }{{1, 40}, {2, 39}, {2, 40}} {
		before := heapBytes()
		c, m := split(a, tc.file, tc.total)
		after := heapBytes()
		runtime.KeepAlive(c)
		runtime.KeepAlive(a)
		t.Logf("split budgets %d/%d retained heap %d -> %d bytes", tc.file, tc.total, before, after)
		if after > before+256<<20 {
			t.Fatalf("retained heap %d -> %d", before, after)
		}
		if tc.file == 2 && tc.total == 40 {
			if len(c) != 20 || len(m) != 0 {
				t.Fatal(len(c), m)
			}
			continue
		}
		if len(c) != 0 || len(m) != 1 || m[0].Problem != "The deployment package is invalid: too many XML elements" || m[0].ProblemType != "Error" {
			t.Fatalf("components %d, messages %v", len(c), m)
		}
	}
}
