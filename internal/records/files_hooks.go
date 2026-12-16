package records

import (
	"context"
	"strconv"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/recordid"
)

// File record rules (Plan 45, spec "Files and notes"). An attachment stores
// its body. A version stores its body, creates its document when it names
// none (load mode: when the document it names doesn't exist yet, with that
// Id), numbers itself, becomes the document's latest version, and on a new
// document links it to the owner and the first publish location. The links
// are skipped in load mode, where they load as data; storage and the latest
// version are kept. Attachments and links leave with their parent through
// their Cascade polymorphic lookup (cascadeFrom, removeLooseChildren); a
// document's versions and links through their foreign keys.
func init() {
	registerHook("Attachment", Hook{Before: attachmentBefore, Load: LoadKeep})
	registerHook("ContentVersion", Hook{Before: versionBefore, After: versionAfter, Load: LoadSkip})
}

func attachmentBefore(ctx context.Context, db database, p Principal, op, _ string, _, extra map[string]any) error {
	body := blobFor(ctx, "Attachment")
	if body == nil {
		if op == "create" {
			return fieldProblem("REQUIRED_FIELD_MISSING", "Required fields are missing: [Body]", "Body")
		}
		return nil
	}
	b, err := storeBlob(ctx, db, p, "Body", body)
	if err != nil {
		return err
	}
	extra["body_length"], extra["blob_sha256"] = b.size, b.sha
	return nil
}

func versionBefore(ctx context.Context, db database, p Principal, op, _ string, data, extra map[string]any) error {
	body := blobFor(ctx, "ContentVersion")
	if op != "create" {
		if body != nil {
			return fieldProblem("INVALID_FIELD_FOR_INSERT_UPDATE", "Unable to create/update fields: VersionData. Please check the security settings of this field and verify that it is read/write for your profile or permission set.", "VersionData")
		}
		return nil
	}
	pathOnClient, _ := data["PathOnClient"].(string)
	url, _ := data["ContentUrl"].(string)
	fileType, extension := "LINK", ""
	switch {
	case body != nil:
		if pathOnClient == "" {
			return fieldProblem("REQUIRED_FIELD_MISSING", "Required fields are missing: [PathOnClient]", "PathOnClient")
		}
		b, err := storeBlob(ctx, db, p, "VersionData", body)
		if err != nil {
			return err
		}
		fileType, extension = fileKind(pathOnClient)
		extra["content_size"], extra["checksum"], extra["blob_sha256"] = b.size, b.md5, b.sha
	case url == "":
		return fieldProblem("REQUIRED_FIELD_MISSING", "Required fields are missing: [VersionData]", "VersionData")
	}
	extra["file_type"] = fileType
	if extension != "" {
		extra["file_extension"] = extension
	}
	if title, _ := data["Title"].(string); title == "" {
		title = titleFrom(pathOnClient)
		if title == "" {
			title = url
		}
		data["Title"] = title
	}
	owner, _ := data["OwnerId"].(string)
	if fpl, _ := data["FirstPublishLocationId"].(string); fpl == "" && owner != "" {
		data["FirstPublishLocationId"] = owner // reads back as the owner (observed)
	}
	number, err := versionDocument(ctx, db, p, data, extra)
	if err != nil {
		return err
	}
	extra["version_number"], extra["is_latest"] = strconv.Itoa(number), true
	return nil
}

// versionDocument makes sure the version's document exists, creating it
// when the version names none (or, in load mode, one not yet loaded), and
// returns the new version's number. The document row is locked so versions
// of one document number in turn.
func versionDocument(ctx context.Context, db database, p Principal, data, extra map[string]any) (int, error) {
	doc, _ := data["ContentDocumentId"].(string)
	if doc != "" {
		var n int
		err := db.QueryRow(ctx, "SELECT (SELECT count(*) FROM public.content_versions v WHERE v.tenant_id=d.tenant_id AND v.content_document_id=d.id)+1 FROM public.content_documents d WHERE d.tenant_id=$1 AND d.id=$2 FOR UPDATE", p.Tenant, doc).Scan(&n)
		if err == nil {
			return n, nil
		}
		if err != pgx.ErrNoRows {
			return 0, dbError(err)
		}
		if !p.Load {
			return 1, nil // the lookup check refuses the unknown document
		}
	}
	document := map[string]any{"Title": data["Title"], "OwnerId": data["OwnerId"]}
	if p.Load {
		for _, f := range []string{"CreatedDate", "CreatedById", "LastModifiedDate", "LastModifiedById"} {
			if v, ok := data[f]; ok {
				document[f] = v
			}
		}
	}
	columns := map[string]any{}
	for _, c := range []string{"file_type", "file_extension", "content_size"} {
		if v, ok := extra[c]; ok {
			columns[c] = v
		}
	}
	if doc == "" {
		var err error
		if doc, err = recordid.New("069"); err != nil {
			return 0, dbError(err)
		}
		data["ContentDocumentId"] = doc
	}
	if _, err := insertRecord(context.WithValue(ctx, systemWriteKey{}, true), db, p, maskSystemInsert, "ContentDocument", document, doc, columns); err != nil {
		return 0, err
	}
	return 1, nil
}

func versionAfter(ctx context.Context, db database, p Principal, op, id string, _, row map[string]any) error {
	if op != "create" {
		return nil
	}
	doc, _ := row["ContentDocumentId"].(string)
	if _, err := db.Exec(ctx, "UPDATE public.content_versions SET is_latest=false WHERE tenant_id=$1 AND content_document_id=$2 AND id<>$3 AND is_latest", p.Tenant, doc, id); err != nil {
		return dbError(err)
	}
	if _, err := db.Exec(ctx, `UPDATE public.content_documents d SET latest_published_version_id=v.id,title=v.title,file_type=v.file_type,file_extension=v.file_extension,content_size=v.content_size
 FROM public.content_versions v WHERE d.tenant_id=$1 AND d.id=v.content_document_id AND v.tenant_id=$1 AND v.id=$2`, p.Tenant, id); err != nil {
		return dbError(err)
	}
	if p.Load || row["VersionNumber"] != "1" {
		return nil // links load as data; a later version adds none
	}
	owner, _ := row["OwnerId"].(string)
	fpl, _ := row["FirstPublishLocationId"].(string)
	// The links are the system's: the version's own lookups were checked,
	// and the writer may not read a document given to another owner yet.
	ctx = context.WithValue(ctx, systemWriteKey{}, true)
	if owner != "" {
		if _, err := createWithMask(ctx, db, p, maskFileWrite, "ContentDocumentLink", map[string]any{"ContentDocumentId": doc, "LinkedEntityId": owner, "ShareType": "I", "Visibility": "AllUsers"}); err != nil {
			return err
		}
	}
	if fpl != "" && fpl != owner {
		if _, err := createWithMask(ctx, db, p, maskFileWrite, "ContentDocumentLink", map[string]any{"ContentDocumentId": doc, "LinkedEntityId": fpl, "ShareType": "I", "Visibility": "InternalUsers"}); err != nil {
			return err
		}
	}
	return nil
}

// systemWriteKey marks the writes a hook makes on the system's behalf, which
// skip validation rules and the writer's lookup access checks.
type systemWriteKey struct{}

func systemWrite(ctx context.Context) bool {
	v, _ := ctx.Value(systemWriteKey{}).(bool)
	return v
}
