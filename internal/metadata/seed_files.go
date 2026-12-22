package metadata

import (
	"slices"
	"strings"

	"salescompel/internal/fieldtype"
)

// Plan 45 file objects (spec "Files and notes"). Their tables come from the
// data-load migration. Body and VersionData are blobs in internal/files, not
// columns: BlobField describes them and internal/records stores them.

// IsFileObject reports whether name is Attachment, ContentDocument,
// ContentVersion or ContentDocumentLink. They take no object or field
// permissions; access follows their parent or linked records.
func IsFileObject(name string) bool {
	switch strings.ToLower(name) {
	case "attachment", "contentdocument", "contentversion", "contentdocumentlink":
		return true
	}
	return false
}

// BlobField is the describe-only blob field of Attachment (Body) and
// ContentVersion (VersionData): type base64, no column.
func BlobField(object string) (Field, bool) {
	var f Field
	switch strings.ToLower(object) {
	case "attachment":
		f = Field{Name: "Body", Label: "Body", Updateable: true}
	case "contentversion":
		f = Field{Name: "VersionData", Label: "Version Data"}
	default:
		return Field{}, false
	}
	f.Type, f.SoapType, f.Createable, f.Nillable = "base64", "xsd:base64Binary", true, true
	f.Length = 104857600
	f.ReferenceTo, f.PicklistValues = []string{}, []PicklistValue{}
	return f, true
}

// BlobURLPrefix is the path every candidate sObject URL starts with; a
// query returns a blob field as BlobURLPrefix + object + "/" + id + "/" +
// field, as Salesforce does (relative, so the caller adds its own host).
const BlobURLPrefix = "/services/data/v65.0/sobjects/"

// BlobQueryField is BlobField as a SOQL select item. It has no column of its
// own: the Column is the record Id, and the select expression turns it into
// the download URL.
func BlobQueryField(object string) (Field, bool) {
	f, ok := BlobField(object)
	f.Column, f.Updateable = "id", false
	return f, ok
}

// polymorphicFields are the lookups that can point at any record object.
// The value says whether a user is also a target. ReferenceTo is resolved
// against the catalog (resolvePolymorphic), so custom objects join it.
var polymorphicFields = map[string]bool{
	"Attachment.ParentId":                   false,
	"ProcessInstance.TargetObjectId":        false,
	"ProcessInstanceHistory.TargetObjectId": false,
	"ContentDocumentLink.LinkedEntityId":    true,
	"ContentVersion.FirstPublishLocationId": true,
}

// Polymorphic reports whether field of object can point at several objects.
func Polymorphic(object, field string) bool {
	_, ok := polymorphicFields[object+"."+field]
	return ok || NameTraversable(object, field)
}

// resolvePolymorphic includes tenant-defined record types in file, activity and note lookups.
func resolvePolymorphic(objects []Object) {
	var targets, what, parents []string
	for _, o := range objects {
		if ActivityTarget(o) {
			what = append(what, o.Name)
		}
		if NoteParent(o) {
			parents = append(parents, o.Name)
		}
		// A logged email may hold files (Plan 79, D79-13): EmailMessage is a
		// file target, EmailMessageRelation is not. A file linked to an email
		// is still not readable through the email (G79-12).
		if Recyclable(o) && !IsFileObject(o.Name) && o.Name != "EmailMessageRelation" && o.Name != "Note" && o.Name != "OpportunityHistory" && o.Prefix != "" {
			targets = append(targets, o.Name)
		}
	}
	for i := range objects {
		for j := range objects[i].Fields {
			f := &objects[i].Fields[j]
			if NameTraversable(objects[i].Name, f.Name) {
				switch f.Name {
				case "WhoId":
					f.ReferenceTo = slices.Clone(WhoTargets)
				case "WhatId":
					f.ReferenceTo = slices.Clone(what)
				case "ParentId":
					f.ReferenceTo = slices.Clone(parents)
				}
				continue
			}
			user, ok := polymorphicFields[objects[i].Name+"."+f.Name]
			if !ok {
				continue
			}
			f.ReferenceTo = slices.Clone(targets)
			if user {
				f.ReferenceTo = append(f.ReferenceTo, "User")
			}
		}
	}
}

// ReferenceTarget is the object an ID in reference field f names: its one
// target, or for a polymorphic field the target whose key prefix the ID
// starts with.
func (s Snapshot) ReferenceTarget(f Field, id string) (Object, bool) {
	if len(f.ReferenceTo) == 1 {
		o, err := s.Object(f.ReferenceTo[0])
		return o, err == nil
	}
	if len(id) < 3 {
		return Object{}, false
	}
	o, ok := s.ObjectByPrefix(id[:3])
	if !ok || !slices.ContainsFunc(f.ReferenceTo, func(r string) bool { return strings.EqualFold(r, o.Name) }) {
		return Object{}, false
	}
	return o, true
}

// FileObjects defines Attachment, ContentDocument, ContentVersion and
// ContentDocumentLink with the fields of the spec's Objects table.
func FileObjects() []Object {
	id := Field{Name: "Id", Column: "id", Options: Options{Kind: fieldtype.Id}}
	text := func(name, label, column string, length int, nillable, create, update bool) Field {
		f := setupField(name, label, column, fieldtype.Text, length, nillable, create)
		f.Updateable = update
		return f
	}
	readOnly := func(name, label, column string, length int) Field {
		return text(name, label, column, length, true, false, false)
	}
	size := func(name, label, column string) Field {
		f := setupField(name, label, column, fieldtype.Number, 0, true, false)
		f.Type, f.Digits = "int", 18
		return f
	}
	poly := func(name, label, column, child string, nillable, cascade bool) Field {
		behavior := ""
		if cascade {
			behavior = "Cascade"
		}
		f := setupLookup(name, label, column, "Account", "", child, behavior, nillable, true, false)
		f.RelationshipName = nil // polymorphic traversal is a gap: no join follows one target
		return f
	}
	choice := func(name, label, column string, values ...string) Field {
		f := setupField(name, label, column, fieldtype.Picklist, 40, true, true)
		f.PicklistValues, f.RestrictedPicklist = picklist(values...), true
		return f
	}
	name := text("Name", "File Name", "name", 255, false, true, true)
	name.NameField = true
	description := setupField("Description", "Description", "description", fieldtype.TextArea, 500, true, true)
	attachment := []Field{id,
		poly("ParentId", "Parent ID", "parent_id", "Attachments", false, true),
		name,
		setupField("IsPrivate", "Private", "is_private", fieldtype.Checkbox, 0, true, true),
		text("ContentType", "Content Type", "content_type", 120, true, true, true),
		size("BodyLength", "Body Length", "body_length"),
		OwnerField(),
		description,
	}
	title := text("Title", "Title", "title", 255, false, true, true)
	title.NameField = true
	document := []Field{id, title, OwnerField(),
		setupLookup("LatestPublishedVersionId", "Latest Published Version ID", "latest_published_version_id", "ContentVersion", "LatestPublishedVersion", "", "", true, false, false),
		readOnly("FileType", "File Type", "file_type", 20),
		readOnly("FileExtension", "File Extension", "file_extension", 20),
		size("ContentSize", "Size", "content_size"),
		readOnly("ParentId", "Library ID", "parent_id", 18), // stored only: libraries are a gap
	}
	versionTitle := text("Title", "Title", "title", 255, true, true, true) // defaulted from PathOnClient
	versionTitle.NameField = true
	contentURL := setupField("ContentUrl", "Content URL", "content_url", fieldtype.Url, 1300, true, true)
	contentURL.Updateable = false
	reason := text("ReasonForChange", "Reason For Change", "reason_for_change", 255, true, true, true)
	firstPublish := poly("FirstPublishLocationId", "First Publish Location ID", "first_publish_location_id", "", true, false)
	version := []Field{id,
		setupLookup("ContentDocumentId", "Content Document ID", "content_document_id", "ContentDocument", "ContentDocument", "ContentVersions", "Cascade", true, true, false),
		versionTitle,
		text("PathOnClient", "Path On Client", "path_on_client", 500, true, true, false),
		readOnly("FileType", "File Type", "file_type", 20),
		readOnly("FileExtension", "File Extension", "file_extension", 20),
		size("ContentSize", "Size", "content_size"),
		readOnly("Checksum", "Checksum", "checksum", 32),
		readOnly("VersionNumber", "Version Number", "version_number", 20),
		setupField("IsLatest", "Is Latest", "is_latest", fieldtype.Checkbox, 0, false, false),
		reason, contentURL, firstPublish, OwnerField(),
	}
	link := []Field{id,
		setupLookup("ContentDocumentId", "Content Document ID", "content_document_id", "ContentDocument", "ContentDocument", "ContentDocumentLinks", "Cascade", false, true, false),
		poly("LinkedEntityId", "Linked Entity ID", "linked_entity_id", "ContentDocumentLinks", false, true),
		choice("ShareType", "Share Type", "share_type", "V", "C", "I"),
		choice("Visibility", "Visibility", "visibility", "AllUsers", "InternalUsers", "SharedUsers"),
	}
	objects := []Object{
		{Name: "Attachment", Label: "Attachment", PluralLabel: "Attachments", Table: "attachments", Prefix: "00P", Fields: attachment},
		{Name: "ContentDocument", Label: "Content Document", PluralLabel: "Content Documents", Table: "content_documents", Prefix: "069", Fields: document},
		{Name: "ContentVersion", Label: "Content Version", PluralLabel: "Content Versions", Table: "content_versions", Prefix: "068", Fields: version},
		{Name: "ContentDocumentLink", Label: "Content Document Link", PluralLabel: "Content Document Links", Table: "content_document_links", Prefix: "06A", Fields: link},
	}
	for i := range objects {
		o := &objects[i]
		o.Schema, o.Standard, o.Queryable = "public", true, true
		o.Createable, o.Updateable, o.Deletable = o.Name != "ContentDocument", true, o.Name != "ContentVersion"
		for j, f := range o.Fields {
			if f.Name != "OwnerId" {
				o.Fields[j] = Complete(f)
			}
		}
	}
	return objects
}

// fileObjectFlags applies the describe flags Salesforce gives the file
// objects: a document is created only through its first version, and a
// version is deleted only with its document.
func fileObjectFlags(o *Object) {
	switch o.Name {
	case "ContentDocument":
		o.Createable = false
	case "ContentVersion":
		o.Deletable = false
	}
}
