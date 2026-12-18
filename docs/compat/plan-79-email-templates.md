# Plan 79 — Email templates and attachments: sources and decisions

Status: 2026-12-18, Task 1 of
[Plan 79](../superpowers/plans/2026-12-18-plan-79-email-templates.md) on branch
`plan-79-email-templates`. Plan 79 is a Short plan without a spec; the plan
holds the design. Builds on [Plan 52](plan-52-activity-email.md) (single
email), Plan 45 (files), Plan 35 (Metadata API) and Plan 44 (dry run).

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). The maintainer has authorized
no Salesforce org for this plan, so nothing here is newly observed. Behavior
comes from public documentation, read in a browser (page text only) on
2026-12-18, and from Plan 52's observations (O52). No CLI, plugin or library
source was read.

- `documented`: stated by the public source named.
- `observed`: captured from an authorized org; the record that holds it is named.
- `assumed`: a SalesCompel choice. Its reason is given; each is open to an observation.

## Sources

Every source below was read on 2026-12-18 in a browser, page text only.

| Ref | Source | What it says, in our words | Mark |
|---|---|---|---|
| S1 | Metadata API Developer Guide (API 68.0), [`EmailTemplate`](https://developer.salesforce.com/docs/platform/api-metadata/references/meta-types/metadata-emailtemplate.html) | Content file suffix `.email`, a `-meta.xml` beside it, both in `email/<folder>/`. The type can't be named with `*` in package.xml; `listMetadata` gives the names. The page's package.xml sample lists `unfiled$public/<Name>` members under `EmailTemplate`. Fields: `apiVersion` (Visualforce only), `attachedDocuments` (document paths), `attachments` (`content`, `name`), `available` (required: offered when sending), `content` (by type: the text body, the HTML, the custom HTML or the Visualforce markup), `description`, `encodingKey` (required for Classic; UTF-8 by default; ten listed values; Lightning ignores it), `fullName` (letters, digits and single underscores, starts with a letter), `letterhead` (html only), `name` (required), `packageVersions`, `pageDevName` (no description), `relatedEntityType` (reserved for Lightning), `style` (required for html; seven values), `subject` (230 characters for Classic, 1,000 for Lightning), `textOnly` (the text body of an html or custom template), `type` (`text`, `html`, `custom`, `visualforce`), `uiType` (`Aloha`, `SFX`, `SFX_Sample`; SFX requires type `custom`). The sample meta file uses `textOnly`. | documented |
| S2 | Metadata API Developer Guide, [`Folder`](https://developer.salesforce.com/docs/platform/api-metadata/references/meta-types/metadata-folder.html) | An email folder (Classic only) and an email template folder are distinct folder types, named with the `Folder` suffix. A folder's meta file sits beside the folder in the type's directory; the page names it `<Folder>.<folderType>-meta.xml` in the text and shows `<Folder>-meta.xml` in its example. `accessType` values `Shared`, `Public` (portal users included), `PublicInternal` (portal users excluded) and `Hidden`; `name` is required; `publicFolderAccess` (`ReadOnly`, `ReadWrite`) applies to `Public`; `folderShares` and `sharedTo` give sharing. The package.xml example lists a folder and its content under the content type (`Document`). Nested folders exist and are named with a trailing `/`; Lightning template folders use `EmailTemplateFolder`. `*` is not supported. | documented |
| S3 | Object Reference, [`EmailTemplate`](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-emailtemplate.html) and the [field reference](https://developer.salesforce.com/docs/platform/field-reference/references/field-reference/salesforce-field-reference-emailtemplate.html) | Calls include create, update, delete, upsert, query and retrieve; Customer Portal users can't access it. `DeveloperName` (80) must be unique in the org. `FolderId` is a polymorphic reference to Folder, Organization or User and is not nillable; `FolderName` (256) is read-only. `IsActive` defaults false. `TemplateType` and `UiType` are restricted picklists with S1's values. `Subject` 1,000; `Body` and `HtmlValue` 384,000; `Markup` 1,048,576; `Name` 80; `Description` 4,000; `ApiVersion` double; `Encoding` picklist. Also listed: `BrandTemplateId`, `EnhancedLetterheadId`, `HasSalesforceFiles`, `IsBuilderContent`, `NamespacePrefix`, `OwnerId`, `RelatedEntityType`, `TemplateStyle`, `TimesUsed`, `LastUsedDate` and Sales Engagement counters. Neither page gives a key prefix. | documented |
| S4 | Help, [merge field considerations](https://help.salesforce.com/s/articleView?id=sf.merge_fields_email_templates.htm&language=en_US), [Classic merge language](https://help.salesforce.com/s/articleView?id=sf.merge_fields_email_templates_cex.htm&language=en_US&type=5), [merge fields and templates in emails](https://help.salesforce.com/s/articleView?language=en_US&id=sales.access_sharing_merge_fields.htm&type=5) | Classic syntax is `{!Object.Field}`; a comma after the field adds substitute text used when the record has no value. `{{{` marks the Lightning (HML) language. A merge field of an object that matches neither the recipient nor the related record shows no value; a field without data shows nothing. Created and Last Modified Date merge as a date only. A subject over its limit (230 Classic) loses its end. `{!User.…}` is the sending user; Receiving User fields name the recipient. In a Case email, Account fields come from the To contact's account, not the case's. Field-level security can hide fields from a user. | documented |
| S5 | Help, [Handlebars merge language](https://help.salesforce.com/s/articleView?language=en_US&id=sales.handlebars_template_language.htm&type=5) | Lightning syntax is three braces, for example `{{{Recipient.FirstName}}}`; Recipient works with contacts, leads and person accounts. | documented |
| S6 | Actions Developer Guide, [Simple Email Actions](https://developer.salesforce.com/docs/platform/api-action/guide/actions-obj-email-simple.html); Help, [Send Email Action](https://help.salesforce.com/s/articleView?id=platform.flow_ref_elements_actions_sendemail.htm&type=5) | `emailTemplateId` (API 58.0) gives the subject and body; with it `recipientId` is required and is the person the email is sent to; `relatedRecordId` is the non-recipient record for merge fields. `recipientId` is a Lead or Contact and counts toward the 150 recipients. `attachmentId` (comma list, API 63.0) and `attachmentIdCollection` (API 64.0) take Document, ContentVersion or Attachment IDs. With `logEmailOnSend` or a template the single-email limit applies. Flow action 3.0.1 can name a template instead of its ID. | documented |
| S7 | Apex Reference, [`SingleEmailMessage`](https://developer.salesforce.com/docs/platform/apex-ref/references/apex-ref/apex-classes-email-outbound-single.html) | With a template the target object (contact, lead or user) is required, is the recipient and sets the merge context; a `whatId` may be added when the target is a contact. Entity attachments are Document, ContentVersion or Attachment IDs. | documented |
| S8 | Object Reference, [`EmailMessage`](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-emailmessage.html); Help, [article 005167094](https://help.salesforce.com/s/articleView?id=005167094&type=1) | `HasAttachment` is a defaulted, not createable boolean: whether the email was sent with an attachment. A file attached to a sent email gets a `ContentDocumentLink` whose `LinkedEntityId` is the EmailMessage. Changing links of a non-draft email needs a special permission. | documented |
| S9 | Help, [attachment limits](https://help.salesforce.com/s/articleView?id=000381295&language=en_US&type=1), [email allocations](https://help.salesforce.com/s/articleView?id=sf.allocations_email_general.htm&language=en_US) | Lightning's composer: up to 10 files, 25 MB in total, fixed. Classic: 18 MB. List and mass email are excluded. An outbound message of email services is at most 35 MB with encoding. | documented |
| S10 | Help, [article 000385133](https://help.salesforce.com/s/articleView?id=000385133&language=en_US&type=1) | Templates don't merge fields across several objects; fields of a parent-child relationship are available. | documented |
| S11 | Help, [article 000742641](https://help.salesforce.com/s/articleView?id=000742641&language=en_US&type=1) | `unfiled$public` is the public folder's name; its templates are `unfiled$public/<DeveloperName>`, and the folder is listed under its own folder type (`EmailTemplateFolder` for Lightning). | documented |
| S12 | Release notes, Summer '26 [Send Email template references](https://help.salesforce.com/s/articleView?id=release-notes.rn_automate_flow_builder_persist_email_template_references_across_environments.htm&release=262&type=5); Spring '26 [approval email templates](https://help.salesforce.com/s/articleView?language=en_US&id=release-notes.rn_adv_approvals_email_notifications.htm&release=260&type=5) | Flow Builder's Send Email (3.0.1) keeps a template by name across orgs; advanced approvals can use Lightning or Visualforce templates. Neither changes the REST action or the Metadata types. | documented |
| O52 | [Plan 52 record](plan-52-activity-email.md), reference org, 2026-12-14 | A missing template: `INVALID_INPUT` "email template id not found: `<id>`"; a missing attachment: `INVALID_CROSS_REFERENCE_KEY` "invalid cross reference id" (D52-07). Subject and body messages name the template (D52-05). Without a template, recipients come only from the address inputs (D52-03). The Task's `Attachment:` line (D52-10). | observed (Plan 52) |

The key-prefix decoder (Help article 000385203, read 2026-12-18) lists no
`00X`, `00l`, `068`, `00P` or `015`; it lists `069` for ContentDocument.

## Open reads (Task 1 Step 2)

- (a) Folder meta file: S2 names it `<Folder>.<folderType>-meta.xml` in its text and `<Folder>-meta.xml` in its example. Both are accepted; a retrieve returns the stored path (D79-10).
- (b) Folders in package.xml: S2 lists a folder under its content type; S11 lists one under its folder type. Both are accepted (D79-10).
- (c) `DeveloperName` is unique in the org (S3). Task 2's index is `(tenant_id, lower(developer_name))`.
- (d) Key prefix: no page read gives one. `00X` stays assumed (Plan 52's tests use it).
- (e) `FolderId` is not nillable and may name an Organization (S3). An unfiled template reads the tenant's Organization ID; that the unfiled folder maps to the Organization is assumed (D79-09).
- (f) `textOnly` exists: the text body of an html or custom template (S1). It fills `Body` (D79-05).
- (g) `*` is not supported for `EmailTemplate` (S1) or folders (S2). Neither page gives a message; `*` selects no template (D79-10).

## Decisions

| ID | Decision | Mark | Source or reason |
|---|---|---|---|
| D79-01 | Classic `{!Object.Field}` and `{!Object.Field, default}` (any case; spaces around the comma ignored) merge in the subject, the text part and the HTML part. Lightning `{{{…}}}` text is stored as written and never merged. | syntax and default documented; case, spaces and merging the subject assumed | S4, S5; Director scope |
| D79-02 | The object part decides the record: the recipient's object (Contact or Lead), the related record's object, `User` (the sender); any other object: the parent of the recipient, else of the related record, through the one lookup to that object (the standard `<Object>Id` field when there are several), one hop; otherwise blank, `Receiving_User` and `Organization` included (G79-07, G79-08). | blank for unmatched objects, the sender, one parent hop and recipient-first documented; the lookup choice assumed | S4 (Case/Account example), S10. Changed in Task 1: the plan tried the related record's parent first |
| D79-03 | Every read runs as the sender through `records.Tx.Query` with server-built SOQL. A field hidden by FLS, unknown, or not an API name merges blank. A recipient or related record that is hidden, of another tenant or malformed fails `INVALID_CROSS_REFERENCE_KEY` "invalid cross reference id". A hidden parent or lookup merges blank. Field names come from the catalog, never from template text. | FLS hides fields documented; the rest assumed | S4; fail closed |
| D79-04 | Values merge as REST returns them (ISO 8601, plain numbers, `true`/`false`, a lookup's ID, null blank), except `CreatedDate` and `LastModifiedDate`, which merge as the date only. In the subject CR and LF become spaces, and the merged subject is cut to 230 characters. One pass: a merged value is never merged again. | the two dates and the cut documented; the rest assumed | S4, S1. Changed in Task 1 |
| D79-05 | `text` sends plain text; `html` and `custom` send an HTML part and a text part; `visualforce` and Lightning (`SFX`, `SFX_Sample`) are refused at send ("Visualforce email templates aren't supported.", "Lightning email templates aren't supported yet.", our wording). The HTML part merges with escaped values. The text part merges unescaped from `Body` (`textOnly` of an html or custom template, the content of a text one), else from `stripTags` of the unmerged HTML. No letterhead and no template attachments are sent. | type values, content by type and `textOnly` documented; the rest assumed | S1; Director scope. Changed in Task 1: `textOnly` fills `Body` |
| D79-06 | With `emailTemplateId`: `emailSubject`, `emailBody` and `sendRichBody` are ignored; `recipientId` is required (`REQUIRED_FIELD_MISSING`, "Because you specified an Email Template ID, the Recipient ID parameter is required.", our wording after D52-05); a missing, other-tenant, hidden or inactive template fails with O52's message. The recipient's `Email`, read as the sender, joins the To addresses when not already listed and counts toward the 150 and the allowance; a hidden or blank email adds nothing, and no address at all fails as D52-03. | `recipientId` required and addressed documented; the message observed (O52); the wording and the hidden-email rule assumed | S6, S7, O52. Changed in Task 1: the plan kept recipients to the address inputs |
| D79-07 | Setup tables hold the parsed form and the content bytes; the `-meta.xml` bytes stay in `sc_setup.metadata_components` (type `EmailTemplate`, `Folder/Name`). Only `EmailTemplate` is an sObject, read-only on every path; no `Folder` sObject. `DeveloperName` is the file name, `Name` the `<name>` element. | assumed | Plan 76 precedent; Decisions for the Director, 1 |
| D79-08 | Every API user reads templates in `Public` or `PublicInternal` folders and in `unfiled$public`. Templates in `Shared` or `Hidden` folders are read only with View All Data or Modify All Data; `sharedTo` is stored, not enforced (G79-05). Writes go through the Metadata API. | access types documented; the rule assumed | S2. Changed in Task 1: `Hidden` added |
| D79-09 | `EmailFolder` is applied; `EmailTemplateFolder` stays stored only. `unfiled$public` is not a folder row: its templates have `FolderName` `unfiled$public` and a `FolderId` that is the tenant's Organization ID. | `FolderId` not nillable, naming Folder, Organization or User documented; unfiled mapped to the Organization assumed | S2, S3, S11. Changed in Task 1: the plan had a null `FolderId` |
| D79-10 | package.xml: folder members are accepted under `EmailTemplate` and under `EmailFolder`. The folder meta file is accepted as `email/<F>-meta.xml` or `email/<F>.emailFolder-meta.xml`; a retrieve returns the stored path. Half a pair fails as a component; a template whose folder is neither stored nor deployed fails ("Cannot find folder: `<folder>`"); a nested path (`email/A/B/T.email`) fails ("Nested email folders aren't supported."); a `DeveloperName` already used in another folder fails ("An email template named `<name>` already exists."). Destructive changes remove templates before folders; a folder still holding templates fails ("Folder `<folder>` is not empty."). `*` selects no template. `listMetadata` with `folder` lists that folder. A legacy row (D79-19) is skipped by list and retrieve. | both package.xml forms, both file names, nesting, org-wide uniqueness and no `*` documented; messages and `*` selecting nothing assumed | S1, S2, S3, S11 |
| D79-11 | `attachmentId` and `attachmentIdCollection` take ContentVersion (`068`) IDs only, read as the sender. A missing, hidden or other-tenant ID, or a ContentDocument, Attachment or Document ID, fails with O52's cross-reference error. Duplicates attach once. | the accepted kinds documented (Document, ContentVersion, Attachment); accepting only ContentVersion is a deviation (G79-10); the error observed | S6, S7, O52 |
| D79-12 | At most 10 attachments and 25 MiB of file bytes per input ("You can attach at most 10 files.", "Email attachments can total at most 25 MB.", our wording). | the composer's limits documented; applying them to the API assumed | S9 |
| D79-13 | With `logEmailOnSend` each attached file whose document the sender owns gets a `ContentDocumentLink` to the EmailMessage (`V`, `AllUsers`) through `tx.Create` as the sender. A readable file not owned is sent and named in the Task line, not linked (G79-11). `HasAttachment` is set true only through `records.WithSentAttachments(ctx)`. Task line `Attachment: <title>, <title>`. `EmailMessage` joins the polymorphic targets; a file linked to an email stays readable only by its owner and View All Data (G79-12). | the link and `HasAttachment` not createable documented; the rest assumed | S8 |
| D79-14 | The dialog uploads through REST `ContentVersion` create (JSON, base64), under the 1 MiB body limit (about 750 KB of file); no new endpoint (G79-14). | assumed | Planner's cut |
| D79-15 | `EmailMessage.EmailTemplateId` stays absent (G52-07). | assumed | Short plan |
| D79-16 | The dialog offers templates on Contact and Lead pages; choosing one shows its name and unmerged subject; "Remove template" restores the inputs; the send carries `emailTemplateId`. | assumed | Our UI |
| D79-17 | No preview endpoint (G79-15). | assumed | `http.go` size; convenience only |
| D79-18 | Mail is always sent as UTF-8; `encodingKey` is stored. | the values and the UTF-8 default documented; sending UTF-8 always assumed | S1 (G79-09) |
| D79-19 | Rows stored before this plan stay as they are; list and retrieve skip them; a redeploy replaces them. | assumed | No data is deleted |
| D79-20 | A send with a template or attachments counts against Plan 52's `SingleEmail` allowance. | documented | S6 |
| D79-21 | `EmailTemplate` is metadata: load, extraction and reconciliation skip it. | assumed | Plan 76 precedent |

## Gaps

| ID | Gap |
|---|---|
| G79-01 | Lightning templates: stored, retrievable and queryable; `{{{…}}}` never merged; refused at send. |
| G79-02 | Visualforce templates: stored; refused at send. |
| G79-03 | Letterheads stored, not applied; `Letterhead` stays `presentation-stored`. |
| G79-04 | Template attachments (`attachments`, `attachedDocuments`) stored, not sent; deploy gives a `Warning`. |
| G79-05 | `Shared` and `Hidden` folders and `sharedTo` are not enforced as sharing: such templates are visible to View All Data and Modify All Data users only. No personal folders or private templates. |
| G79-06 | `EmailTemplate` is read-only through REST, Composite, Collections and Bulk; no template editor (Director decision 1). |
| G79-07 | Merge names that aren't API names (`OwnerFullName`, `Link`, …), more than one hop, and `Receiving_User` merge blank; page layouts don't limit merge fields; values are not formatted for the sender's locale. |
| G79-08 | `{!Organization.…}` merges blank. |
| G79-09 | Mail is always UTF-8. |
| G79-10 | Attachments are ContentVersion IDs only: no ContentDocument, Attachment or Document IDs, although S6 accepts Document and Attachment; no files sent as links; 10 files and 25 MiB per email. |
| G79-11 | An attached file the sender doesn't own is sent but not linked to the logged email. |
| G79-12 | A link to a logged email gives no one access to the file: the document clause skips email targets (`internal/soql/sharing_files.go`, `document`). The file stays readable by whoever reads it otherwise: its owner and the owner's role superiors, View All Data and Modify All Data, and readers of another record it is linked to. The sharing depth alone would not close it: from a ContentDocument query the email's Account is reached at depth 4 (shown in Task 4). An Attachment whose parent is the email follows the email (Plan 45, D79-13). |
| G79-13 | No `Folder` sObject; `EmailTemplateFolder` (Lightning folders) stored only; no nested email folders. |
| G79-14 | Uploads from the dialog are limited by the 1 MiB REST body (about 750 KB of file); G45-04's multipart create stays open. |
| G79-15 | No preview of the merged email before sending; templates in the app only on Contact and Lead pages (G52-08). |
| G79-16 | Sends with templates or attachments use the `SingleEmail` allowance; `EmailMessage.EmailTemplateId` stays absent (G52-07). |
| G79-17 | Rows stored by earlier `EmailTemplate` deploys are not turned into templates (D79-19). |
| G79-18 | Nothing observed: no authorized org. |

## Decisions for the Director

1. **REST writes and an editor.** S3 lists create, update and delete for `EmailTemplate` (documented 2026-12-18). This plan keeps it read-only and has no template editor in the app; templates arrive through the Metadata API (and so through migration). Recommendation: a later item.
2. **Changed test expectations.** Behaviour this plan replaces is pinned by tests that change:
   - `internal/platform/email_inputs_test.go`: the "template", "attachment" and "attachment collection" rows expect "aren't supported yet".
   - `compat/clients/node/src/candidate-email-support.ts` `refusedInputs`: the same three cases.
   - `compat/fixtures/plan-44/types/EmailTemplate/expected.json` and `…/EmailFolder/expected.json`: they expect `presentation-stored`.
   - The new expectations are O52's observed messages for a missing template and a missing attachment (the cases use `00X…` and `069…`, which D79-11 refuses as O52 observed), and Task 13's codes. No case is deleted; each is rewritten to the new behaviour. Recommendation: change them. The planner asks before the commits of Tasks 10, 11, 13 and 14.
3. **Other email senders.** Notification emails of assignment rules (Plan 76's open gap) and workflow email alerts could now use templates. Not in this brief. Recommendation: a later item.

## Tests

Filled in by Tasks 2–14.
