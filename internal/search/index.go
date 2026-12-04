// Package search maintains and queries the tenant-scoped search index.
package search

import (
	"context"
	"salescompel/internal/metadata"
	"salescompel/internal/searchindex"
)

type FieldClass = searchindex.FieldClass

const (
	ClassName  = searchindex.ClassName
	ClassEmail = searchindex.ClassEmail
	ClassPhone = searchindex.ClassPhone
	ClassOther = searchindex.ClassOther
)

type DB = searchindex.DB

func Classify(o metadata.Object, f metadata.Field) (FieldClass, bool) {
	class := metadata.SearchIndexField(o, f).Class
	return class, class != ""
}
func Document(class FieldClass, value string) string { return searchindex.Document(class, value) }
func SyncRecord(ctx context.Context, db DB, tenant string, o metadata.Object, id string) error {
	if !o.Searchable {
		return nil
	}
	return searchindex.SyncRecord(ctx, db, tenant, metadata.SearchIndexObject(o), id)
}
func Remove(ctx context.Context, db DB, tenant string, ids []string) error {
	return searchindex.Remove(ctx, db, tenant, ids)
}
func IndexField(ctx context.Context, db DB, tenant string, o metadata.Object, f metadata.Field) error {
	if !o.Searchable {
		return nil
	}
	return searchindex.IndexField(ctx, db, tenant, metadata.SearchIndexObject(o), metadata.SearchIndexField(o, f))
}
func DropField(ctx context.Context, db DB, tenant, objectID, fieldID string) error {
	return searchindex.DropField(ctx, db, tenant, objectID, fieldID)
}
