package platform

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"

	"salescompel/internal/records"
)

// blobFields maps a file object to the blob field its download URL names.
var blobFields = map[string]string{"Attachment": "Body", "ContentVersion": "VersionData"}

// isBlobRoute reports whether parts is sobjects/{object}/{id}/{blob field}.
func isBlobRoute(object string, parts []string) bool {
	return len(parts) == 4 && strings.EqualFold(blobFields[object], parts[3]) && parts[3] == blobFields[object]
}

// defaultBlobType is what Salesforce serves for a file with no content type
// (observed 2026-12-09: the literal `application/octetstream`).
const defaultBlobType = "application/octetstream"

// serveBlob handles GET /sobjects/Attachment/{id}/Body and
// GET /sobjects/ContentVersion/{id}/VersionData: the raw bytes, with the
// record's content type and no Content-Disposition (observed). A record the
// caller cannot read answers NOT_FOUND like a record GET. Other methods are
// refused as on a record.
func serveBlob(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, object, id string) {
	if !method(w, r, "GET") {
		return
	}
	var ref records.BlobRef
	if e := s.within(ctx, p, func(s *Store, p Principal) error {
		var e error
		ref, e = s.recordTx(p).BlobRef(ctx, object, id)
		return e
	}); e != nil {
		writeError(w, e)
		return
	}
	rc, size, e := records.OpenBlob(ctx, p.Tenant, ref.SHA)
	if e != nil {
		writeError(w, e)
		return
	}
	defer rc.Close()
	contentType := ref.ContentType
	if contentType == "" {
		contentType = defaultBlobType
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	w.WriteHeader(http.StatusOK)
	io.Copy(w, rc) // a dropped client ends the copy; the status is sent
}
