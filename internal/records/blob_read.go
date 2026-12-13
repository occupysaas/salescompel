package records

import (
	"context"
	"errors"
	"io"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/files"
)

// BlobRef locates a file body: the SHA-256 it is stored under and the
// content type to serve it with ("" when the record has none).
type BlobRef struct{ SHA, ContentType string }

// BlobRef finds the body of an Attachment (Body) or ContentVersion
// (VersionData). The record is read through the caller's own read path, so
// a record the caller cannot read, a missing one, one in the bin and an
// object without a body all answer errNoResource, the same as a record GET.
func (t *Tx) BlobRef(ctx context.Context, object, id string) (BlobRef, error) {
	d, err := Describe(t.principal, object)
	if err != nil {
		return BlobRef{}, errNoResource
	}
	var sql string
	switch d.Name {
	case "Attachment":
		sql = "SELECT blob_sha256, content_type FROM public.attachments WHERE tenant_id=$1 AND id=$2"
	case "ContentVersion":
		sql = "SELECT blob_sha256, NULL::text FROM public.content_versions WHERE tenant_id=$1 AND id=$2"
	default:
		return BlobRef{}, errNoResource
	}
	row, err := t.Read(ctx, d.Name, id, "Id")
	if err != nil {
		return BlobRef{}, err
	}
	var sha, contentType *string
	err = t.db.QueryRow(ctx, sql, t.principal.Tenant, row["Id"]).Scan(&sha, &contentType)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && sha == nil {
		return BlobRef{}, errNoResource // a link version has no body
	}
	if err != nil {
		return BlobRef{}, dbError(err)
	}
	ref := BlobRef{SHA: *sha}
	if contentType != nil {
		ref.ContentType = *contentType
	}
	return ref, nil
}

// OpenBlob streams a stored body. Without a blob store, or when the store
// has lost the blob, it is errNoResource.
func OpenBlob(ctx context.Context, tenant, sha string) (io.ReadCloser, int64, error) {
	store := currentBlobStore()
	if store == nil {
		return nil, 0, errors.New("records: no blob store")
	}
	rc, size, err := store.Open(ctx, tenant, sha)
	if errors.Is(err, files.ErrNotFound) {
		return nil, 0, errNoResource
	}
	return rc, size, err
}
