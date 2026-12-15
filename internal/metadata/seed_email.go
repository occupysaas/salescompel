package metadata

import (
	"strings"

	"salescompel/internal/fieldtype"
)

// EmailRelatedTargets are the objects EmailMessage.RelatedToId accepts: the
// observed targets that exist in the catalog (Plan 52 spec, "Catalog").
var EmailRelatedTargets = []string{"Account", "Campaign", "Opportunity", "Product2"}

// EmailRelationTargets are the records an EmailMessageRelation can name (D52-18).
var EmailRelationTargets = []string{"Contact", "Lead", "User"}

// IsEmailObject reports whether name is EmailMessage or EmailMessageRelation.
func IsEmailObject(name string) bool {
	return strings.EqualFold(name, "EmailMessage") || strings.EqualFold(name, "EmailMessageRelation")
}

// emailPolymorphic reports whether field of object is one of the email
// objects' polymorphic lookups, which expose a Name relationship.
func emailPolymorphic(object, field string) bool {
	return strings.EqualFold(object, "EmailMessage") && strings.EqualFold(field, "RelatedToId") ||
		strings.EqualFold(object, "EmailMessageRelation") && strings.EqualFold(field, "RelationId")
}

// emailUnnamedLink reports whether the reference names no child relationship
// on its target: EmailMessage's Task and reply links, and a relation's person.
func emailUnnamedLink(object, field string) bool {
	return strings.EqualFold(object, "EmailMessage") && (field == "ActivityId" || field == "ReplyToEmailMessageId") ||
		strings.EqualFold(object, "EmailMessageRelation") && field == "RelationId"
}

// EmailObjects defines EmailMessage and EmailMessageRelation (Plan 52,
// D52-18). Fields whose targets don't exist are omitted (G52-07).
func EmailObjects() []Object {
	id := Field{Name: "Id", Column: "id", Options: Options{Kind: fieldtype.Id}}
	text := func(name, label, column string, k fieldtype.Kind, length int) Field {
		return setupField(name, label, column, k, length, true, true)
	}
	flag := func(name, label, column string, edit bool) Field {
		return setupField(name, label, column, fieldtype.Checkbox, 0, false, edit)
	}
	name := setupField("Name", "Email Message Name", "name", fieldtype.Text, 3000, true, false)
	name.NameField, name.Options.Generated = true, true
	validated := text("ValidatedFromAddress", "Validated From Address", "validated_from_address", fieldtype.Picklist, 255)
	validated.PicklistValues = []PicklistValue{}
	status := activityChoice("Status", "Status", "status", 40, true, true, "5", "0", "1", "2", "3", "4", "5")
	for i, label := range []string{"New", "Read", "Replied", "Sent", "Forwarded", "Draft"} {
		status.PicklistValues[i].Label = label
	}
	related := setupLookup("RelatedToId", "Related To ID", "related_to_id", "Account", "RelatedTo", "Emails", "Cascade", true, true, true)
	related.ReferenceTo = append([]string{}, EmailRelatedTargets...)
	message := []Field{id,
		setupLookup("ActivityId", "Activity ID", "activity_id", "Task", "Activity", "", "SetNull", true, true, true),
		text("TextBody", "Text Body", "text_body", fieldtype.LongTextArea, 131072),
		text("HtmlBody", "HTML Body", "html_body", fieldtype.LongTextArea, 131072),
		text("Headers", "Headers", "headers", fieldtype.LongTextArea, 32000),
		text("Subject", "Subject", "subject", fieldtype.Text, 3000),
		name,
		text("FromName", "From Name", "from_name", fieldtype.Text, 1000),
		text("FromAddress", "From Address", "from_address", fieldtype.Email, 1000),
		validated,
		text("ToAddress", "To Address", "to_address", fieldtype.Text, 4000),
		text("CcAddress", "CC Address", "cc_address", fieldtype.Text, 4000),
		text("BccAddress", "BCC Address", "bcc_address", fieldtype.Text, 4000),
		flag("Incoming", "Is Incoming", "incoming", true),
		flag("HasAttachment", "Has Attachment", "has_attachment", false),
		status,
		text("MessageDate", "Message Date", "message_date", fieldtype.DateTime, 0),
		setupLookup("ReplyToEmailMessageId", "Email Message ID", "reply_to_email_message_id", "EmailMessage", "ReplyToEmailMessage", "", "SetNull", true, true, true),
		flag("IsExternallyVisible", "Is Externally Visible", "is_externally_visible", true),
		text("MessageIdentifier", "Message ID", "message_identifier", fieldtype.Text, 765),
		text("ThreadIdentifier", "Thread ID", "thread_identifier", fieldtype.Text, 765),
		text("ClientThreadIdentifier", "Client Thread ID", "client_thread_identifier", fieldtype.Text, 765),
		flag("IsClientManaged", "Is Client Managed", "is_client_managed", true),
		related,
		flag("IsTracked", "Is Tracked", "is_tracked", true),
		flag("IsOpened", "Is Opened", "is_opened", true),
		text("FirstOpenedDate", "First Opened", "first_opened_date", fieldtype.DateTime, 0),
		text("LastOpenedDate", "Last Opened", "last_opened_date", fieldtype.DateTime, 0),
		flag("IsBounced", "Is Bounced", "is_bounced", true),
	}
	relationType := setupPicklist("RelationType", "Relation Type", "relation_type", []string{"ToAddress", "CcAddress", "BccAddress", "FromAddress", "OtherAddress"}, true)
	person := setupLookup("RelationId", "Relation ID", "relation_id", "Contact", "Relation", "", "SetNull", true, true, true)
	person.ReferenceTo = append([]string{}, EmailRelationTargets...)
	relation := []Field{id,
		setupLookup("EmailMessageId", "Email Message ID", "email_message_id", "EmailMessage", "EmailMessage", "EmailMessageRelations", "Cascade", false, true, false),
		person,
		relationType,
		text("RelationAddress", "Relation Address", "relation_address", fieldtype.Text, 4000),
		setupField("RelationObjectType", "Relation Object Type", "relation_object_type", fieldtype.Text, 40, true, false),
	}
	objects := []Object{
		{Name: "EmailMessage", Label: "Email Message", PluralLabel: "Email Messages", Table: "email_messages", Prefix: "02s", Fields: message},
		{Name: "EmailMessageRelation", Label: "Email Message Relation", PluralLabel: "Email Message Relations", Table: "email_message_relations", Prefix: "0CZ", Fields: relation},
	}
	for i := range objects {
		o := &objects[i]
		o.Schema, o.Standard = "public", true
		o.Queryable, o.Createable, o.Updateable, o.Deletable = true, true, true, true
		for j := range o.Fields {
			o.Fields[j] = Complete(o.Fields[j])
		}
	}
	return objects
}
