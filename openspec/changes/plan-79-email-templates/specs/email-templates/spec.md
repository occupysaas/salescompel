# Spec: email-templates

## ADDED Requirements

### Requirement: Store email templates and folders through the Metadata API

`EmailTemplate` and `EmailFolder` SHALL deploy, retrieve, list and delete through the Metadata API.

- **Files.** An `email/<Folder>/<Name>.email` content file and its `-meta.xml` SHALL be one component named `<Folder>/<Name>`, paired as the dry run pairs code files. Half a pair SHALL fail as a component.
- **package.xml.** Folder members listed under `EmailTemplate` or under `EmailFolder` SHALL deploy and retrieve the folder.
- **Folder file.** The folder's meta file SHALL be accepted as `email/<Folder>-meta.xml` or `email/<Folder>.emailFolder-meta.xml`, and a retrieve SHALL return it under the deployed name. A nested folder path SHALL fail as a component.
- **Names.** `DeveloperName` SHALL be unique in the tenant; a template whose name another folder already uses SHALL fail as a component.
- **Folders.** A template whose folder is neither stored nor deployed with it SHALL fail. A destructive change SHALL remove templates before folders, and SHALL NOT delete a folder that still holds templates.
- **Retrieve.** A retrieve SHALL return both files byte for byte. `*` SHALL select no `EmailTemplate`.
- **What is sent.** Visualforce and Lightning templates SHALL be stored and SHALL deploy with a `Warning` saying they are not sent. A letterhead or template attachments SHALL also add a `Warning`.
- **Rows stored before this change.** An `EmailTemplate` row with no template row SHALL be skipped by list and retrieve, and SHALL be replaced by a redeploy.

#### Scenario: round trip

- **WHEN** a folder with a text, an HTML, a Visualforce and a Lightning template is deployed with a package.xml shaped as the `sf` client writes it, and then retrieved by name
- **THEN** every `-meta.xml` and content file is byte-identical to the deployed one.

#### Scenario: upgrade from the earlier stored shape

- **WHEN** a tenant holding an `EmailTemplate` row stored before this change (HTML content stored under `F/T`) is upgraded and the same templates are deployed
- **THEN** its templates, folders, list and retrieve results equal those of a new tenant that deployed them.

### Requirement: One read rule for templates on every path

`EmailTemplate` SHALL be read-only on every API path.

- Every API-enabled user SHALL read templates in folders whose access type is `Public` or `PublicInternal`, and in `unfiled$public`.
- Templates in a `Shared` or `Hidden` folder SHALL be read only by users with View All Data or Modify All Data.
- An unfiled template's `FolderId` SHALL be the tenant's Organization ID, and its `FolderName` `unfiled$public`.
- The same rule SHALL hold for SOQL, REST by ID, Composite, Collections, Bulk query and `emailSimple`.

#### Scenario: a template in a Shared folder

- **WHEN** a standard user queries, retrieves or sends a template in a `Shared` or `Hidden` folder
- **THEN** each path answers as for a missing template: no row, not found, or `INVALID_INPUT` "email template id not found: <id>".

### Requirement: Merge as the sender

A template's subject, text part and HTML part SHALL merge `{!Object.Field}` and `{!Object.Field, default}` in one pass.

- **Records.** The object part SHALL select the recipient, the related record, one parent of the recipient or else of the related record through a lookup, or the sender (`User`). Any other object, `Organization` included, SHALL merge blank.
- **Access.** Every value SHALL be read with the sender's field-level security and sharing. A hidden field SHALL merge blank so its default applies. A recipient or related record the sender can't read SHALL refuse the send with `INVALID_CROSS_REFERENCE_KEY` "invalid cross reference id". A hidden parent SHALL merge blank.
- **Parts.** Values SHALL be HTML-escaped in the HTML part. The text part SHALL be merged from the unescaped source with unescaped values. Line breaks SHALL be removed from the subject, and the merged subject SHALL be cut to 230 characters. `CreatedDate` and `LastModifiedDate` SHALL merge as the date only. An html or custom template's `textOnly` SHALL be its text source.
- **No second pass.** A merged value SHALL never be merged again.
- **Lightning syntax.** `{{{…}}}` text SHALL NOT be merged.

#### Scenario: a field hidden by field-level security

- **WHEN** a user whose field-level security hides `Contact.Phone` sends a template containing `{!Contact.Phone, none}` to a Contact
- **THEN** the email says `none`.

#### Scenario: a recipient the sender can't see

- **WHEN** a user sends a template with a `recipientId` they can't read
- **THEN** the input fails with `INVALID_CROSS_REFERENCE_KEY` "invalid cross reference id", as for a missing ID, and nothing is sent.

#### Scenario: a value that looks like a merge field

- **WHEN** a recipient's first name is `{!User.Email}`
- **THEN** the email contains `{!User.Email}` as written.

#### Scenario: text and HTML parts

- **WHEN** an HTML template merges a name `Tom & <Jerry>`
- **THEN** the HTML part holds it escaped and the text part holds `Tom & <Jerry>`.

### Requirement: Send templates and attachments through emailSimple

With `emailTemplateId`, `emailSimple` SHALL require `recipientId` and SHALL ignore `emailSubject`, `emailBody` and `sendRichBody`. The recipient's email, read as the sender, SHALL join the To addresses once; a hidden or blank email SHALL add nothing. Visualforce and Lightning templates SHALL be refused.

- **Attachment IDs.** `attachmentId` and `attachmentIdCollection` SHALL accept ContentVersion IDs the sender can read. Any other ID SHALL fail with `INVALID_CROSS_REFERENCE_KEY` "invalid cross reference id".
- **Limits.** At most 10 files and 25 MiB per input.
- **Logged email.** It SHALL have `HasAttachment` true when files were attached. It SHALL link through `ContentDocumentLink` each attached file whose document the sender owns. A file the sender reads but doesn't own SHALL be sent and named in the Task, not linked.
- **File access.** A file linked to a logged email SHALL stay readable only by its owner and View All Data users; reading the email SHALL NOT grant it.

#### Scenario: the recipient is addressed

- **WHEN** a sender sends a template with a Contact `recipientId` and no address inputs
- **THEN** the email goes to the Contact's email address.

#### Scenario: a template with an attachment

- **WHEN** a sender logs an email with a text template, a Contact recipient and a ContentVersion they own
- **THEN** the message carries the merged text and the file, and the logged EmailMessage has `HasAttachment` true and a link to the file's document.

#### Scenario: a file the sender reads but doesn't own

- **WHEN** a sender attaches a file owned by another user that they can read through a linked Account, and logs the email
- **THEN** the file is sent and named in the Task's description, and no link to the email is created.

#### Scenario: a file the sender can't read

- **WHEN** an attachment ID names a file the sender can't read
- **THEN** the input fails with `INVALID_CROSS_REFERENCE_KEY` and nothing is sent or charged.

### Requirement: The app's email dialog

- **Templates.** On Contact and Lead pages the dialog SHALL offer active Classic templates the user can read. Choosing one SHALL show the template's name and unmerged subject as text, and the send SHALL carry `emailTemplateId`.
- **Attachments.** The dialog SHALL attach the record's files or a file uploaded through the REST `ContentVersion` create. It SHALL keep to the limits before sending.

#### Scenario: compose with a template

- **WHEN** a user picks a template on a Contact page and sends
- **THEN** Activity History shows the logged email with the merged subject.

### Requirement: Dry run reports what is sent

The dry run SHALL report:

- `email-template-supported` (Info) for a Classic text, HTML or custom template;
- `email-template-partial` (Warning) for one with a letterhead or template attachments;
- `email-template-not-sent` (Warning) for Visualforce and Lightning templates;
- `email-folder-supported` (Info), or `email-folder-admins-only` (Warning) for a `Shared` or `Hidden` folder.

#### Scenario: a Visualforce template

- **WHEN** a bundle holds a Visualforce email template
- **THEN** the dry run reports `email-template-not-sent`.
