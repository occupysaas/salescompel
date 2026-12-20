package platform

import (
	"context"
	"errors"
	"io"
	"path"
	"slices"
	"strings"

	"salescompel/internal/mail"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
)

// emailAttachmentMaxBytes is the most file bytes one input attaches (D79-12).
const emailAttachmentMaxBytes = 25 << 20

// emailFile is one attached ContentVersion: its document, its title for the
// Task line, the name it is sent under, the body it was checked with, and
// whether the sender owns the document (D79-13).
type emailFile struct {
	Version, Document, Title, Name, SHA string
	Owned                               bool
}

// errAttachmentRefused is O52's answer for a file p can't attach.
var errAttachmentRefused = &actionError{"INVALID_CROSS_REFERENCE_KEY", "invalid cross reference id"}

// emailAttachmentRefs reads each ContentVersion, its document's owner and
// its body's reference as p, in tx (D79-11). A version, document or body p
// can't read, a missing one and another tenant's all fail with O52's
// cross-reference error. No body is opened here.
func emailAttachmentRefs(ctx context.Context, tx *records.Tx, p Principal, ids []string) ([]emailFile, error) {
	sender, senderErr := recordid.Normalize("", p.User)
	files := make([]emailFile, 0, len(ids))
	for _, id := range ids {
		version, err := tx.Read(ctx, "ContentVersion", id, "Id", "Title", "PathOnClient", "ContentDocumentId")
		if err != nil {
			return nil, attachmentRefused(err)
		}
		docID, _ := version["ContentDocumentId"].(string)
		document, err := tx.Read(ctx, "ContentDocument", docID, "OwnerId")
		if err != nil {
			return nil, attachmentRefused(err)
		}
		ref, err := tx.BlobRef(ctx, "ContentVersion", id)
		if err != nil {
			return nil, attachmentRefused(err)
		}
		owner, _ := document["OwnerId"].(string)
		ownerID, ownerErr := recordid.Normalize("", owner)
		title, _ := version["Title"].(string)
		pathOnClient, _ := version["PathOnClient"].(string)
		files = append(files, emailFile{Version: id, Document: docID, Title: title, Name: attachmentName(title, pathOnClient), SHA: ref.SHA,
			Owned: senderErr == nil && ownerErr == nil && ownerID == sender})
	}
	return files, nil
}

// readEmailAttachments checks the files as p in a transaction of their own,
// then, once it has ended, reads their bodies, as serveBlob does: a send
// never holds a pooled connection while the blob store takes another. The
// running total stops at emailAttachmentMaxBytes before the file that would
// pass it is read (D79-12). The send transaction checks the files again
// (sameAttachments).
func (s *Store) readEmailAttachments(ctx context.Context, p Principal, ids []string) ([]emailFile, []mail.Attachment, error) {
	var files []emailFile
	if err := s.within(ctx, p, func(s *Store, p Principal) error {
		var err error
		files, err = emailAttachmentRefs(ctx, s.recordTx(p), p, ids)
		return err
	}); err != nil {
		return nil, nil, err
	}
	var total int64
	attached := make([]mail.Attachment, 0, len(files))
	for _, f := range files {
		rc, size, err := records.OpenBlob(ctx, p.Tenant, f.SHA)
		if err != nil {
			return nil, nil, attachmentRefused(err)
		}
		if total+size > emailAttachmentMaxBytes {
			_ = rc.Close()
			return nil, nil, &actionError{"INVALID_INPUT", "Email attachments can total at most 25 MB."}
		}
		total += size
		data, err := io.ReadAll(io.LimitReader(rc, size+1))
		_ = rc.Close()
		if err != nil || int64(len(data)) != size {
			return nil, nil, errEmailNotSent
		}
		attached = append(attached, mail.Attachment{Name: f.Name, ContentType: mail.ContentTypeFor(f.Name), Data: data})
	}
	return files, attached, nil
}

// sameAttachments reports whether the send transaction's check found the
// same bodies as the one the bytes were read after.
func sameAttachments(now, read []emailFile) bool {
	return slices.EqualFunc(now, read, func(a, b emailFile) bool { return a.Version == b.Version && a.SHA == b.SHA })
}

// attachmentRefused answers a file p can't read, a missing one and one of
// another tenant alike, so the send tells nothing about files p can't see.
// Storage failures pass through.
func attachmentRefused(err error) error {
	var api *APIError
	if errors.As(err, &api) && api.Status < 500 {
		return errAttachmentRefused
	}
	return err
}

// attachmentName is the file name sent: the title, plus PathOnClient's
// extension when the title doesn't already end with it (any case).
func attachmentName(title, pathOnClient string) string {
	ext := path.Ext(strings.ReplaceAll(pathOnClient, "\\", "/"))
	if ext == "" || strings.HasSuffix(strings.ToLower(title), strings.ToLower(ext)) {
		return title
	}
	return title + ext
}

// linkEmailFiles links each distinct document the sender owns to the logged
// email through the sender's own write path; a file read but not owned is
// not linked (D79-13, G79-11).
func linkEmailFiles(ctx context.Context, tx *records.Tx, email string, files []emailFile) error {
	linked := map[string]bool{}
	for _, f := range files {
		if !f.Owned || linked[f.Document] {
			continue
		}
		linked[f.Document] = true
		if _, err := tx.Create(ctx, "ContentDocumentLink", map[string]any{
			"ContentDocumentId": f.Document, "LinkedEntityId": email, "ShareType": "V", "Visibility": "AllUsers",
		}); err != nil {
			return err
		}
	}
	return nil
}
