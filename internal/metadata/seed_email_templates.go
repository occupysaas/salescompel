package metadata

import "salescompel/internal/fieldtype"

// Template types and UI types of EmailTemplate (Plan 79, S1 and S3); the
// sc_setup.email_templates CHECKs hold the same lists.
var (
	EmailTemplateTypes   = []string{"text", "html", "custom", "visualforce"}
	EmailTemplateUiTypes = []string{"Aloha", "SFX", "SFX_Sample"}
)

// emailTemplateObject is the read-only EmailTemplate setup object (Plan 79,
// D79-07). Templates are written only by Metadata API deploys. FolderId is
// the folder row's 00l ID, or the Organization ID for unfiled$public
// (D79-09); there is no Folder object, so it is text, not a lookup. The
// content, email_folder_id, letterhead and has_attachments columns are
// storage only and have no field.
func emailTemplateObject() Object {
	name := setupField("Name", "Name", "name", fieldtype.Text, 80, false, false)
	name.NameField = true
	encoding := setupField("Encoding", "Encoding", "encoding", fieldtype.Picklist, 40, true, false)
	encoding.PicklistValues = picklist(EmailEncodingKeys...)
	return Object{Name: "EmailTemplate", Label: "Email Template", PluralLabel: "Email Templates", Table: "email_templates", Prefix: "00X", Fields: []Field{
		{Name: "Id", Column: "id", Options: Options{Kind: fieldtype.Id}}, name,
		setupField("DeveloperName", "Developer Name", "developer_name", fieldtype.Text, 80, false, false),
		setupField("FolderId", "Folder ID", "folder_id", fieldtype.Text, 18, false, false),
		setupField("FolderName", "Folder Name", "folder_name", fieldtype.Text, 256, false, false),
		setupPicklist("TemplateType", "Template Type", "template_type", EmailTemplateTypes, false),
		setupPicklist("UiType", "UI Type", "ui_type", EmailTemplateUiTypes, false),
		setupField("IsActive", "Active", "is_active", fieldtype.Checkbox, 0, false, false),
		setupField("Subject", "Subject", "subject", fieldtype.Text, 1000, true, false),
		setupField("Body", "Body", "body", fieldtype.LongTextArea, 384000, true, false),
		setupField("HtmlValue", "HTML Value", "html_value", fieldtype.LongTextArea, 384000, true, false),
		setupField("Markup", "Markup", "markup", fieldtype.LongTextArea, 1048576, true, false),
		encoding,
		setupField("Description", "Description", "description", fieldtype.TextArea, 4000, true, false),
		setupField("RelatedEntityType", "Related Entity Type", "related_entity_type", fieldtype.Text, 255, true, false),
		setupField("ApiVersion", "API Version", "api_version", fieldtype.Number, 0, true, false),
		setupLookup("CreatedById", "Created By ID", "created_by", "User", "CreatedBy", "", "Restrict", false, false, false),
		setupField("CreatedDate", "Created Date", "created_at", fieldtype.DateTime, 0, false, false),
		setupLookup("LastModifiedById", "Last Modified By ID", "modified_by", "User", "LastModifiedBy", "", "Restrict", false, false, false),
		setupField("LastModifiedDate", "Last Modified Date", "modified_at", fieldtype.DateTime, 0, false, false),
	}}
}
