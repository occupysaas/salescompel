package records

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"sync/atomic"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/files"
	"salescompel/internal/metadata"
)

// Plan 45 file bodies (spec "Files and notes", Storage). Body (Attachment)
// and VersionData (ContentVersion) are not catalog columns: a write passes
// them in data as an io.Reader (the loader), a Blob (a reader with the
// SHA-256 the bundle names), []byte, or a base64 string (REST JSON). The
// record hook streams them into the blob store in the record's transaction
// and keeps the hash in blob_sha256.

// blobStore is set at start (platform, CLI) before requests run. Each
// platform Open sets it, and two Opens may run at once, so it is read and
// written atomically.
var blobStore atomic.Pointer[blobHolder]

// blobHolder boxes the interface for the atomic pointer.
type blobHolder struct{ s files.Store }

// SetBlobStore gives records the store for file bodies. Without one, a write
// that carries a body fails.
func SetBlobStore(s files.Store) {
	if s == nil {
		blobStore.Store(nil)
		return
	}
	blobStore.Store(&blobHolder{s: s})
}

// SetBlobStoreIfUnset sets the store only when none is set. The bulk worker
// pool uses it: serve has already set the request pool's store, and Put
// writes through the caller's transaction, so workers need none of their own.
func SetBlobStoreIfUnset(s files.Store) {
	if s != nil {
		blobStore.CompareAndSwap(nil, &blobHolder{s: s})
	}
}

// currentBlobStore is the store set last, or nil.
func currentBlobStore() files.Store {
	if h := blobStore.Load(); h != nil {
		return h.s
	}
	return nil
}

// Blob is a body with the SHA-256 its source names; content that doesn't
// match fails the write with files.ErrHashMismatch.
type Blob struct {
	Reader io.Reader
	SHA256 string
}

// blobKey carries the body a create or update took out of its data to the
// object's hook.
type blobKey struct{}

type pendingBlob struct {
	object string
	value  any
}

// takeBlob removes the blob field from data and returns ctx carrying it for
// the hook. Objects without a blob field are left alone.
func takeBlob(ctx context.Context, o Object, data map[string]any) context.Context {
	f, ok := metadata.BlobField(o.Name)
	if !ok {
		return ctx
	}
	for k, v := range data {
		if strings.EqualFold(k, f.Name) {
			delete(data, k)
			return context.WithValue(ctx, blobKey{}, pendingBlob{o.Name, v})
		}
	}
	return ctx
}

// blobFor returns the body taken for object, or nil.
func blobFor(ctx context.Context, object string) any {
	b, ok := ctx.Value(blobKey{}).(pendingBlob)
	if !ok || b.object != object {
		return nil
	}
	return b.value
}

// storedBlob is what storing a body gives the record.
type storedBlob struct {
	sha, md5 string
	size     int64
}

// storeBlob streams value into the blob store within db's transaction.
func storeBlob(ctx context.Context, db database, p Principal, field string, value any) (storedBlob, error) {
	var r io.Reader
	want := ""
	switch v := value.(type) {
	case Blob:
		r, want = v.Reader, v.SHA256
	case io.Reader:
		r = v
	case []byte:
		r = bytes.NewReader(v)
	case string:
		raw, err := base64.StdEncoding.DecodeString(v)
		if err != nil {
			return storedBlob{}, fieldProblem("INVALID_FIELD", field+": value not of required type: base64", field)
		}
		r = bytes.NewReader(raw)
	default:
		return storedBlob{}, fieldProblem("INVALID_FIELD", field+": value not of required type: base64", field)
	}
	if r == nil {
		return storedBlob{}, fieldProblem("INVALID_FIELD", field+": value not of required type: base64", field)
	}
	store := currentBlobStore()
	if store == nil {
		return storedBlob{}, errors.New("records: no blob store for " + field)
	}
	tx, ok := db.(pgx.Tx)
	if !ok {
		return storedBlob{}, errors.New("records: a file body needs a transaction")
	}
	h := md5.New()
	sha, size, err := store.Put(ctx, tx, p.Tenant, io.TeeReader(r, h), want)
	if err != nil {
		return storedBlob{}, fmt.Errorf("%s: %w", field, err)
	}
	return storedBlob{sha: sha, md5: hex.EncodeToString(h.Sum(nil)), size: size}, nil
}

// fileTypes maps a lower-case extension to the FileType Salesforce derives
// from PathOnClient (observed: txt TEXT, snote SNOTE; the rest from the
// ContentVersion reference). Others are UNKNOWN.
var fileTypes = map[string]string{
	"txt": "TEXT", "snote": "SNOTE", "csv": "CSV", "pdf": "PDF", "rtf": "RTF", "xml": "XML",
	"html": "HTML", "htm": "HTML", "png": "PNG", "jpg": "JPG", "jpeg": "JPG", "gif": "GIF", "bmp": "BMP",
	"doc": "WORD", "docx": "WORD_X", "xls": "EXCEL", "xlsx": "EXCEL_X", "ppt": "POWER_POINT", "pptx": "POWER_POINT_X",
	"zip": "ZIP", "mp4": "MP4", "mp3": "MP3", "json": "JSON",
}

// fileKind derives FileType and FileExtension from PathOnClient.
func fileKind(pathOnClient string) (fileType, extension string) {
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(strings.ReplaceAll(pathOnClient, "\\", "/"))), ".")
	if ext == "" {
		return "UNKNOWN", ""
	}
	if t, ok := fileTypes[ext]; ok {
		return t, ext
	}
	return "UNKNOWN", ext
}

// titleFrom is the default Title of a version: the file name without its
// extension.
func titleFrom(pathOnClient string) string {
	base := path.Base(strings.ReplaceAll(pathOnClient, "\\", "/"))
	if base == "." || base == "/" {
		return ""
	}
	return strings.TrimSuffix(base, path.Ext(base))
}

// removeLooseChildren deletes the rows of a delete's set that no foreign key
// removes. These rows have polymorphic parents and are already in the bin.
func removeLooseChildren(ctx context.Context, db database, p Principal, set binSet) error {
	for _, name := range []string{"Attachment", "ContentDocumentLink", "EmailMessage", "Task", "Event", "Note"} {
		ids := set[name]
		if len(ids) == 0 {
			continue
		}
		o, err := p.Catalog.Object(name)
		if err != nil {
			return err
		}
		if _, err = db.Exec(ctx, "DELETE FROM "+o.TableSQL()+" WHERE tenant_id=$1 AND id=ANY($2)", p.Tenant, ids); err != nil {
			return dbError(err)
		}
	}
	return nil
}

// checkPolymorphic refuses a polymorphic lookup whose ID names no object it
// can point at, or no live row. It has no foreign key to do that.
func checkPolymorphic(ctx context.Context, db database, p Principal, target Object, found bool, id string) error {
	if !found {
		return errUnavailableReference()
	}
	var exists bool
	if err := db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM "+target.TableSQL()+" WHERE tenant_id=$1 AND id=$2)", p.Tenant, id).Scan(&exists); err != nil {
		return dbError(err)
	}
	if exists {
		return nil
	}
	if metadata.Recyclable(target) && !metadata.IsSetupObject(target.Name) {
		if deleted, err := inBin(ctx, db, p, target, id); err != nil {
			return dbError(err)
		} else if deleted {
			return entityIsDeleted(400)
		}
	}
	return errUnavailableReference()
}

// errUnavailableReference is checkLookups' answer for a hidden record; a
// missing polymorphic target answers the same, so the two can't be told
// apart (shr-11).
func errUnavailableReference() error {
	return invalid("INVALID_CROSS_REFERENCE_KEY", "Relationship is unavailable or still referenced")
}
