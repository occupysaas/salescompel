package mdapi

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
)

func zipped(t *testing.T, names []string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, name := range names {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		if name == "link" {
			h.SetMode(os.ModeSymlink | 0777)
		}
		f, e := w.CreateHeader(h)
		if e != nil {
			t.Fatal(e)
		}
		body := "<Package><version>65.0</version></Package>"
		if name == "large" {
			body = strings.Repeat("a", 4096)
		}
		if _, e = f.Write([]byte(body)); e != nil {
			t.Fatal(e)
		}
	}
	if e := w.Close(); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}

func TestReadZipLayouts(t *testing.T) {
	names := []string{"package.xml", "destructiveChangesPre.xml", "destructiveChangesPost.xml", "objects/Compat_P35_Obj.object"}
	a, e := ReadZip(zipped(t, names), DefaultLimits)
	if e != nil {
		t.Fatal(e)
	}
	for i := range names {
		names[i] = "unpackaged/" + names[i]
	}
	b, e := ReadZip(zipped(t, names), DefaultLimits)
	if e != nil || !reflect.DeepEqual(a, b) || a.Pre == nil || a.Post == nil {
		t.Fatal(e, a, b)
	}
}

func TestReadZipRefuses(t *testing.T) {
	many := []string{"package.xml"}
	for i := range 10000 {
		many = append(many, fmt.Sprint(i))
	}
	for _, names := range [][]string{{"package.xml", "../x"}, {"package.xml", "/abs"}, {"package.xml", "link"}, {"package.xml", "package.xml"}, many, {"package.xml", "large"}, {"foo"}} {
		lim := DefaultLimits
		if names[len(names)-1] == "large" {
			lim.Uncompressed = 128
		}
		_, e := ReadZip(zipped(t, names), lim)
		var bad *InvalidPackageError
		if !errors.As(e, &bad) {
			t.Fatal(names[0], e)
		}
	}
	r := strings.NewReader(strings.Repeat("a", 4096))
	_, e := readLimited(r, 128)
	if e == nil || r.Len() != 4096-129 {
		t.Fatal("inflation bound", r.Len(), e)
	}
}

// Substitute a counting inflater on this reader only. The header fits the
// budget, so this exercises the streaming check after preflight succeeds.
func TestReadZipInflatedByteBudget(t *testing.T) {
	data := zipped(t, []string{"package.xml"})
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	const size = 4096
	r := strings.NewReader(strings.Repeat("x", size))
	z.RegisterDecompressor(zip.Deflate, func(io.Reader) io.ReadCloser { return io.NopCloser(r) })
	lim := DefaultLimits
	lim.Uncompressed = int64(z.File[0].UncompressedSize64)
	_, err = readArchive(z, lim)
	var bad *InvalidPackageError
	if !errors.As(err, &bad) || int64(size-r.Len()) != lim.Uncompressed+1 {
		t.Fatalf("inflated %d bytes, limit %d, error %v", size-r.Len(), lim.Uncompressed, err)
	}
}

func TestReadZipAmbiguousPaths(t *testing.T) {
	for _, names := range [][]string{{"package.xml", "another/package.xml"}, {"package.xml", "objects", "objects/Compat_P35_Obj__c.object"}} {
		_, err := ReadZip(zipped(t, names), DefaultLimits)
		var bad *InvalidPackageError
		if !errors.As(err, &bad) {
			t.Fatalf("%v: %v", names, err)
		}
	}
}

func TestArchiveIncludesManifestBytes(t *testing.T) {
	a, err := ReadZip(zipped(t, []string{"unpackaged/package.xml"}), DefaultLimits)
	if err != nil || len(a.Files["package.xml"]) == 0 {
		t.Fatal(a, err)
	}
}
