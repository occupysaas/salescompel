package extract

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func manifestOf(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A run that fails midway continues with Resume and ends with the bundle an
// uninterrupted run writes, without reading the finished objects again.
func TestResumeContinues(t *testing.T) {
	whole := newOrg(t)
	want := runOpts(t.TempDir())
	if _, err := Run(context.Background(), whole.client(t), want); err != nil {
		t.Fatal(err)
	}

	o := newOrg(t)
	o.failDescribeAt = 3 // Account and Contact finish, Attachment fails
	opts := runOpts(t.TempDir())
	if _, err := Run(context.Background(), o.client(t), opts); !errors.Is(err, ErrUnauthorized) {
		t.Fatal(err)
	}
	before := len(o.calls())
	opts.Resume = true
	sum, err := Run(context.Background(), o.client(t), opts)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Objects != 5 || sum.Rows != 6 || sum.Files != 2 || sum.Components != 1 {
		t.Fatalf("%+v", sum)
	}
	for _, call := range o.calls()[before:] {
		if strings.HasSuffix(call, "/sobjects/Account/describe") || strings.HasSuffix(call, "/sobjects/Contact/describe") {
			t.Errorf("a finished object was read again: %s", call)
		}
	}
	if got := manifestOf(t, opts.Out); got != manifestOf(t, want.Out) {
		t.Fatalf("resumed manifest differs:\n%s\n%s", got, manifestOf(t, want.Out))
	}
	ents, _ := os.ReadDir(opts.Out)
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	if !slices.Equal(names, []string{"data", "files", "manifest.json", "metadata"}) {
		t.Fatal(names)
	}
	if _, err := os.Stat(opts.Out + ".partial"); !os.IsNotExist(err) {
		t.Fatal("partial left", err)
	}
}

func TestResumeRefusals(t *testing.T) {
	o := newOrg(t)
	opts := runOpts(t.TempDir())
	opts.Resume = true
	if _, err := Run(context.Background(), o.client(t), opts); err == nil || !strings.Contains(err.Error(), "nothing to resume") {
		t.Fatal(err)
	}
	opts.Resume = false
	o.failDescribeAt = 2
	if _, err := Run(context.Background(), o.client(t), opts); err == nil {
		t.Fatal("want error")
	}
	other := opts
	other.Resume, other.NoFiles = true, true
	if _, err := Run(context.Background(), o.client(t), other); err == nil || !strings.Contains(err.Error(), "used other options") {
		t.Fatal(err)
	}
	// Another org answers: the kept part is not mixed with it.
	o.handle("GET /services/data/v66.0/query", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, recordsJSON(`{"Id":"00D000000000002AAA","OrganizationType":"x"}`))
	})
	opts.Resume = true
	c, _ := NewClient(o.URL, runToken, "66.0", nil)
	if _, err := Run(context.Background(), c, opts); err == nil || !strings.Contains(err.Error(), "another org") {
		t.Fatal(err)
	}
	// Without Resume the kept part is dropped and the run starts over.
	opts.Resume = false
	if sum, err := Run(context.Background(), o.client(t), opts); err != nil || sum.Objects != 5 {
		t.Fatal(sum, err)
	}
}

// A file object cut off between downloads keeps the bodies it stored.
func TestResumeKeepsDownloads(t *testing.T) {
	old := retryDelay
	retryDelay = 0
	t.Cleanup(func() { retryDelay = old })
	f := newFake(t)
	f.handle("GET /services/data/v65.0/sobjects", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"sobjects":[{"name":"Attachment","queryable":true}]}`)
	})
	f.handle("GET /services/data/v65.0/sobjects/Attachment/describe", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"fields":[{"name":"Id","type":"id"},{"name":"SystemModstamp","type":"datetime"},{"name":"Body","type":"base64"}]}`)
	})
	f.handle("GET /services/data/v65.0/query", func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Query().Get("q"), "FROM Organization") {
			fmt.Fprint(w, recordsJSON(`{"Id":"00D000000000001AAA","OrganizationType":"x"}`))
			return
		}
		fmt.Fprint(w, recordsJSON(`{"Id":"00P1AAAAAAAAAAA","SystemModstamp":"s1"}`, `{"Id":"00P2AAAAAAAAAAA","SystemModstamp":"s2"}`, `{"Id":"00P3AAAAAAAAAAA","SystemModstamp":"s3"}`))
	})
	var downloads [4]atomic.Int32
	var expired atomic.Bool
	expired.Store(true)
	f.handle("GET /services/data/v65.0/sobjects/Attachment/{id}/Body", func(w http.ResponseWriter, r *http.Request) {
		n := int(r.PathValue("id")[3] - '0')
		downloads[n].Add(1)
		if n == 3 && expired.Load() {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `[{"message":"m","errorCode":"INVALID_SESSION_ID"}]`)
			return
		}
		fmt.Fprintf(w, "body %d", n)
	})
	c, _ := NewClient(f.URL, "tok", "65.0", nil)
	opts := runOpts(t.TempDir())
	opts.NoMetadata = true
	_, err := Run(context.Background(), c, opts)
	var kept *InterruptedError
	if !errors.As(err, &kept) || !errors.Is(err, ErrUnauthorized) {
		t.Fatal(err)
	}
	// The second body goes missing: it is fetched again, the first is not.
	if err := os.Remove(filepath.Join(kept.Partial, "files", shaOf("body 2"))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kept.Partial, "files", "stray"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	expired.Store(false)
	opts.Resume = true
	sum, err := Run(context.Background(), c, opts)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Rows != 3 || sum.Files != 3 || downloads[1].Load() != 1 || downloads[2].Load() != 2 || downloads[3].Load() != 2 {
		t.Fatalf("%+v %d %d %d", sum, downloads[1].Load(), downloads[2].Load(), downloads[3].Load())
	}
	ents, _ := os.ReadDir(filepath.Join(opts.Out, "files"))
	if len(ents) != 3 {
		t.Fatal(ents)
	}
	b, _ := os.ReadFile(filepath.Join(opts.Out, "data", "Attachment.csv"))
	if !strings.Contains(string(b), "00P1AAAAAAAAAAA,s1,"+shaOf("body 1")) || !strings.Contains(string(b), "00P3AAAAAAAAAAA,s3,"+shaOf("body 3")) {
		t.Fatal(string(b))
	}
}
