package metadata

import (
	"slices"
	"testing"
)

type emailFieldWant struct {
	name, typ                     string
	length                        int
	nillable, createable, updates bool
}

func checkEmailFields(t *testing.T, s Snapshot, object string, want []emailFieldWant) {
	t.Helper()
	o, err := s.Object(object)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range o.Fields {
		got = append(got, f.Name)
	}
	var names []string
	for _, w := range want {
		names = append(names, w.name)
	}
	names = append(names, "CreatedDate", "CreatedById", "LastModifiedDate", "LastModifiedById", "SystemModstamp")
	if !slices.Equal(got, names) {
		t.Errorf("%s fields\n got %v\nwant %v", object, got, names)
	}
	for _, w := range want {
		f, err := s.Field(object, w.name)
		if err != nil {
			t.Error(err)
			continue
		}
		if f.Type != w.typ || f.Length != w.length || f.Nillable != w.nillable || f.Createable != w.createable || f.Updateable != w.updates {
			t.Errorf("%s.%s = %s(%d) nillable %t createable %t updateable %t, want %+v", object, w.name, f.Type, f.Length, f.Nillable, f.Createable, f.Updateable, w)
		}
	}
}

// D52-18 and the spec's "Catalog" list.
func TestEmailMessageDescribe(t *testing.T) {
	s := Snapshot{Objects: StandardObjects()}
	o, err := s.Object("EmailMessage")
	if err != nil || o.Prefix != "02s" || o.Table != "email_messages" || o.Schema != "public" || !o.Standard || o.Searchable {
		t.Fatalf("%+v %v", o, err)
	}
	checkEmailFields(t, s, "EmailMessage", []emailFieldWant{
		{"Id", "id", 0, false, false, false},
		{"IsDeleted", "boolean", 0, false, false, false},
		{"ActivityId", "reference", 18, true, true, true},
		{"TextBody", "textarea", 131072, true, true, true},
		{"HtmlBody", "textarea", 131072, true, true, true},
		{"Headers", "textarea", 32000, true, true, true},
		{"Subject", "string", 3000, true, true, true},
		{"Name", "string", 3000, true, false, false},
		{"FromName", "string", 1000, true, true, true},
		{"FromAddress", "email", 1000, true, true, true},
		{"ValidatedFromAddress", "picklist", 255, true, true, true},
		{"ToAddress", "string", 4000, true, true, true},
		{"CcAddress", "string", 4000, true, true, true},
		{"BccAddress", "string", 4000, true, true, true},
		{"Incoming", "boolean", 0, false, true, true},
		{"HasAttachment", "boolean", 0, false, false, false},
		{"Status", "picklist", 40, false, true, true},
		{"MessageDate", "datetime", 0, true, true, true},
		{"ReplyToEmailMessageId", "reference", 18, true, true, true},
		{"IsExternallyVisible", "boolean", 0, false, true, true},
		{"MessageIdentifier", "string", 765, true, true, true},
		{"ThreadIdentifier", "string", 765, true, true, true},
		{"ClientThreadIdentifier", "string", 765, true, true, true},
		{"IsClientManaged", "boolean", 0, false, true, true},
		{"RelatedToId", "reference", 18, true, true, true},
		{"IsTracked", "boolean", 0, false, true, true},
		{"IsOpened", "boolean", 0, false, true, true},
		{"FirstOpenedDate", "datetime", 0, true, true, true},
		{"LastOpenedDate", "datetime", 0, true, true, true},
		{"IsBounced", "boolean", 0, false, true, true},
	})
	name, _ := s.Field("EmailMessage", "Name")
	subject, _ := s.Field("EmailMessage", "Subject")
	if !name.NameField || subject.NameField || !name.Options.Generated {
		t.Errorf("Name %+v Subject %+v", name, subject)
	}
	status, _ := s.Field("EmailMessage", "Status")
	var values, labels []string
	for _, v := range status.PicklistValues {
		values, labels = append(values, v.Value), append(labels, v.Label)
		if !v.Active || v.DefaultValue != (v.Value == "5") {
			t.Errorf("Status value %+v", v)
		}
	}
	if !slices.Equal(values, []string{"0", "1", "2", "3", "4", "5"}) || !slices.Equal(labels, []string{"New", "Read", "Replied", "Sent", "Forwarded", "Draft"}) || status.DefaultValue != "5" {
		t.Errorf("Status %v %v default %v", values, labels, status.DefaultValue)
	}
	validated, _ := s.Field("EmailMessage", "ValidatedFromAddress")
	if validated.RestrictedPicklist {
		t.Error("ValidatedFromAddress is restricted")
	}
	for _, ref := range []struct {
		field, relationship, behavior string
		targets                       []string
	}{
		{"ActivityId", "Activity", "SetNull", []string{"Task"}},
		{"ReplyToEmailMessageId", "ReplyToEmailMessage", "SetNull", []string{"EmailMessage"}},
		{"RelatedToId", "RelatedTo", "Cascade", []string{"Account", "Campaign", "Opportunity", "Product2"}},
	} {
		f, _ := s.Field("EmailMessage", ref.field)
		if !slices.Equal(f.ReferenceTo, ref.targets) || f.RelationshipName == nil || *f.RelationshipName != ref.relationship || f.Options.DeleteBehavior != ref.behavior || f.CascadeDelete != (ref.behavior == "Cascade") {
			t.Errorf("EmailMessage.%s = %v %v %q", ref.field, f.ReferenceTo, f.RelationshipName, f.Options.DeleteBehavior)
		}
	}
	if !NameTraversable("EmailMessage", "RelatedToId") || !Polymorphic("EmailMessage", "RelatedToId") {
		t.Error("RelatedToId is not polymorphic")
	}
	for _, parent := range []string{"Account", "Campaign", "Opportunity", "Product2"} {
		_, link, err := s.ChildRelationship(parent, "Emails")
		if err != nil || link.Name != "RelatedToId" || !link.CascadeDelete {
			t.Errorf("%s.Emails = %s (%v)", parent, link.Name, err)
		}
	}
	// The Task link is EmailMessage.ActivityId; Task names no child relationship for it.
	for _, rel := range s.ChildRelationships("Task") {
		if rel.ChildSObject == "EmailMessage" {
			t.Errorf("Task child relationship %+v", rel)
		}
	}
	var children []string
	for _, rel := range s.ChildRelationships("EmailMessage") {
		children = append(children, rel.RelationshipName+" "+rel.ChildSObject+"."+rel.Field)
	}
	// Files on a logged email (Plan 79, D79-13) and approval history (Plan 75).
	if !slices.Equal(children, []string{"EmailMessageRelations EmailMessageRelation.EmailMessageId", "Attachments Attachment.ParentId", "ContentDocumentLinks ContentDocumentLink.LinkedEntityId", "ProcessInstances ProcessInstance.TargetObjectId", "ProcessSteps ProcessInstanceHistory.TargetObjectId"}) {
		t.Errorf("EmailMessage child relationships %v", children)
	}
}

func TestEmailMessageRelationDescribe(t *testing.T) {
	s := Snapshot{Objects: StandardObjects()}
	o, err := s.Object("EmailMessageRelation")
	if err != nil || o.Prefix != "0CZ" || o.Table != "email_message_relations" || o.Schema != "public" || o.Searchable {
		t.Fatalf("%+v %v", o, err)
	}
	checkEmailFields(t, s, "EmailMessageRelation", []emailFieldWant{
		{"Id", "id", 0, false, false, false},
		{"IsDeleted", "boolean", 0, false, false, false},
		{"EmailMessageId", "reference", 18, false, true, false},
		{"RelationId", "reference", 18, true, true, true},
		{"RelationType", "picklist", 40, false, true, true},
		{"RelationAddress", "string", 4000, true, true, true},
		{"RelationObjectType", "string", 40, true, false, false},
	})
	message, _ := s.Field("EmailMessageRelation", "EmailMessageId")
	if !slices.Equal(message.ReferenceTo, []string{"EmailMessage"}) || !message.CascadeDelete || *message.RelationshipName != "EmailMessage" {
		t.Errorf("EmailMessageId %+v", message)
	}
	relation, _ := s.Field("EmailMessageRelation", "RelationId")
	if !slices.Equal(relation.ReferenceTo, []string{"Contact", "Lead", "User"}) || relation.Options.DeleteBehavior != "SetNull" || *relation.RelationshipName != "Relation" || !NameTraversable("EmailMessageRelation", "RelationId") {
		t.Errorf("RelationId %+v", relation)
	}
	for _, parent := range []string{"Contact", "Lead", "User"} {
		for _, rel := range s.ChildRelationships(parent) {
			if rel.ChildSObject == "EmailMessageRelation" && rel.Field == "RelationId" {
				t.Errorf("%s child relationship %+v", parent, rel)
			}
		}
	}
	kind, _ := s.Field("EmailMessageRelation", "RelationType")
	var values []string
	for _, v := range kind.PicklistValues {
		values = append(values, v.Value)
	}
	if !kind.RestrictedPicklist || !slices.Equal(values, []string{"ToAddress", "CcAddress", "BccAddress", "FromAddress", "OtherAddress"}) {
		t.Errorf("RelationType %v restricted %t", values, kind.RestrictedPicklist)
	}
}

// Email objects are neither activity What targets nor note parents. A logged
// email may hold files (Plan 79, D79-13): EmailMessage is a file target,
// EmailMessageRelation never is.
func TestEmailObjectsOutsideOtherLookups(t *testing.T) {
	s := Snapshot{Objects: StandardObjects()}
	for _, lookup := range [][2]string{{"Task", "WhatId"}, {"Note", "ParentId"}} {
		f, err := s.Field(lookup[0], lookup[1])
		if err != nil || slices.Contains(f.ReferenceTo, "EmailMessage") || slices.Contains(f.ReferenceTo, "EmailMessageRelation") {
			t.Errorf("%s.%s = %v (%v)", lookup[0], lookup[1], f.ReferenceTo, err)
		}
	}
	for _, lookup := range [][2]string{{"Attachment", "ParentId"}, {"ContentDocumentLink", "LinkedEntityId"}, {"ContentVersion", "FirstPublishLocationId"}} {
		f, err := s.Field(lookup[0], lookup[1])
		if err != nil || !slices.Contains(f.ReferenceTo, "EmailMessage") || slices.Contains(f.ReferenceTo, "EmailMessageRelation") {
			t.Errorf("%s.%s = %v (%v)", lookup[0], lookup[1], f.ReferenceTo, err)
		}
	}
	for _, name := range []string{"EmailMessage", "EmailMessageRelation"} {
		if SalesforcePrefixes[name] == "" {
			t.Errorf("%s has no pinned prefix", name)
		}
	}
	perms, _ := s.Field("PermissionSet", "PermissionsEmailSingle")
	profile, _ := s.Field("Profile", "PermissionsEmailSingle")
	if perms.Label != "Send Email" || !perms.Updateable || profile.Label != "Send Email" || profile.Updateable {
		t.Errorf("PermissionsEmailSingle %+v %+v", perms, profile)
	}
}
