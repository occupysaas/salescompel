package metadata_test

import (
	"context"
	"slices"
	"testing"

	. "salescompel/internal/metadata"
)

// Plan 45: the four file objects are seeded with Salesforce's key prefixes,
// over the tables of the data-load migration.
func TestFileObjectsSeeded(t *testing.T) {
	want := map[string][2]string{
		"Attachment":          {"00P", "attachments"},
		"ContentDocument":     {"069", "content_documents"},
		"ContentVersion":      {"068", "content_versions"},
		"ContentDocumentLink": {"06A", "content_document_links"},
	}
	snap := Snapshot{Objects: StandardObjects()}
	for name, w := range want {
		o, err := snap.Object(name)
		if err != nil {
			t.Fatal(name, err)
		}
		if o.Prefix != w[0] || o.Table != w[1] || o.Schema != "public" || !IsFileObject(name) {
			t.Errorf("%s: prefix %q table %s.%s", name, o.Prefix, o.Schema, o.Table)
		}
		if _, err := snap.Field(name, "IsDeleted"); err != nil {
			t.Errorf("%s has no audit fields", name)
		}
	}
	for _, f := range []string{"ParentId", "Name", "IsPrivate", "ContentType", "BodyLength", "OwnerId", "Description"} {
		if _, err := snap.Field("Attachment", f); err != nil {
			t.Error("Attachment", f, err)
		}
	}
	for _, f := range []string{"ContentDocumentId", "Title", "PathOnClient", "FileType", "FileExtension", "ContentSize", "Checksum",
		"VersionNumber", "IsLatest", "ReasonForChange", "ContentUrl", "FirstPublishLocationId", "OwnerId"} {
		if _, err := snap.Field("ContentVersion", f); err != nil {
			t.Error("ContentVersion", f, err)
		}
	}
	for _, f := range []string{"Title", "LatestPublishedVersionId", "FileType", "FileExtension", "ContentSize", "OwnerId", "ParentId"} {
		if _, err := snap.Field("ContentDocument", f); err != nil {
			t.Error("ContentDocument", f, err)
		}
	}
	share, err := snap.Field("ContentDocumentLink", "ShareType")
	if err != nil || share.Type != "picklist" || len(share.PicklistValues) != 3 {
		t.Errorf("ShareType %+v %v", share, err)
	}
	// Body and VersionData are blobs: described as base64, never a column.
	for object, name := range map[string]string{"Attachment": "Body", "ContentVersion": "VersionData"} {
		f, ok := BlobField(object)
		if !ok || f.Name != name || f.Type != "base64" || f.SoapType != "xsd:base64Binary" || f.Column != "" {
			t.Errorf("%s blob field %+v", object, f)
		}
		if _, err := snap.Field(object, name); err == nil {
			t.Errorf("%s.%s is a catalog column", object, name)
		}
	}
	// File lookups accept Task and Event alongside existing record targets.
	parent, _ := snap.Field("Attachment", "ParentId")
	linked, _ := snap.Field("ContentDocumentLink", "LinkedEntityId")
	publish, _ := snap.Field("ContentVersion", "FirstPublishLocationId")
	for _, f := range []Field{parent, linked, publish} {
		if slices.Contains(f.ReferenceTo, "Note") {
			t.Errorf("%s includes Note as a file target", f.Name)
		}
	}
	for _, target := range []string{"Account", "Contact", "Opportunity", "Lead", "Campaign", "Quote", "Product2", "Task", "Event"} {
		if !slices.Contains(parent.ReferenceTo, target) || !slices.Contains(linked.ReferenceTo, target) || !slices.Contains(publish.ReferenceTo, target) {
			t.Errorf("%s missing from %v / %v / %v", target, parent.ReferenceTo, linked.ReferenceTo, publish.ReferenceTo)
		}
	}
	if !slices.Contains(linked.ReferenceTo, "User") || slices.Contains(parent.ReferenceTo, "User") || slices.Contains(parent.ReferenceTo, "Attachment") {
		t.Errorf("targets: parent %v, linked %v", parent.ReferenceTo, linked.ReferenceTo)
	}
	if parent.Options.DeleteBehavior != "Cascade" || linked.Options.DeleteBehavior != "Cascade" {
		t.Error("polymorphic parents must cascade")
	}
	if rels := snap.ChildRelationships("Account"); !slices.ContainsFunc(rels, func(r ChildRelationship) bool { return r.RelationshipName == "Attachments" }) {
		t.Error("Account has no Attachments relationship", rels)
	}
	// A target resolves from the ID's key prefix.
	if o, ok := snap.ReferenceTarget(parent, "003000000000001AAA"); !ok || o.Name != "Contact" {
		t.Error("contact parent", o.Name, ok)
	}
	if _, ok := snap.ReferenceTarget(parent, "005000000000001AAA"); ok {
		t.Error("a user is not an attachment parent")
	}
}

// Custom objects join the polymorphic targets when the catalog is loaded.
func TestFileParentsIncludeCustomObjects(t *testing.T) {
	p := catalogPool(t)
	ctx := context.Background()
	seed(t, p, "files")
	if _, err := CreateObject(ctx, p, "files", ObjectInput{Name: "Project__c", Label: "Project", PluralLabel: "Projects"}); err != nil {
		t.Fatal(err)
	}
	tx, err := p.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	snap, err := Load(ctx, tx, "files")
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range [][2]string{{"Attachment", "ParentId"}, {"ContentDocumentLink", "LinkedEntityId"}} {
		f, err := snap.Field(ref[0], ref[1])
		if err != nil || !slices.Contains(f.ReferenceTo, "Project__c") || !slices.Contains(f.ReferenceTo, "Account") {
			t.Errorf("%s.%s: %v %v", ref[0], ref[1], f.ReferenceTo, err)
		}
	}
	doc, _ := snap.Object("ContentDocument")
	version, _ := snap.Object("ContentVersion")
	if doc.Createable || !doc.Deletable || version.Deletable || !version.Createable {
		t.Errorf("flags: document c=%v d=%v, version c=%v d=%v", doc.Createable, doc.Deletable, version.Createable, version.Deletable)
	}
}
