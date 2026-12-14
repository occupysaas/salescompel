package records

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/files"
)

// fakeBlobStore has no blobs; it only tells which store answered.
type fakeBlobStore struct{ name string }

func (f *fakeBlobStore) Put(context.Context, pgx.Tx, string, io.Reader, string) (string, int64, error) {
	return "", 0, errors.New("fake: no put")
}
func (f *fakeBlobStore) Open(context.Context, string, string) (io.ReadCloser, int64, error) {
	return nil, 0, files.ErrNotFound
}
func (f *fakeBlobStore) Exists(context.Context, pgx.Tx, string, string) (bool, error) {
	return false, nil
}

func keepBlobStore(t *testing.T) {
	t.Helper()
	before := currentBlobStore()
	t.Cleanup(func() { SetBlobStore(before) })
}

func TestBlobStoreSetRules(t *testing.T) {
	keepBlobStore(t)
	a, b := &fakeBlobStore{name: "a"}, &fakeBlobStore{name: "b"}

	SetBlobStore(nil)
	if _, _, err := OpenBlob(context.Background(), "t", "sha"); err == nil || errors.Is(err, errNoResource) {
		t.Fatalf("no store: %v", err)
	}
	SetBlobStoreIfUnset(nil)
	if currentBlobStore() != nil {
		t.Fatal("IfUnset(nil) set a store")
	}
	SetBlobStoreIfUnset(a)
	SetBlobStoreIfUnset(b)
	if currentBlobStore() != files.Store(a) {
		t.Fatal("IfUnset replaced a set store")
	}
	if _, _, err := OpenBlob(context.Background(), "t", "sha"); !errors.Is(err, errNoResource) {
		t.Fatalf("missing blob: %v", err)
	}
	SetBlobStore(b)
	if currentBlobStore() != files.Store(b) {
		t.Fatal("Set did not replace the store")
	}
	SetBlobStore(nil)
	if currentBlobStore() != nil {
		t.Fatal("Set(nil) kept a store")
	}
}

// Two platform Opens set the store at once while requests read it
// (TestCatalogConcurrentOpen). Under -race this failed before the store
// was atomic.
func TestBlobStoreConcurrentSetAndRead(t *testing.T) {
	keepBlobStore(t)
	SetBlobStore(nil)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(4)
		go func() {
			defer wg.Done()
			// The write path reads the store, then stops: no transaction.
			_, _ = storeBlob(context.Background(), nil, Principal{}, "VersionData", []byte("x"))
		}()
		go func() {
			defer wg.Done()
			SetBlobStore(&fakeBlobStore{name: "set"})
		}()
		go func() {
			defer wg.Done()
			SetBlobStoreIfUnset(&fakeBlobStore{name: "ifunset"})
		}()
		go func() {
			defer wg.Done()
			// No store yet or a missing blob: either answer is fine here;
			// the race detector checks the access.
			_, _, _ = OpenBlob(context.Background(), "t", "sha")
		}()
	}
	wg.Wait()
	if currentBlobStore() == nil {
		t.Fatal("no store after concurrent sets")
	}
}
