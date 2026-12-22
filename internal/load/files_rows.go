package load

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bundle"
	"salescompel/internal/contract"
	"salescompel/internal/files"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
)

// lookupCell is a lookup column's cell, empty when the file lacks the column.
func (fl *fileLoad) lookupCell(cells []string, field string) string {
	i, ok := fl.special[field]
	if !ok {
		return ""
	}
	return strings.TrimSpace(cell(cells, i))
}

// target resolves a reference cell through the ID map. A polymorphic
// lookup may name any object the load created.
func (fl *fileLoad) target(ctx context.Context, b *rowBuilder, v string) (string, bool, error) {
	key, ok := mapKey(v)
	if !ok {
		return "", false, nil
	}
	target, _, found, err := b.ids.Lookup(ctx, b.tx, key)
	return target, found, err
}

// binary finds the row's binary: Attachments/<Id> or ContentVersion/<Id> in
// an export, files/<sha256> named by the row in a bundle. want is the hash
// the bundle names ("" for an export, which has none).
func (fl *fileLoad) binary(cells []string) (e bundle.Entry, want string, ok bool) {
	return SourceBinary(fl.l.in, fl.object, fl.header, cells)
}

// SourceBinary locates a file row's binary and its expected bundle hash.
func SourceBinary(in *bundle.Input, object string, header, cells []string) (e bundle.Entry, wantSHA string, ok bool) {
	key := ""
	if in.Kind == bundle.KindBundle {
		key = strings.TrimSpace(cell(cells, colIndex(header, fileShaColumn)))
		wantSHA = strings.ToLower(key)
	} else if source := strings.TrimSpace(cell(cells, colIndex(header, "Id"))); source != "" {
		key = map[string]string{"Attachment": "Attachments/", "ContentVersion": "ContentVersion/"}[object] + source
	}
	if key == "" {
		return e, "", false
	}
	e, ok = in.Binaries[key]
	return e, wantSHA, ok
}

// row loads one file row under a savepoint, so a failed row rolls back
// alone, its blob with it. An error is the chunk's, not the row's.
func (fl *fileLoad) row(ctx context.Context, tx pgx.Tx, ops *records.Tx, b *rowBuilder, r sourceRow) (Outcome, []warning, error) {
	s := fl.shape
	source := strings.TrimSpace(cell(r.cells, s.idCol))
	out := Outcome{Row: r.n, SourceID: source}
	end := func(kind, code string, fields ...string) (Outcome, []warning, error) {
		out.Kind, out.Code, out.Fields = kind, code, fields
		return out, nil, nil
	}
	if fl.l.delta.Rerun && !fl.delta.kept[r.n] {
		return end(kindUnchanged, "")
	}
	if s.idCol < 0 {
		return end(kindSkipped, codeIDColumnMissing)
	}
	if deleted := strings.ToLower(strings.TrimSpace(cell(r.cells, s.deletedCol))); deleted == "true" || deleted == "1" {
		return end(kindSkipped, codeSourceDeleted)
	}
	key, ok := mapKey(source)
	if !ok {
		return end(kindFailed, "MALFORMED_ID", "Id")
	}
	target, object, mapped, err := b.ids.Lookup(ctx, tx, key)
	if err != nil {
		return out, nil, err
	}
	out.Kind = kindLoaded
	var current map[string]any
	var st records.Stamps
	if mapped {
		if fl.delta == nil {
			return end(kindAlready, "")
		}
		if object != fl.object {
			return end(kindFailed, "INVALID_CROSS_REFERENCE_KEY", "Id")
		}
		current, st, err = fl.delta.current(ctx, b, target, &out)
		if err != nil {
			return out, nil, err
		}
	}
	update := out.Kind != kindLoaded
	cols := s.cols
	if update {
		cols = fl.delta.cols
	}
	data, warns, fault, err := b.buildCells(ctx, r.cells, cols, update)
	if err != nil {
		return out, nil, err
	}
	if fault != nil {
		return end(kindFailed, fault.Code, fault.Fields...)
	}
	// VersionData and the document and parent lookups are create-only.
	var newDoc, docTarget string
	switch {
	case !update && fl.object == "Attachment":
		parent, found, err := fl.target(ctx, b, fl.lookupCell(r.cells, "ParentId"))
		if err != nil {
			return out, nil, err
		}
		if !found {
			return end(kindSkipped, codeUnresolved, "ParentId")
		}
		data["ParentId"] = parent
	case !update && fl.object == "ContentDocumentLink":
		doc, found, err := fl.documentTarget(ctx, b, fl.lookupCell(r.cells, "ContentDocumentId"))
		if err != nil {
			return out, nil, err
		}
		if !found {
			return end(kindSkipped, codeUnresolved, "ContentDocumentId")
		}
		entity, found, err := fl.target(ctx, b, fl.lookupCell(r.cells, "LinkedEntityId"))
		if err != nil {
			return out, nil, err
		}
		if !found {
			// A link without its entity means nothing, so the row is skipped.
			return end(kindSkipped, codeUnresolved, "LinkedEntityId")
		}
		data["ContentDocumentId"], data["LinkedEntityId"] = doc, entity
		var existing string
		err = tx.QueryRow(ctx, "SELECT id FROM public.content_document_links WHERE tenant_id=$1 AND content_document_id=$2 AND linked_entity_id=$3 LIMIT 1",
			fl.l.run.Tenant, doc, entity).Scan(&existing)
		if err == nil {
			out.Kind = kindAlready
			return out, nil, b.ids.Bind(ctx, tx, key, s.object.Name, existing)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return out, nil, err
		}
	case !update && fl.object == "ContentVersion":
		if v := fl.lookupCell(r.cells, "FirstPublishLocationId"); v != "" {
			target, found, err := fl.target(ctx, b, v)
			if err != nil {
				return out, nil, err
			}
			if found {
				data["FirstPublishLocationId"] = target
			} else {
				warns = append(warns, warning{codeUnresolved, "FirstPublishLocationId"})
			}
		}
		if newDoc, docTarget, warns, err = fl.document(ctx, b, r.cells, data, warns); err != nil {
			return out, nil, err
		}
	}
	needBody := fl.object == "Attachment" || fl.object == "ContentVersion" && !update
	var entry bundle.Entry
	var hash string
	if needBody {
		entry, hash, ok = fl.binary(r.cells)
		if !ok && (fl.object != "ContentVersion" || strings.TrimSpace(cell(r.cells, fl.urlCol)) == "") {
			return end(kindFailed, codeFileMissing)
		}
		needBody = ok && (!update || current["Body"] != hash)
	}
	if out.Kind == kindRestored {
		if err := fl.l.decideRestore(ctx, b, st, &out); err != nil || out.Kind != kindRestored {
			return out, nil, err
		}
	}
	if out.Kind == kindUpdated {
		want, err := fl.delta.compareValues(ctx, b, r, current, data)
		if err != nil {
			return out, nil, err
		}
		if fl.object == "Attachment" {
			want["Body"] = hash
		}
		if err := fl.l.decideUpdate(ctx, b, st, current, want, &out); err != nil || out.Kind != kindUpdated {
			return out, nil, err
		}
	}
	var body *countingReader
	if needBody {
		rc, err := entry.Open()
		if err != nil {
			return end(kindFailed, codeFileCorrupt)
		}
		defer rc.Close()
		body = &countingReader{r: rc}
		field := "Body"
		if fl.object == "ContentVersion" {
			field = "VersionData"
		}
		data[field] = records.Blob{Reader: body, SHA256: hash}
	}
	if !mapped {
		id, reason, err := chooseID(ctx, tx, s.object, source)
		if err != nil {
			return out, nil, err
		}
		if reason != "" {
			warns = append(warns, warning{codeIDRemapped, reason})
		} else {
			data["Id"] = id
		}
	} else if !update {
		data["Id"] = target
	}
	if _, err = tx.Exec(ctx, "SAVEPOINT load_row"); err != nil {
		return out, nil, err
	}
	if update {
		if out.Kind == kindRestored {
			err = restoreTarget(ctx, ops, target)
		}
		if err == nil {
			err = ops.Update(ctx, s.object.Name, target, data)
		}
	} else {
		target, err = ops.Create(ctx, s.object.Name, data)
	}
	if err == nil && body != nil && body.n != entry.Size {
		err = files.ErrHashMismatch // the stream ended short of the entry's size
	}
	if err == nil {
		if newDoc != "" {
			err = b.ids.Put(ctx, tx, newDoc, "ContentDocument", docTarget)
		}
		if err == nil && !mapped {
			err = b.ids.Put(ctx, tx, key, s.object.Name, target)
		} else if err == nil && !update {
			err = b.markReinserted(ctx, target)
		}
		if err == nil {
			err = touchWritten(ctx, tx, b.ids, ops, target)
		}
		if err != nil {
			return out, nil, errors.Join(err, rollbackRow(ctx, tx))
		}
		if _, err = tx.Exec(ctx, "RELEASE SAVEPOINT load_row"); err != nil {
			return out, nil, err
		}
		return out, warns, nil
	}
	if re := rollbackRow(ctx, tx); re != nil {
		return out, nil, errors.Join(err, re)
	}
	if body != nil && (body.err != nil || errors.Is(err, files.ErrHashMismatch)) {
		return end(kindFailed, codeFileCorrupt)
	}
	var api *contract.APIError
	if errors.As(err, &api) && api.Status < 500 {
		return end(kindFailed, api.Code, api.Fields...)
	}
	return out, nil, err
}

// document sets the version's ContentDocumentId. A document the map knows
// takes the version as its next; otherwise this is the document's first
// version and it creates the document with the source ID when the ID rules
// allow, else with a new one. newDoc and docTarget are what the map gets
// once the row has loaded.
func (fl *fileLoad) document(ctx context.Context, b *rowBuilder, cells []string, data map[string]any, warns []warning) (newDoc, docTarget string, _ []warning, err error) {
	source := fl.lookupCell(cells, "ContentDocumentId")
	key, ok := mapKey(source)
	if !ok {
		return "", "", warns, nil // the record service makes a document
	}
	target, object, found, err := b.ids.Lookup(ctx, b.tx, key)
	if err != nil {
		return "", "", warns, err
	}
	if found && object == "ContentDocument" {
		data["ContentDocumentId"] = target
		return "", "", warns, nil
	}
	id, reason, err := chooseID(ctx, b.tx, fl.docObject, source)
	if err != nil {
		return "", "", warns, err
	}
	if reason != "" {
		if id, err = recordid.New("069"); err != nil {
			return "", "", warns, err
		}
		warns = append(warns, warning{codeIDRemapped, reason})
	}
	data["ContentDocumentId"] = id
	return key, id, warns, nil
}

// documentTarget resolves a document cell; the ID map must name a
// ContentDocument.
func (fl *fileLoad) documentTarget(ctx context.Context, b *rowBuilder, v string) (string, bool, error) {
	key, ok := mapKey(v)
	if !ok {
		return "", false, nil
	}
	target, object, found, err := b.ids.Lookup(ctx, b.tx, key)
	return target, found && object == "ContentDocument", err
}
