package mdapi

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// A stored entry fills the archive to the requested wire size.
func deployZip(t *testing.T, size int) []byte {
	t.Helper()
	write := func(padding int) []byte {
		var b bytes.Buffer
		b.Grow(padding + 512)
		z := zip.NewWriter(&b)
		for _, entry := range []struct {
			name string
			data []byte
		}{{"package.xml", []byte("<Package/>")}, {"documents/Compat_P35.document", make([]byte, padding)}} {
			w, err := z.CreateHeader(&zip.FileHeader{Name: entry.name, Method: zip.Store})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = w.Write(entry.data); err != nil {
				t.Fatal(err)
			}
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	return write(size - len(write(0)))
}

func TestDeployEnvelopeAtZipLimit(t *testing.T) {
	size := int(DefaultLimits.Compressed)
	data := deployZip(t, size)
	if len(data) != size {
		t.Fatal(len(data))
	}
	prefix, suffix, _ := bytes.Cut(envelope("<deploy><zipFile>BASE64</zipFile></deploy>"), []byte("BASE64"))
	body := make([]byte, 0, len(prefix)+base64.StdEncoding.EncodedLen(size)+len(suffix))
	body = append(body, prefix...)
	body = base64.StdEncoding.AppendEncode(body, data)
	body = append(body, suffix...)
	op, _, n, err := ParseEnvelope(body)
	if err != nil {
		t.Fatal(err)
	}
	if op != "deploy" || len(n.Value("zipFile")) != base64.StdEncoding.EncodedLen(size) {
		t.Fatal("incomplete deploy payload")
	}
	if _, err := ReadZip(data, DefaultLimits); err != nil {
		t.Fatal(err)
	}
	_, err = ReadZip(append(data, 0), DefaultLimits)
	var bad *InvalidPackageError
	if !errors.As(err, &bad) || bad.Reason != "archive exceeds limits" {
		t.Fatalf("one byte over zip limit: %v", err)
	}
}

func TestRetrieveEnvelopeTenThousandMembers(t *testing.T) {
	var s strings.Builder
	s.WriteString("<retrieve><request><unpackaged><types>")
	for i := range 10_000 {
		fmt.Fprintf(&s, "<members>Compat_P35_%05d</members>", i)
	}
	s.WriteString("<name>Layout</name></types><version>65.0</version></unpackaged></request></retrieve>")
	_, _, n, err := ParseEnvelope([]byte(envelope(s.String())))
	if err != nil {
		t.Fatal(err)
	}
	children := n.Child("request").Child("unpackaged").Child("types").Children
	if len(children) != 10_001 || children[9999].Text != "Compat_P35_09999" {
		t.Fatal("incomplete member list")
	}
}
