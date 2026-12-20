# Plan 79 — Email templates and attachments: implementation plan

> **For agentic workers:** implement task by task; steps use checkbox (`- [ ]`) syntax for tracking. Each task ends in one signed-off commit.

**Goal:**
- **Storage.** Classic `EmailTemplate`s (text, HTML and custom) and their email folders deploy, retrieve and delete through the Metadata API. Templates read as the read-only `EmailTemplate` sObject.
- **Sending.** Templates send through `emailSimple` and the app's email dialog. `{!Object.Field}` merge fields come from the recipient, the related record, one parent of either, and the sender.
- **Access.** A merge reads only what the sender can read. A field hidden by field-level security merges blank, and a recipient or related record the sender can't see refuses the send.
- **Attachments.** Emails carry attachments: files the sender can read, or files uploaded from the dialog. A logged email links the attached files the sender owns, as Plan 45 files.
- **Stored only.** Visualforce and Lightning templates, letterheads and template attachments are stored, never sent, and say so in the deploy result and the dry run.

**Architecture:**
- **`internal/emailtemplate`** (new package) parses a template's `-meta.xml` and holds the pure merge: tokens, defaults, escaping.
- **Storage.** Two setup tables hold the usable form: `sc_setup.email_folders` (no sObject; it feeds `EmailTemplate.FolderName` and the read rule) and `sc_setup.email_templates` (the `EmailTemplate` object). The `-meta.xml` bytes stay in `sc_setup.metadata_components`, as every stored type does. The content file lives in the template row, so a retrieve returns both files byte for byte.
- **Metadata API.** `internal/mdapi` pairs `email/` content and meta files with the helper the dry run already uses. `internal/metadeploy` owns deploy, destructive changes, list and retrieve.
- **Read access** is one rule in `internal/policy` and one sharing clause in `internal/soql`, so SOQL, REST, Composite, Collections and Bulk query see the same templates.
- **`internal/platform`** resolves merge fields with SOQL as the sender, sends attachments through `internal/mail`, and logs file links through `internal/records`.
- **Web.** The dialog gets a template picker and an attachment list.

**Tech Stack:** Go (`go.mod`), PostgreSQL 17, pgx v5, Vue 3 + TypeScript (`web/`), the Node acceptance client (`compat/clients/node`), the Python probe (`compat/clients/python`). No new dependency.

**Spec:** none. Plan 79 is a Short plan (roadmap §1, "Design depth"), planned from Task 1's reading of public documentation. ·
**Record:** `docs/compat/plan-79-email-templates.md` (Task 1) ·
**Brief:** [plan-79-email-templates.md](../../paths/plan-79-email-templates.md) ·
**Issue:** [#141](https://github.com/occupysaas/salescompel/issues/141) · **Builds on:** Plan 52 ([record](../../compat/plan-52-activity-email.md), closes G52-01 for templates and attachments), Plan 45 (files), Plan 35 (Metadata API), Plan 44 (dry run).

## Sources (to be read in Task 1; no authorized org)

Nothing here is `observed` except Plan 52's captures (O52).

The developer.salesforce.com pages refused automated reading on 2026-12-18, and the Help pages loaded without their text. The rows below came from search-result summaries of the named pages. Task 1 read every page's text in a browser on 2026-12-18 (page text only, `CLEAN_ROOM.md`); the [record](../../compat/plan-79-email-templates.md) holds what each says and the marks. Decisions D79-02, 04, 05, 06, 08, 09, 10 and 11 below were changed or re-marked by that reading.

| Ref | Source | Expected to settle |
|---|---|---|
| S1 | Metadata API Developer Guide, [`EmailTemplate`](https://developer.salesforce.com/docs/platform/api-metadata/references/meta-types/metadata-emailtemplate.html) | Directory `email`, one subfolder per folder, content file `.email` plus its `-meta.xml`; member name `Folder/Template`; `*` in package.xml; fields `available`, `content`, `description`, `encodingKey`, `letterhead`, `name`, `relatedEntityType`, `style`, `subject`, `type` (text, html, custom, visualforce), `uiType` (Aloha, SFX, SFX_Sample), `apiVersion`, `attachments`, `attachedDocuments`. |
| S2 | Metadata API, [`Folder`](https://developer.salesforce.com/docs/platform/api-metadata/references/meta-types/metadata-folder.html) (`EmailFolder`, `EmailTemplateFolder`) | The folder companion file; `EmailFolder` for Classic, `EmailTemplateFolder` for Lightning; `accessType` (Shared, Public, PublicInternal), `name`, `publicFolderAccess`, `sharedTo`; how folders appear in package.xml. |
| S3 | Object Reference, [`EmailTemplate`](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-emailtemplate.html) and its [field reference](https://developer.salesforce.com/docs/platform/field-reference/references/field-reference/salesforce-field-reference-emailtemplate.html) | Calls; fields `Subject`, `Body`, `HtmlValue`, `Markup`, `Description`, `Encoding`, `ApiVersion`, `IsActive`, `DeveloperName` and its uniqueness, `RelatedEntityType`, `UiType`, `TemplateType`, `FolderId`, `FolderName`; key prefix. |
| S4 | Help, [merge fields in email templates](https://help.salesforce.com/s/articleView?id=sf.merge_fields_email_templates.htm&language=en_US), [Classic merge fields](https://help.salesforce.com/s/articleView?id=sf.merge_fields_email_templates_cex.htm&language=en_US&type=5), [merge fields and access](https://help.salesforce.com/s/articleView?language=en_US&id=sales.access_sharing_merge_fields.htm&type=5) | `{!Object.Field}`; substitute text `{!Contact.FirstName, Valued Customer}`; blank fields; `{!User.…}` is the sender; `{!Receiving_User.…}`; objects that match neither recipient nor related record; field-level security and merge fields. |
| S5 | Help, [Lightning template language](https://help.salesforce.com/s/articleView?language=en_US&id=sales.handlebars_template_language.htm&type=5) | `{{{Recipient.FirstName}}}` syntax. |
| S6 | Actions Developer Guide, [Send Email (`emailSimple`)](https://developer.salesforce.com/docs/platform/api-action/guide/actions-obj-email-simple.html); Help, [Flow Send Email action](https://help.salesforce.com/s/articleView?id=platform.flow_ref_elements_actions_sendemail.htm&type=5) | `emailTemplateId` and the subject and body inputs; `recipientId` required with a template; `relatedRecordId` for merge fields; `attachmentId` (API 63.0) and `attachmentIdCollection` (API 64.0) and which IDs they take. |
| S7 | Apex Reference, [`SingleEmailMessage`](https://developer.salesforce.com/docs/platform/apex-ref/references/apex-ref/apex-classes-email-outbound-single.html) | Target and `whatId` as merge context; entity attachment ID types. |
| S8 | Object Reference, [`EmailMessage`](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-emailmessage.html); Help [005167094](https://help.salesforce.com/s/articleView?id=005167094&type=1) | `HasAttachment`; a logged email's files linked by `ContentDocumentLink`. |
| S9 | Help, [attachment limits](https://help.salesforce.com/s/articleView?id=000381295&language=en_US&type=1), [email allocations](https://help.salesforce.com/s/articleView?id=sf.allocations_email_general.htm&language=en_US) | 10 files and 25 MB per email in the Lightning composer; message size. |
| S10 | Help, [cross-object merge fields](https://help.salesforce.com/s/articleView?id=000385133&language=en_US&type=1) | One relationship hop. |
| S11 | Help, [`unfiled$public`](https://help.salesforce.com/s/articleView?id=000742641&language=en_US&type=1) | The public unfiled folder and its member names. |
| S12 | Release notes since Winter '26: Summer '26, [Send Email keeps template references](https://help.salesforce.com/s/articleView?id=release-notes.rn_automate_flow_builder_persist_email_template_references_across_environments.htm&release=262&type=5); Spring '26, [templates in advanced approvals](https://help.salesforce.com/s/articleView?language=en_US&id=release-notes.rn_adv_approvals_email_notifications.htm&release=260&type=5) | Changes to the REST action or the Metadata types (summaries show flow-only and approvals-only changes). |
| O52 | [Plan 52 record](../../compat/plan-52-activity-email.md), reference org, 2026-12-14 (`observed`) | A missing template: `INVALID_INPUT` "email template id not found: `<id>`". A missing attachment: `INVALID_CROSS_REFERENCE_KEY` "invalid cross reference id" (D52-07). The subject and body messages name the template (D52-05). Recipients come only from the address inputs (D52-03). The Task description's `Attachment:` line (D52-10). |

## Decisions made while planning

Each is recorded in Task 1 as a D79 row. The marks below are those of the record after Task 1's reading (2026-12-18).

- **D79-01 Merge syntax.** Classic `{!Object.Field}` and `{!Object.Field, default}` (any case in object and field; spaces around the comma ignored) are merged in the subject, the text part and the HTML part. Lightning `{{{…}}}` text is stored as written and never merged. Syntax and default documented (S4, S5); case, spaces and merging the subject assumed; Director scope.
- **D79-02 Merge sources.** The object part decides the record:
  - the object of `recipientId` (Contact or Lead): the recipient;
  - the object of `relatedRecordId`: the related record;
  - `User`: the sender;
  - any other object: the parent of the recipient, else of the related record, through the one lookup field to that object (the standard `<Object>Id` field when there are several), one hop only. Recipient first because S4 says a Case email's Account fields come from the To contact's account, not the case's (changed in Task 1);
  - otherwise no value, also for `Receiving_User`.
  - `{!Organization.…}` merges blank (G79-08). That is cut: it is beyond the brief's "the record, its parent and the sender".
  - Marks: blank for unmatched objects, the sender, one parent hop and recipient-first documented (S4, S10); the lookup choice assumed.
- **D79-03 The sender's access decides (Review Focus 1).** Every read runs as the sender, through `records.Tx.Query` with SOQL the server builds, so FLS and sharing are the ones REST and SOQL apply.
  - A field the sender's field-level security hides, an unknown field, and a non-API name (Classic's `OwnerFullName`, `Link`) merge as blank, so the default text applies.
  - A `recipientId` or `relatedRecordId` that the sender can't read, that belongs to another tenant, or that is malformed refuses the input with `INVALID_CROSS_REFERENCE_KEY` "invalid cross reference id". That is the message O52 observed for a missing record, so hidden and missing look alike.
  - A parent the sender can't read, or whose lookup field FLS hides, merges blank.
  - Field names in a query come from the catalog entry the token matched, never from template text. IDs pass `recordid.Normalize` first.
  - Marks: FLS hiding fields documented (S4); the rest is our fail-closed rule, assumed.
- **D79-04 Values.** A value merges as the REST API returns it: dates and times ISO 8601, numbers plain, checkboxes `true`/`false`, a lookup its ID, null blank. `CreatedDate` and `LastModifiedDate` merge as the date only (documented, S4). In the subject, CR and LF become spaces, so a merged value can't add a header, and the merged subject is cut to 230 characters (documented, S1 and S4: the Classic limit, excess removed). The merge is one pass over the template's own tokens. A merged value that contains `{!User.Email}` comes out literally and is never merged again. The rest assumed. Changed in Task 1: the two dates and the cut.
- **D79-05 Template types and the parts.**
  - **Types.** `text` sends plain text; `html` and `custom` send an HTML part and a text part. `visualforce` and Lightning (`uiType` SFX or SFX_Sample) are refused at send with `INVALID_INPUT` "Visualforce email templates aren't supported." and "Lightning email templates aren't supported yet." (our wording). A letterhead is not applied and template attachments are not sent.
  - **The HTML part** is the template's HTML merged with HTML-escaped values.
  - **The text part** is merged from unescaped source with unescaped values: the template's `Body` when it has one (the content of a `text` template; S1's `textOnly` of an `html` or `custom` one), else `stripTags` (D52-14) of the unmerged HTML. It is never derived from the merged, escaped HTML, so a value with `<` or `&` reads the same in the text part as in the record.
  - Marks: type values, content by type and `textOnly` documented (S1); the rest assumed; Director scope for stored-only. Changed in Task 1: `textOnly` fills `Body`.
- **D79-06 `emailSimple` with a template.**
  - `emailSubject`, `emailBody` and `sendRichBody` are ignored.
  - `recipientId` is required. Without it the input fails with `REQUIRED_FIELD_MISSING` "Because you specified an Email Template ID, the Recipient ID parameter is required." (our wording after D52-05).
  - A template that is missing, of another tenant, hidden from the sender (D79-08) or inactive (`available` false) fails with O52's `INVALID_INPUT` "email template id not found: `<id>`".
  - **The recipient is addressed.** S6 and S7 say that with a template `recipientId` is the person the email is sent to. The recipient's `Email`, read as the sender through `tx.Query` with FLS, joins the To addresses when not already listed (in any case), and counts toward the 150 and the allowance. A hidden or blank email adds nothing; with no address at all the input fails as D52-03 (`EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR`, "0 recipients"). Without a template, recipients still come only from the address inputs (D52-03, observed).
  - Marks: `recipientId` required and addressed documented (S6, S7); the missing-template message observed (O52); our wording and the hidden-email rule assumed. Changed in Task 1: the plan kept recipients to the address inputs.
- **D79-07 Storage.**
  - The setup tables hold the parsed form, and a template row also holds the content file's bytes.
  - The `-meta.xml` bytes stay in `sc_setup.metadata_components`: type `EmailTemplate`, full name `Folder/Name`, path the content file.
  - Only `EmailTemplate` is an sObject, read-only on every API path (Decisions for the Director, 1). The `Folder` sObject is cut: folders are a table that feeds `EmailTemplate.FolderName` and the read rule (G79-13), which keeps the plan Short.
  - `DeveloperName` is the file name and `Name` the `<name>` element.
  - Marks: assumed (Plan 76 precedent).
- **D79-08 Who reads templates.** Every API-enabled user reads templates whose folder's `accessType` is `Public` or `PublicInternal` (SalesCompel has no portal users), and templates in `unfiled$public`. Templates in a `Shared` or `Hidden` folder are read only by View All Data or Modify All Data: `sharedTo` is stored, not enforced, so the rule fails closed (G79-05). Writes go through the Metadata API, which already needs Modify All Data. Planner's decision: fail closed rather than show templates to users the source org didn't share them with. Access types documented (S2, which lists `Hidden` as well); the rule assumed. Changed in Task 1: `Hidden` added.
- **D79-09 Folders.** `EmailFolder` is applied. `EmailTemplateFolder` (Lightning) stays stored only, as today. Changed in Task 15: a template inside a Lightning folder then failed "Cannot find folder" where before this plan it was stored, so `EmailTemplateFolder` is applied like `EmailFolder` (same access rules; its Lightning sharing is not), see the record's D79-09. `unfiled$public` is not a row: its templates have `FolderName` `unfiled$public` and a `FolderId` that is the tenant's Organization ID (`00D`). S3 documents `FolderId` as not nillable and as naming a Folder, Organization or User; that the unfiled folder maps to the Organization is assumed. Changed in Task 1: the plan had a null `FolderId`.
- **D79-10 Metadata API behaviour.**
  - **package.xml.** Folder members may be listed under `EmailTemplate` (`<members>F</members>` beside `<members>F/T</members>`), as S2's example does for documents and as `internal/extract/metadata.go`'s `folderTypes` ties `EmailFolder` to `EmailTemplate`. An `EmailFolder` types entry is accepted too, as S11 lists a folder under its folder type.
  - **Folder file.** S2 names the folder's meta file `<F>.<folderType>-meta.xml` in its text and `<F>-meta.xml` in its example. Both `email/<F>-meta.xml` and `email/<F>.emailFolder-meta.xml` are accepted; the stored path is what a retrieve returns.
  - **Deploy.** A content file without its `-meta.xml`, or the reverse, fails as a component. A template whose folder is neither stored nor in the same deploy fails with "Cannot find folder: `<folder>`". A nested path (`email/A/B/T.email`) fails with "Nested email folders aren't supported." A `DeveloperName` already used by a template in another folder fails with "An email template named `<name>` already exists."
  - **Destructive changes.** Templates are applied before folders. A folder that still holds templates fails with "Folder `<folder>` is not empty.".
  - **Retrieve and list.** A retrieve returns the stored `-meta.xml` bytes and the content bytes. `*` selects no `EmailTemplate`. `listMetadata` with `folder` lists that folder's templates. A `metadata_components` row of type `EmailTemplate` with no template row (D79-19) is skipped by list and retrieve.
  - **`DeveloperName`.** Unique in the org (S3). Task 2's index is per tenant.
  - **Marks.** Both package.xml forms, both file names, nesting, org-wide uniqueness and no `*` documented (S1, S2, S3, S11); neither page gives a message for `*`, so `*` selecting nothing is assumed; the failure texts are ours.
- **D79-11 Attachment IDs.** `attachmentId` (comma list) and `attachmentIdCollection` together take ContentVersion (`068`) IDs only, read as the sender.
  - A missing, hidden or other-tenant ID, or any other kind of ID (ContentDocument `069`, Attachment `00P`, Document `015`), fails with O52's `INVALID_CROSS_REFERENCE_KEY` "invalid cross reference id". Duplicates are attached once.
  - Planner's cut: S6 and S7 document Document, ContentVersion and Attachment IDs; only ContentVersion is accepted to keep the plan Short (G79-10).
  - Marks: the accepted kinds documented (S6, S7), ContentVersion-only a deviation; the error observed (O52).
- **D79-12 Limits.** At most 10 attachments and 25 MiB of file bytes per input. Beyond either the input fails with `INVALID_INPUT` "You can attach at most 10 files." or "Email attachments can total at most 25 MB." (our wording). Documented for the Lightning composer (S9); applied to the API by our choice, assumed.
- **D79-13 Logged attachments.**
  - **Links.** With `logEmailOnSend`, each attached file whose ContentDocument the sender owns gets a `ContentDocumentLink` to the EmailMessage (`ShareType` V, `Visibility` AllUsers), created through `tx.Create` as the sender.
  - **A file the sender reads but doesn't own** (for example C's file linked to an Account the sender reads) is sent, since reading is enough to download it. It is named in the Task line but not linked, because Plan 45 gives link writes on a document to its owner only. No `systemWrite` and no `maskFileWrite` is used to get round that (G79-11).
  - **`HasAttachment`** is not createable (`seed_email.go:69`). It is set true when the sent email had any attachment, through one named records option, `records.WithSentAttachments(ctx)`, that only `logEmail` sets. A REST create can still not set it.
  - **The Task line** reads `Attachment: <title>, <title>` (`--none--` without).
  - **Parents.** `EmailMessage` joins the polymorphic targets in `resolvePolymorphic`, so a link can name it. A link to an email must give no one the file: the planning argument that the sharing depth (FALSE past depth 4) closes it held for ContentVersion and ContentDocumentLink queries but not for ContentDocument, where the email's Account is reached at depth 4 (found in Task 4). The document clause therefore skips email targets; the sharing depth is not changed (G79-12). An Attachment whose parent is the email follows the email, as every Attachment follows its parent (Plan 45).
  - **Marks.** The link to the EmailMessage and `HasAttachment` not createable documented (S8); the rest assumed; the Task line's format is ours.
- **D79-14 Uploads.** The dialog uploads with the existing REST `ContentVersion` create (JSON, base64 `VersionData`, no publish location, so the uploader owns it, Plan 45). That create is under the 1 MiB REST body limit, about 750 KB of file. Larger files are gap G79-14. Planner's cut: no new upload endpoint, which keeps `http.go` and the body limits untouched. The brief's "uploaded with the message" is met.
- **D79-15 `EmailMessage.EmailTemplateId`: cut.** The field stays absent (G52-07 keeps it). Adding it would touch the email bin table of migration 0031, undelete and a delete rule outside `internal/records`, which is too much for a Short plan.
- **D79-16 The app.** The dialog offers templates on Contact and Lead pages, where a recipient exists (D79-06; G52-08 has no Who picker elsewhere). Choosing one shows the template's name and its unmerged subject, read with SOQL, in place of the subject and body inputs. "Remove template" restores them. The send carries `emailTemplateId`, and the merged result shows in Activity History. assumed (our UI).
- **D79-17 No preview endpoint.** The dialog merges at send instead (D79-16). A preview would add a route to `http.go` (496 lines), an OpenAPI operation and its own access tests for a convenience. The merged email is visible right after sending. Gap G79-15.
- **D79-18 Encoding.** Mail is always sent as UTF-8; `encodingKey` is stored. The values and the UTF-8 default documented (S1); sending UTF-8 always assumed (G79-09).
- **D79-19 Rows stored before this plan.** Today's split parses every `email/` file as XML.
  - **What earlier deploys left.** An HTML content file parsed and was stored as an `EmailTemplate` row named `F/T` holding the content bytes. Its `-meta.xml` became a component named `F/T.email-meta` that a named manifest dropped. A plain-text template failed to deploy.
  - **The migration** leaves those rows as they are and creates no template from them.
  - **List and retrieve** skip a row with no template row.
  - **A redeploy** of `F/T` replaces the row, since the key is the same.
  - assumed (no data is deleted).
- **D79-20 Allowance.** A send with a template or attachments counts against Plan 52's `SingleEmail` allowance as before. Documented (S6: with a template the single-email limit applies) (G79-16).
- **D79-21 Migration paths.** `EmailTemplate` is metadata: the load skips its CSV, extraction skips it, and reconciliation never compares it. assumed (Plan 76 precedent).

## Decisions for the Director

1. **REST writes and an editor.** S3 lists create, update and delete for `EmailTemplate` (documented 2026-12-18). This plan keeps it read-only and has no template editor in the app; templates arrive through the Metadata API (and so through migration). Recommendation: a later item.
2. **Changed test expectations.** Behaviour this plan replaces is pinned by tests that change:
   - `internal/platform/email_inputs_test.go`: the "template", "attachment" and "attachment collection" rows expect "aren't supported yet".
   - `compat/clients/node/src/candidate-email-support.ts` `refusedInputs`: the same three cases.
   - `compat/fixtures/plan-44/types/EmailTemplate/expected.json` and `…/EmailFolder/expected.json`: they expect `presentation-stored`.
   - The new expectations are O52's observed messages for a missing template and a missing attachment (the cases use `00X…` and `069…`, which D79-11 refuses as O52 observed), and Task 13's codes. No case is deleted; each is rewritten to the new behaviour. Recommendation: change them. The planner asks before the commits of Tasks 10, 11, 13 and 14.
3. **Other email senders.** Notification emails of assignment rules (Plan 76's open gap) and workflow email alerts could now use templates. Not in this brief. Recommendation: a later item.

## Gaps (recorded in Task 1)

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

## Global Constraints

- Clean room (`CLEAN_ROOM.md`): public documentation only; no org is authorized, so no new claim is `observed`. No Salesforce template text, styles or product prose in fixtures or the UI; fixture templates are our own words.
- **A merge never reads past the sender's access** (D79-03). Template rows are read through SOQL as the sender, merge values through `records.Tx.Query` as the sender, and attachments through `records.Tx` reads as the sender before `OpenBlob`.
- Every record write (the EmailMessage, its file links) goes through `records.Create`, as the sender, without system-write markers. Template and folder tables are metadata, written only in the deploy worker's `metadata.OwnerTx`, each write bumping `sc_setup.revisions`.
- Same access on every path: SOQL, REST by ID, Composite, Collections, Bulk query, `emailSimple` and the app apply one rule set.
- No source file over 500 lines (`sh scripts/check-file-size.sh`):
  - `internal/platform/http.go` (496 lines) is not touched by this plan.
  - `compat/clients/node/test/candidate-openapi-inventory.ts` (491) and the allowlisted `test/candidate-openapi.test.ts` don't grow: new entries go into `test/candidate-openapi-inventory-plan79.ts`.
  - New code goes into the new files named per task. If a task would still take a file past 480 lines, a move-only commit (`<area>: move <group> to its own file`, checked with `git diff --color-moved` and the focused tests before and after) comes first.
- No test compares elapsed time to a limit (AGENTS.md, "Timing in tests"). No `t.Skip` except for an unset database URL. No new top-level test name that exists in another package: `grep -rhoE '^func (Test|Fuzz|Example|Benchmark)[A-Za-z0-9_]*\(' --include='*_test.go' . | sort | uniq -d` prints nothing.
- UI text through `locales/messages/{en_US,de,fr,iw,pt_BR}.json`; web work follows `docs/ui-ux.md`.
- The migration takes the next free number now (0034 on `upstream/main` `467cf0fa`; 0037 after the merge of `879e2c63`, 0039 after that of `7a4362db`) and is renumbered at merge if `main` moved (`CONTRIBUTING.md`, "Migration numbers").
- Database tests run with `TEST_DATABASE_URL`, `TEST_RECORDS_URL` and `TEST_IDENTITY_URL` on a throwaway PostgreSQL 17. A test skipped for want of them did not pass.
- Checks before every commit:
  - Go: `gofmt -l .` prints nothing, `go vet ./...`, the task's focused tests (`go test -p 2 ./internal/<pkg> -run <Pattern> -count=1`), `sh scripts/check-file-size.sh`.
  - `web/`: `npm test` and `npm run build`.
  - `compat/clients/node/`: `npm run typecheck`, `npm run format:check` and the focused test (`node --import tsx --test test/<file>.test.ts`).
  - After each commit `scripts/check-dco.sh upstream/main HEAD`; after Task 2 also `scripts/check-migrations.sh upstream/main HEAD`.
  - Before the push `npm --prefix compat/clients/node run check` (AGENTS.md). No acceptance script and no Playwright locally.
- Tasks touching `internal/migration`, `internal/metadata`, `internal/records`, `internal/policy` or `internal/soql` get a `risk-reviewer` pass with no must-fix on the saved staged diff before the commit.
- Every commit `git commit -s`, with the session's attribution lines.

## Review Focus

1. **A merge never leaks.** As a standard user whose permission set hides `Contact.Phone`:
   - `{!Contact.Phone, none}` merges `none`.
   - A Contact owned by another user under a Private org-wide default, given as `recipientId`, fails `INVALID_CROSS_REFERENCE_KEY` exactly as a missing ID does.
   - `{!Account.Name}` of a Contact whose Account the user can't read merges blank.
   - Tests: Task 9 `TestMergeHiddenFieldBlank`, `TestMergeHiddenRecordRefused`, `TestMergeHiddenParentBlank`, `TestMergeTenantIsolation`. Task 10 runs the same through `emailSimple`.
2. **Template visibility is one rule.** A template in a `Shared` folder is invisible to a standard user in SOQL, REST by ID, Composite, Collections retrieve, Bulk query and `emailSimple` ("email template id not found"), and visible to View All Data. Task 4: `TestEmailTemplateVisibilityEveryPath`; Task 10: `TestTemplateNotFoundRefused`.
3. **Attachment access.** A ContentVersion the sender can't read is refused like a missing one. A file the sender reads but doesn't own is sent and not linked. A file linked to a logged email stays hidden from a user who reads the email but not the file. Task 11: `TestEmailAttachmentHiddenRefused`, `TestEmailAttachmentNotOwnedNotLinked`; Task 4: `TestEmailLinkedFileFailsClosed`.
4. **No injection, no second merge.**
   - A merged value with CR/LF never reaches the `Subject` header.
   - A merged `<script>` is escaped in the HTML part and appears as written in the text part.
   - A merged value holding `{!User.Email}` comes out literally.
   - An attachment title with CR/LF or quotes can't break the MIME headers.
   - Tests: Task 5 `TestMergeEscapes`, `TestMergeSinglePass`; Task 10 `TestTemplateSubjectNoHeaderInjection`, `TestTemplateTextPartUnescaped`; Task 11 `TestAttachmentHeaderSafe`.
5. **Round trip.** Deploy then retrieve gives back the `-meta.xml` and content bytes unchanged, for a text, an HTML, a Visualforce and a Lightning template, with a package.xml shaped as the `sf` client writes it. Task 8: `TestRetrieveEmailTemplateBytes`.
6. **Upgrade.** An upgraded tenant's `EmailTemplate` catalog rows equal a new tenant's (Task 2: `TestEmailTemplatesUpgrade`). A tenant carrying today's legacy rows ends equal to a fresh tenant after one redeploy (Task 8: `TestEmailTemplatesUpgradeEqualsFresh`).

---

### Task 1: Record and OpenSpec change

**Files:**
- Create: `docs/compat/plan-79-email-templates.md`
- Modify: `openspec/changes/plan-79-email-templates/{proposal.md,tasks.md,specs/email-templates/spec.md}` (written with this plan)

- [ ] **Step 1: Read the sources.** In a browser (page text only, `CLEAN_ROOM.md`), read S1–S12. Record each fact a page states, with its URL and access date, as `documented`. Leave the rest `assumed`. Change any D79 row a page contradicts, and its tasks.
- [ ] **Step 2: Close the open reads.**
  - (a) The `EmailFolder` companion file's name in `email/` (expected `email/<Folder>-meta.xml`, as the plan-44 fixtures assume).
  - (b) How folders appear in package.xml (expected: as members of `EmailTemplate`).
  - (c) Whether `DeveloperName` is unique org-wide or per folder; Task 2's index follows.
  - (d) The `EmailTemplate` key prefix (`00X`, which Plan 52's tests use).
  - (e) How an unfiled template's `FolderId` reads (D79-09).
  - (f) Whether `textOnly` exists.
  - (g) Whether `*` is refused in a retrieve and with what message.
- [ ] **Step 3: The record:** sources with access dates and marks; D79-01…21; G79-01…18; "Decisions for the Director"; a "Tests" section that later tasks fill. Plan 52's record gets one line: G52-01 is closed for templates and attachments by Plan 79; sender types, threading tokens and `EmailTemplateId` stay open.
- [ ] **Step 4:** Update the OpenSpec change to any decision Steps 1–2 changed. Run `openspec validate plan-79-email-templates --strict` if the CLI is installed; otherwise say so in the commit.
- [ ] **Step 5:** Commit `docs(plan-79): record and OpenSpec change`; then `scripts/check-dco.sh upstream/main HEAD`.

### Task 2: Tables, the `EmailTemplate` object, the migration

**Files:**
- Create: `internal/migration/migrations/0039_email_templates.sql`, `internal/migration/email_templates_test.go`, `internal/metadata/seed_email_templates.go` (`emailTemplateObject()`)
- Modify:
  - `internal/migration/migrate.go`: manifest `{34, "email templates"}`.
  - `internal/metadata/seed_setup.go`: append the object.
  - `internal/platform/runtime_privileges.go`: both tables join `setupTables`, with the SELECT-only branch for `salescompel_records`, as `lead_statuses`.
  - `compat/schemafixture/main.go`: `tenant-counts` counts both tables.
  - `internal/metadata/seed_setup_test.go`: `TestSetupObjectsMatchSpec` gets `"EmailTemplate": {"00X", false, false, false}`.

**Schema:**
- `sc_setup.email_folders`:
  - Columns: `tenant_id text REFERENCES public.tenants(id) ON DELETE CASCADE`, `id varchar(18) CHECK (length(id)=18 AND left(id,3)='00l')`, `developer_name text NOT NULL`, `name varchar(80) NOT NULL`, `access_type text NOT NULL CHECK (access_type IN ('Public','PublicInternal','Shared','Hidden'))`, `public_folder_access text CHECK (public_folder_access IN ('ReadOnly','ReadWrite'))`, `modified_by text`, `modified_at timestamptz NOT NULL DEFAULT now()`.
  - Key and index: `PRIMARY KEY (tenant_id, id)`; unique index on `(tenant_id, lower(developer_name))`.
  - Internal IDs only; no sObject.
- `sc_setup.email_templates`:
  - Identity and folder: `tenant_id`, `id varchar(18) CHECK (… '00X')`, `folder_name text NOT NULL` (the folder's developer name or `unfiled$public`, written by deploy), `folder_id varchar(18) NOT NULL` (the catalog's `FolderId`: the folder row's `00l` ID, or the tenant's Organization `00D` ID for `unfiled$public`, D79-09), `email_folder_id varchar(18)` (the folder row's ID, null for `unfiled$public`; `CHECK (email_folder_id IS NULL OR email_folder_id = folder_id)`; `FOREIGN KEY (tenant_id, email_folder_id) REFERENCES sc_setup.email_folders`, no action, so a folder in use can't be deleted), `developer_name varchar(80) NOT NULL`, `name varchar(80) NOT NULL`.
  - Type and state: `template_type text NOT NULL CHECK (IN ('text','html','custom','visualforce'))`, `ui_type text NOT NULL DEFAULT 'Aloha' CHECK (IN ('Aloha','SFX','SFX_Sample'))`, `is_active boolean NOT NULL DEFAULT false`.
  - Content: `subject varchar(1000)`, `body text`, `html_value text`, `markup text`, `content bytea NOT NULL`.
  - Stored settings: `encoding text`, `description varchar(4000)`, `related_entity_type text`, `letterhead text`, `api_version numeric`, `has_attachments boolean NOT NULL DEFAULT false`.
  - Audit: `created_by`, `created_at`, `modified_by`, `modified_at`.
  - Unique index on `(tenant_id, lower(developer_name))`: `DeveloperName` is unique in the org (S3, Task 1).
- Both tables: owner `salescompel_owner`, RLS enabled and forced, one `tenant_isolation` policy with the expression of `runtime_privileges.go:20`, `GRANT SELECT TO salescompel_records`.
- `EmailTemplate` catalog (`Table: "email_templates"`, `Prefix: "00X"` (assumed; no source gives it), not createable, updateable or deletable):
  - Fields: `Id`, `Name`, `DeveloperName`, `FolderId` (Text 18, read-only, never null; no Folder object), `FolderName`, `TemplateType`, `UiType`, `IsActive`, `Subject`, `Body`, `HtmlValue`, `Markup`, `Encoding`, `Description`, `RelatedEntityType`, `ApiVersion`, `CreatedById`, `CreatedDate`, `LastModifiedById`, `LastModifiedDate`.
  - `content`, `email_folder_id`, `letterhead` and `has_attachments` are storage only.
  - Per tenant the migration inserts the same `sc_catalog` rows a new tenant gets, as 0015 does for `LeadStatus`.

- [ ] **Step 1: Failing tests** (pattern `flow_storage_test.go`: `up(ctx, p, manifest()[:33])`, seed, `Up`):
  - `TestEmailTemplatesUpgrade` (Review Focus 6). An upgraded tenant's `EmailTemplate` catalog rows equal a tenant seeded after `Up`, ignoring tenant IDs. A seeded legacy row is byte-identical after the upgrade, and no template row exists. The legacy row has type `EmailTemplate`, full name `F/T`, path `email/F/T.email`, and the HTML content bytes as content (D79-19).
  - `TestEmailTemplatesIsolation`: as `salescompel_records` with tenant T1, each table shows only T1's rows; an insert fails with 42501.
  - `TestEmailTemplateFolderInUse`: deleting a folder row that a template names fails with 23503.
  - `TestEmailTemplateChecks`: an unknown `template_type`, `ui_type`, `access_type` or `public_folder_access`, and an `email_folder_id` other than `folder_id`, fail with 23514; `Hidden` is accepted.
  - `TestEmailTemplateDeveloperNameUnique`: a second template with the same developer name in another folder, in any case, fails with 23505; another tenant may use it.
- [ ] **Step 2:** `go test -p 2 ./internal/migration -run 'EmailTemplate' -count=1`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Step 2 passes, and so do `./internal/platform -run 'RuntimeTables|Privilege'` and `./internal/metadata -run 'Seed|Setup|Email'`.
- [ ] **Step 5:** Checks; `risk-reviewer` (migration, metadata, privileges); commit `migration: email template and folder tables`; then `scripts/check-migrations.sh upstream/main HEAD`.

### Task 3: Skip `EmailTemplate` in load, extraction and reconciliation

**Files:**
- Modify: `internal/load/plan.go` (`skipObjects`), `internal/extract/objects.go` (`skipNames`), `internal/reconcile/reverse.go` (`neverExported`), as Plan 66 did for the flow views
- Create: tests beside each

- [ ] **Step 1: Failing tests:** `TestLoadPlanSkipsEmailTemplate`, `TestExtractSkipsEmailTemplate`, `TestReconcileSkipsEmailTemplate`.
- [ ] **Step 2:** `go test -p 2 ./internal/load ./internal/extract ./internal/reconcile -run 'EmailTemplate' -count=1`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Step 2 passes; the three packages pass unchanged.
- [ ] **Step 5:** Checks; commit `load, extract, reconcile: email templates move as metadata`.

### Task 4: Read access — templates, and files linked to an email

**Files:**
- Create: `internal/soql/sharing_email_templates.go`, tests `internal/soql/sharing_email_templates_test.go`, `internal/platform/email_template_object_test.go`, `internal/platform/email_linked_file_test.go`; `compat/clients/node/test/candidate-openapi-inventory-plan79.ts`
- Modify:
  - `internal/policy/permissions.go`: `setupObjectAccess` adds `EmailTemplate` to `everyone`.
  - `internal/soql/sharing.go`: `clause` sends `EmailTemplate` to the new clause before the setup-object default.
  - `internal/metadata/seed_files.go`: `resolvePolymorphic` adds `EmailMessage`, not `EmailMessageRelation`, to `targets`, with a comment naming D79-13. That adds it to `ContentDocumentLink.LinkedEntityId`, `Attachment.ParentId` and `ContentVersion.FirstPublishLocationId`.
  - OpenAPI: `api/candidate-openapi.yaml` gets `sobjects/EmailTemplate` describe and by-ID read (`x-source: assumed` until Task 1, then as recorded); schemas `EmailTemplateRead`, its attributes and projection; the name in the object-name patterns.
  - Node: `compat/clients/node/src/candidate-openapi-operations.ts` (beside `LeadStatus`).

**Behaviour** of the clause, at Read (D79-08):
- A template is admitted when `email_folder_id IS NULL OR EXISTS (SELECT 1 FROM sc_setup.email_folders f WHERE f.tenant_id = … AND f.id = email_folder_id AND f.access_type IN ('Public','PublicInternal'))`. `Shared` and `Hidden` folders admit nothing.
- View All Data and Modify All Data bypass it, as `Perms.Bypass` does for files.
- Edit and Delete admit nothing.

- [ ] **Step 1: Failing tests:**
  - `TestEmailTemplateVisibilityEveryPath` (Review Focus 2). Templates in a Public folder, a Shared folder, a Hidden folder and `unfiled$public`, in T1 and T2; the unfiled one's `FolderId` is T1's Organization ID. A standard user sees the Public and unfiled ones in SOQL, REST `GET sobjects/EmailTemplate/{id}`, Composite, Collections retrieve and a Bulk query job. Each path gives the Shared and Hidden ones as not found. View All Data sees all four; T2's never appear.
  - `TestEmailTemplateObjectReadOnly`: describe is queryable, not createable, updateable or deletable; create, update and delete through REST, Composite and Collections fail even with Modify All Data.
  - `TestEmailLinkedFileFailsClosed` (Review Focus 3, G79-12). A's ContentDocument is linked to A's logged EmailMessage (besides the link to A that every new document gets). B, a peer in A's role, reads that email through the Account (Public Read Only), and still can't read the file, its version or its link (a user above A reads A's files as A's manager, so the role hierarchy can't show it). A and a View All Data user can. The test documents the depth limit in a comment; it doesn't change it.
  - `TestLinkedEntityTargetsIncludeEmailMessage`: describe of `ContentDocumentLink.LinkedEntityId` lists EmailMessage, not EmailMessageRelation.
- [ ] **Step 2:** `go test -p 2 ./internal/soql ./internal/platform -run 'EmailTemplate|EmailLinkedFile|LinkedEntityTargets' -count=1`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Step 2 passes; `go test -p 2 ./internal/soql ./internal/policy -count=1` passes unchanged; the Node OpenAPI contract and inventory tests pass.
- [ ] **Step 5:** Checks; `risk-reviewer` (policy, soql, metadata); commit `access: read rules for email templates and files on emails`.

### Task 5: `internal/emailtemplate` — meta parse and merge

**Files:**
- Create: `internal/emailtemplate/{meta.go,merge.go}`, tests `meta_test.go`, `merge_test.go`, `testdata/{Text.email,Text.email-meta.xml,Html.email,Html.email-meta.xml,Folder-meta.xml}` (our own words)

**Interfaces** (standard library only):
- `type Meta struct{ Name, Subject, TextOnly, Type, UIType, Encoding, Description, Letterhead, RelatedEntityType, APIVersion string; Available, HasAttachments bool }`. `TextOnly` is S1's text body of an html or custom template.
  - `func ParseMeta(b []byte) (Meta, error)`: namespace optional, local names, as `internal/flow/parse.go`.
  - `Type` is required and must be one of S1's values.
  - `UIType` defaults to `Aloha`.
  - `HasAttachments` is true when `attachments` or `attachedDocuments` appear.
- `type Folder struct{ Name, AccessType, PublicFolderAccess string }`; `func ParseFolder(b []byte) (Folder, string, error)` also returns the root element name (`EmailFolder` or `EmailTemplateFolder`).
- `type Token struct{ Object, Field, Default string; Start, End int }`.
  - `func Tokens(s string) []Token`: `{!` … `}`. Object and field are split at the first dot. A second dot makes the field `""`. A comma starts the default, trimmed. A token without a closing brace is left as text.
- `func Merge(s string, value func(Token) string, escape func(string) string) string`: one pass over `Tokens(s)`. Each token is replaced with `escape(value(t))`, or `escape(t.Default)` when the value is `""`. Text that values bring in is never scanned.
- `func SubjectSafe(v string) string`: CR and LF become spaces.

- [ ] **Step 1: Failing tests:**
  - `TestParseEmailTemplateMeta`: each testdata file gives the expected `Meta` (the HTML one with a `textOnly`); no namespace parses equal; a missing or unknown `type` is an error.
  - `TestParseEmailFolder`: Public and Shared folders; an `EmailTemplateFolder` root is reported as such.
  - `TestMergeTokens`: `{!Contact.FirstName}`, `{!contact.firstname}`, `{! Contact.FirstName , Friend }`, `{!Contact.Account.Name}` (field `""`), `{!Contact.FirstName` (text), `{{{Recipient.FirstName}}}` (no token), two tokens next to each other.
  - `TestMergeDefaults`: a blank value uses the default; no default gives `""`.
  - `TestMergeSinglePass` (Review Focus 4): a value `{!User.Email}` comes out as `{!User.Email}`.
  - `TestMergeEscapes` (Review Focus 4): with `html.EscapeString`, `<script>` comes out escaped; `SubjectSafe("a\r\nBcc: x")` has no CR or LF.
  - `FuzzMergeTokens`: `Tokens` never panics, and every `Start`/`End` lies within the input.
- [ ] **Step 2:** `go test -p 2 ./internal/emailtemplate -count=1`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Step 2 passes. Checks. Commit `emailtemplate: parse template metadata and merge Classic merge fields`.

### Task 6: One content/meta pairing helper (move first)

**Files:**
- Create: `internal/mdapi/content_pairs.go`, test `content_pairs_test.go`
- Modify: `internal/dryrun/code.go` (`SplitCode` calls the helper with `codeDirs`; behaviour unchanged)

**Interface:** `func ContentPairs(names []string, files map[string][]byte, dirs map[string]string) (pairs []ContentPair, used map[string]bool)`.
- `type ContentPair struct{ Dir, FullName, Content, Meta string }`. `FullName` is the path below the directory without the content extension (`F/T` for `email/F/T.email`).
- `used` names both files of every pair.
- The loop is today's `SplitCode` pairing, moved, so the dry run and the deploy pair files the same way.

- [ ] **Step 1:** `TestContentPairs` (pairs, a lone content file, a lone meta, nested names); `go test -p 2 ./internal/dryrun -count=1` passes before the change.
- [ ] **Step 2:** Move the loop; `git diff --color-moved` shows a move plus the call.
- [ ] **Step 3:** `go test -p 2 ./internal/mdapi ./internal/dryrun -count=1` passes with no dry-run test changed.
- [ ] **Step 4:** Checks; commit `mdapi: share the content and meta pairing with the dry run`.

### Task 7: Metadata API — split and deploy

**Files:**
- Create: `internal/mdapi/split_email.go`, test `split_email_test.go`; `internal/metadeploy/email_templates.go`, test `email_templates_deploy_test.go`; `internal/metadeploy/testdata/email_sf_package.xml`
- Modify:
  - `internal/mdapi/split.go`: hand `email/` entries to `splitEmail`, which uses `ContentPairs`, before the XML parse.
  - `internal/metadeploy/engine.go`: `RegisterApplier("EmailTemplate", …)` and `("EmailFolder", …)`; for deploys, folders rank before templates.
  - `internal/metadeploy/manifest.go`: an `EmailFolder` or `EmailTemplateFolder` component is included when its name is a member of `EmailTemplate`, or of its own type (D79-10).
  - `validate.go`: no `op.xml` remainder for both types, as for `Flow`.

**Behaviour:**
- **Split.** A pair `email/<F>/<T>.email` + `-meta.xml` is one `EmailTemplate` component. Its `FullName` is `F/T`, its `FileName` the content path, and its `Node` the parsed meta. A folder companion file (`email/<F>-meta.xml` or `email/<F>.emailFolder-meta.xml`, D79-10) is one component whose type is its root element (`EmailFolder` or `EmailTemplateFolder`) and whose `FileName` is the path as deployed. Half a pair is a failure message on the file present. A template path with more than one folder level is a failure ("Nested email folders aren't supported.").
- **Deploy `EmailTemplate`.**
  - Validate parses the meta (`emailtemplate.ParseMeta`; a failure is `failure(c, …)`) and resolves the folder from the deploy or the table.
  - Apply, inside `metadata.OwnerTx`: `storeBytes` for the meta under `(EmailTemplate, F/T)`, which replaces a legacy row (D79-19). Then an upsert of the template row by developer name, keeping its ID.
  - The row gets `is_active` from `available` and `content` as the bytes. `body`, `html_value` or `markup` come from the content by type: `text` → `body`; `html` and `custom` → `html_value`, and `textOnly` → `body`; `visualforce` → `markup`; SFX → `html_value`. `folder_id` is the folder row's ID, or the tenant's Organization ID for `unfiled$public` (D79-09). A developer name used by a template in another folder fails as a component (D79-10).
  - It adds `Info` for a sendable template. Visualforce, Lightning, a letterhead or template attachments each add a `Warning` naming what is not sent.
- **Deploy `EmailFolder`.** Store bytes; upsert the folder row. `EmailTemplateFolder` stays on today's stored path.

- [ ] **Step 1: Failing tests:**
  - `TestSplitEmailPairs` (mdapi): pairs, half pairs, a folder file under both names, a nested path; non-email directories unchanged.
  - `TestDeployEmailTemplates`: a folder, text and HTML templates and an unfiled one. The package.xml lists `F` and `F/T` under `EmailTemplate`, as `testdata/email_sf_package.xml` (the `sf` client's shape, confirmed in Task 1). Rows and the `EmailTemplate` SOQL fields are as expected; a redeploy keeps IDs.
  - `TestDeployEmailFolderOwnType`: a package.xml with an `EmailFolder` types entry deploys the same.
  - `TestDeployEmailTemplateWarnings`: Visualforce, Lightning, letterhead and attachments each give their `Warning`; `success` stays true.
  - `TestDeployEmailTemplateMissingFolder`, `TestDeployEmailTemplateHalfPair`, `TestDeployEmailTemplateNameTaken`: each fails as a component.
  - `TestDeployEmailTemplateTextOnly`: an HTML template's `textOnly` reads as `Body`; the unfiled one's `FolderId` is the Organization ID.
  - `TestDeployEmailTemplateReplacesLegacyRow`: the legacy row of D79-19 is replaced by the meta bytes.
  - `TestDeployEmailTemplateTenantIsolation`.
- [ ] **Step 2:** `go test -p 2 ./internal/mdapi ./internal/metadeploy -run 'Email' -count=1`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Step 2 passes; `go test -p 2 ./internal/mdapi ./internal/metadeploy -count=1` passes unchanged.
- [ ] **Step 5:** Checks; commit `metadeploy: deploy email templates and folders`.

### Task 8: Metadata API — retrieve, list, describe, destructive changes

**Files:**
- Create: `internal/metadeploy/email_templates_retrieve.go`, tests `email_templates_retrieve_test.go`, `email_templates_upgrade_test.go`
- Modify:
  - `destructive.go`: cases before the fallback; destructive ranks put templates before folders.
  - `list.go`: `EmailTemplate` with `folder`; `EmailFolder`; legacy rows skipped.
  - `retrieve.go`: no `*` for `EmailTemplate`; a template emits two files; a folder member under `EmailTemplate` emits its companion file; legacy rows skipped.
  - `generate.go`: a branch before the `metadata_components` read.
  - `describe.go`: `EmailTemplate` with `email`/`email`, `InFolder` and `MetaFile` true.

- [ ] **Step 1: Failing tests:**
  - `TestRetrieveEmailTemplateBytes` (Review Focus 5): text, HTML, Visualforce and Lightning templates, plus the folder, through the `sf`-shaped package.xml. All files are byte-identical, and the folder file comes back under the name it was deployed with. `*` selects no template, while a named member does.
  - `TestListMetadataEmailTemplates`: by folder and `unfiled$public`; a legacy row is not listed.
  - `TestDescribeListsEmailTemplate`.
  - `TestDestructiveEmailTemplatesBeforeFolder`: one destructive package removing a folder and its templates succeeds. A folder that still holds templates is refused.
  - `TestEmailTemplatesUpgradeEqualsFresh` (Review Focus 6). Tenant U carries today's legacy shape: the `F/T` row holding HTML content, no row for the plain-text template, and no meta row. Tenant N is fresh. Both deploy the fixture. Their template rows, folder rows, list and retrieve results are equal, ignoring IDs and timestamps.
- [ ] **Step 2:** `go test -p 2 ./internal/metadeploy -run 'EmailTemplate|EmailFolder' -count=1`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Step 2 passes; `go test -p 2 ./internal/metadeploy -count=1` passes unchanged.
- [ ] **Step 5:** Checks; commit `metadeploy: retrieve, list and delete email templates`.

### Task 9: Merge as the sender

**Files:**
- Create: `internal/platform/email_merge.go`, test `email_merge_test.go`

**Interface:** `type mergedEmail struct{ Subject, Text, HTML string }`; `func (s *Store) mergeTemplate(ctx, p Principal, templateID, recipientID, relatedID string) (mergedEmail, *actionError)`, inside the caller's records transaction.
1. The template comes from `SELECT Id, TemplateType, UiType, IsActive, Subject, Body, HtmlValue FROM EmailTemplate WHERE Id = '<normalized>'` through `tx.Query`, so D79-08 applies. No row, or `IsActive` false: O52's not-found error.
2. Visualforce and Lightning are refused (D79-05).
3. The tokens of the subject, the text source (`Body`, else `stripTags(HtmlValue)`) and the HTML are grouped by source (D79-02).
4. Per source record, one query `SELECT Id, <fields> FROM <Object> WHERE Id = '<id>'` over the fields that exist and that `p.Perms.FieldRead` allows. A recipient or related record without a row refuses (D79-03).
5. Parents: the lookup's value from that query, if the lookup is readable, then the same query on the parent; no row merges blank.
6. `User` reads the sender's row through SOQL; `Organization` merges blank.
7. Values are formatted (D79-04), then `Merge`: `html.EscapeString` for HTML, no escaping for the text part, and `SubjectSafe` for the subject.

- [ ] **Step 1: Failing tests** (users A admin, B standard with a permission set hiding `Contact.Phone`; Private org-wide default on Contact and Account):
  - `TestMergeSources`: recipient Contact with `relatedRecordId` Opportunity on another Account. The template uses `{!Contact.FirstName}`, `{!Opportunity.Name}`, `{!Account.Name}` (the Contact's account, D79-02; the Opportunity's when the Contact has none), `{!Contact.CreatedDate}` (date only, D79-04), `{!User.FirstName}`, `{!Organization.Name}` (blank), `{!Case.Subject}` (blank) and `{!Receiving_User.FirstName}` (blank).
  - `TestMergeHiddenFieldBlank`, `TestMergeHiddenRecordRefused`, `TestMergeHiddenParentBlank` (Review Focus 1).
  - `TestMergeLookupHiddenParentBlank`: FLS hides `Contact.AccountId`.
  - `TestMergeValuesFormatted`: date, datetime, checkbox, currency, null.
  - `TestMergeTemplateNotFound`: missing, inactive, other tenant, Shared folder for B; each gives O52's message.
  - `TestMergeTenantIsolation`.
  - `TestMergeSOQLFromCatalog`: a template token `{!Contact.Name) FROM User --}` reaches no query; the field is unknown and merges blank.
- [ ] **Step 2:** `go test -p 2 ./internal/platform -run 'Merge' -count=1`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Step 2 passes. Checks. Commit `platform: merge email templates as the sender`.

### Task 10: `emailSimple` with `emailTemplateId`

**Files:**
- Create: test `internal/platform/email_template_send_test.go`
- Modify:
  - `internal/platform/email_inputs.go`: `TemplateID` on `emailInput`; the template refusal is replaced by D79-06's checks; subject and body are required only without a template; the descriptions of `emailTemplateId`, `attachmentId` and `attachmentIdCollection` lose "Not supported".
  - `internal/platform/email_send.go`: `emailMessage` takes `mergeTemplate`'s parts when `TemplateID` is set.
  - `internal/platform/email_inputs_test.go`: the "template" row, after the Director's word (Decisions for the Director, 2).
  - `api/candidate-openapi.yaml`: the `emailSimple` input descriptions.

- [ ] **Step 1: Failing tests:**
  - `TestTemplateSendText`, `TestTemplateSendHTML`: the transport and the logged EmailMessage get the merged subject and parts, and the Task's description gets the merged text.
  - `TestTemplateTextPartUnescaped` (Review Focus 4): a Contact name `Tom & <Jerry>` is `Tom &amp; &lt;Jerry&gt;` in the HTML part and `Tom & <Jerry>` in the text part, for an HTML template with and without `Body`.
  - `TestTemplateIgnoresSubjectBody`, `TestTemplateNeedsRecipient`.
  - `TestTemplateRecipientAddressed` (D79-06): with only `recipientId`, the Contact's email is the To address; listed again in `emailAddresses` in another case, it is sent once; hidden by FLS or blank, with no address inputs, the input fails as D52-03.
  - `TestTemplateSubjectCut`: a merged subject of 300 characters is sent as its first 230.
  - `TestTemplateNotFoundRefused`: O52's message; the allowance is refunded.
  - `TestTemplateVisualforceRefused`, `TestTemplateLightningRefused`.
  - `TestTemplateSubjectNoHeaderInjection` (Review Focus 4).
  - `TestTemplateSendRespectsSenderAccess` (Review Focus 1, through the action as B).
  - The rewritten "template" row of `TestParseEmailInputRules`: a template ID without a recipient gives `REQUIRED_FIELD_MISSING`.
- [ ] **Step 2:** `go test -p 2 ./internal/platform -run 'Template|ParseEmailInput|EmailSimple' -count=1`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Step 2 passes; `go test -p 2 ./internal/platform -run 'Email' -count=1` passes.
- [ ] **Step 5:** Checks; commit `platform: send emailSimple with an email template`.

### Task 11: Attachments — MIME, send and log

**Files:**
- Create: `internal/mail/attach.go`, test `internal/mail/attach_test.go`; `internal/platform/email_attachments.go`, test `email_attachments_test.go`
- Modify:
  - `internal/mail/message.go`: `Attachments []Attachment`; `Bytes` writes `multipart/mixed` around today's body when there are attachments; `Validate` checks them.
  - `internal/platform/email_inputs.go`: `Attachments []string`, deduplicated; the attachment refusal goes.
  - `email_send.go`: resolve before the send.
  - `email_log.go`: the Task's `Attachment:` line; owned files linked; `records.WithSentAttachments`.
  - `internal/records/email_message.go`: `WithSentAttachments(ctx)` lets the EmailMessage create set `has_attachment`; nothing else can.
  - The "attachment" rows of `email_inputs_test.go`, after the Director's word.

**Behaviour:**
- **MIME.** `type Attachment struct{ Name, ContentType string; Data []byte }`. Each is a base64 part with `Content-Disposition: attachment` and the file name written by `mime.FormatMediaType`. A name with CR or LF is refused by `Validate`. `ContentType` is `mime.TypeByExtension`, else `application/octet-stream`.
- **Resolve (D79-11).** Only `068` IDs are accepted. Each is read through `tx.Read("ContentVersion", id, "Id", "Title", "PathOnClient", "ContentDocumentId")` as the sender, and its document's `OwnerId` through `tx.Read("ContentDocument", …)`; any failure is O52's cross-reference error. `tx.BlobRef` and `records.OpenBlob` give the bytes, and the running total stops at 25 MiB (D79-12).
- **Log (D79-13).** After the EmailMessage is created, one `ContentDocumentLink` per distinct ContentDocument the sender owns, through `tx.Create` as the sender.

- [ ] **Step 1: Failing tests:**
  - `TestMessageWithAttachments` (mail): parse the bytes back with `net/mail` and `mime/multipart`, and find the text, the alternative part and two attachments with their bytes.
  - `TestMessageWithoutAttachmentsUnchanged` (mail): today's bytes exactly.
  - `TestAttachmentHeaderSafe` (mail, Review Focus 4): quotes, non-ASCII and CR/LF in names.
  - `TestEmailAttachmentsSent`: two ContentVersions reach the transport with names and bytes.
  - `TestEmailAttachmentsLogged`: `HasAttachment` true; one link per document; the Task line.
  - `TestEmailAttachmentNotOwnedNotLinked` (Review Focus 3). C owns a file linked to an Account that B can read. B's logged send carries the file and lists it in the Task line, with `HasAttachment` true. No link to the email is created, and no system-write marker is used: the test checks that the link count is unchanged.
  - `TestEmailAttachmentHiddenRefused` (Review Focus 3): B's unreadable file, a missing ID, another tenant's ID, and a `069`, `00P` or `015` ID each give O52's error; nothing is sent; the allowance is refunded.
  - `TestEmailAttachmentLimits`: 11 files; 25 MiB plus one byte.
  - `TestEmailAttachmentUnlogged`: sent; no link is created.
  - `TestHasAttachmentNotWritable`: a REST create of EmailMessage with `HasAttachment` true is refused as before.
- [ ] **Step 2:** `go test -p 2 ./internal/mail ./internal/platform ./internal/records -run 'Attachment|ParseEmailInput' -count=1`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Step 2 passes; `go test -p 2 ./internal/mail -count=1` and `./internal/platform -run 'Email'` pass.
- [ ] **Step 5:** Checks; `risk-reviewer` (records); commit `email: send attachments and link them to the logged email`.

### Task 12: The dialog — templates and attachments

**Files:**
- Create: `web/src/records/{EmailTemplatePicker.vue,EmailAttachments.vue,email-template-state.ts,email-attachments-state.ts}`, tests `web/test/email-template.test.ts`, `web/test/email-attachments.test.ts`
- Modify: `web/src/records/EmailDialog.vue`, `web/src/records/email-state.ts` (`templateId` and `attachmentIds` on `EmailForm`; the input carries `emailTemplateId` and no subject or body when set, and `attachmentIdCollection`), `locales/messages/{en_US,de,fr,iw,pt_BR}.json`

**Behaviour** (D79-14, D79-16, `docs/ui-ux.md`):
- **Templates.** On Contact and Lead pages a "Template" select lists `SELECT Id, Name, FolderName, Subject FROM EmailTemplate WHERE IsActive = true AND UiType = 'Aloha' AND TemplateType IN ('text','html','custom') ORDER BY FolderName, Name`. Choosing one replaces the subject and body inputs with the template's name and unmerged subject, as text. "Remove template" restores them.
- **Record files.** "Files on this record" lists `ContentDocumentLink` → `ContentDocument.LatestPublishedVersionId`, as `notes-state.ts` reads them, each with a checkbox.
- **Uploads.** "Attach a file" reads the file, refuses one over the REST limit with a message, creates a `ContentVersion` through `api()` (JSON, base64), and adds it.
- **The list.** It shows titles and sizes with remove buttons. The dialog refuses an 11th file and a total over 25 MiB before sending. Progress and errors are announced in an `aria-live` region.

- [ ] **Step 1: Failing unit tests:**
  - The picker appears on Contact and Lead, not on Account; choose and remove a template.
  - The send input has `emailTemplateId` and no subject or body.
  - A `<b>` in a template subject shows as text.
  - Record files are listed, selected and removed.
  - An upload adds an item; a file over the limit is refused before upload.
  - The 10-file and 25 MiB limits.
  - The input carries the IDs.
  - Every new key exists in all five locales.
- [ ] **Step 2:** `npm test` in `web/`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `npm test` and `npm run build` in `web/`. Expected: PASS.
- [ ] **Step 5:** Checks; commit `web: email templates and attachments in the email dialog`.

### Task 13: Dry run

**Files:**
- Create: `internal/dryrun/email_templates.go`, test `internal/dryrun/email_templates_test.go`
- Modify:
  - `internal/dryrun/rules.go`: `EmailTemplate` and `EmailFolder` leave the `presentation-stored` list; new rows come before it.
  - `internal/dryrun/codes.go`: the new codes.
  - `internal/demand/map.json`: the warning codes join `ignored`, and `TestMapCoversEveryCode` passes.
  - `docs/migration/dry-run-codes.md`.
  - `compat/fixtures/plan-44/types/{EmailTemplate,EmailFolder}/expected.json`, only after the Director's word.

**Rules** (the node is the `-meta.xml` that `SplitCode` already pairs):

| Type and condition | Class / Severity | Code |
|---|---|---|
| `EmailTemplate`, `type` visualforce or `uiType` SFX/SFX_Sample | StoredNotEnforced / Warning | `email-template-not-sent` |
| `EmailTemplate` with `letterhead`, `attachments` or `attachedDocuments` | Supported / Warning | `email-template-partial` |
| `EmailTemplate`, other | Supported / Info | `email-template-supported` |
| `EmailFolder`, `accessType` Shared or Hidden | Supported / Warning | `email-folder-admins-only` |
| `EmailFolder`, other | Supported / Info | `email-folder-supported` |

- [ ] **Step 1: Failing tests:** one per row; `TestKnownTypesCovered`; `go test -p 2 ./internal/demand -run TestMapCoversEveryCode -count=1`.
- [ ] **Step 2:** `go test -p 2 ./internal/dryrun -run 'EmailTemplate|EmailFolder|KnownTypes' -count=1`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `go test -p 2 ./internal/dryrun ./internal/demand -count=1`. Expected: PASS, the fixture tests included once the Director has decided.
- [ ] **Step 5:** Checks; commit `dryrun: report email templates and folders by what is sent`.

### Task 14: Client and browser coverage

**Files:**
- Create:
  - Node: `compat/clients/node/src/candidate-email-template-steps.ts`, `compat/clients/node/test/candidate-email-template-steps.test.ts`.
  - Fixtures: `compat/fixtures/plan-79/{package.xml,email/P79Public-meta.xml,email/P79Public/P79Text.email(-meta.xml),email/P79Public/P79Html.email(-meta.xml),email/P79Shared-meta.xml,email/P79Shared/P79Hidden.email(-meta.xml)}`, our own words; package.xml in the `sf` client's shape.
  - Browser: `web/test/email-template.spec.ts` (Playwright, CI only).
- Modify:
  - `compat/clients/node/src/candidate-email.ts`: run the steps after the email journey.
  - `compat/clients/node/src/candidate-email-support.ts`: `refusedInputs`' three cases, after the Director's word.
  - `compat/clients/node/test/candidate-acceptance-contract.test.ts` and `src/candidate-acceptance-contract.ts`: the step names.
  - `compat/clients/node/src/candidate-acceptance-browser-coverage.ts`: "email template journey en_US".
  - `compat/clients/python/probe.py`.

- [ ] **Step 1:** Node steps, with names unique to the run:
  - `email-template/deploy-retrieve`: `sf` deploys the fixture; the retrieve is byte for byte; `SELECT Name, FolderName, TemplateType FROM EmailTemplate` shows the three templates for the admin.
  - `email-template/visibility`: a standard user created as `candidate-permissions.ts` does sees `P79Text` and not `P79Hidden`.
  - `email-template/send`: JSforce `emailSimple` with `P79Text`, a Contact and its Account. The run's SMTP sink holds the merged subject and body.
  - `email-template/attachments`: a ContentVersion created by REST is sent with `attachmentIdCollection`. The sink message has the part, and `ContentDocumentLink` links it to the EmailMessage with `HasAttachment` true.
  - `email-template/fls`: as the standard user with `Contact.Phone` hidden, `{!Contact.Phone, none}` arrives as `none`.
  - Cleanup: delete the emails, files and records; destructive-deploy the templates and folders.
- [ ] **Step 2:** Python probe: simple-salesforce queries `EmailTemplate` and sends `P79Text` with `logEmailOnSend`, reading back `EmailMessage.Subject`.
- [ ] **Step 3:** Playwright journey (deploy as `flows.spec.ts` does): on a Contact, pick `P79Text`, attach one of the record's files and send. Activity History shows the merged subject, and the sink message has the attachment.
- [ ] **Step 4:** Node `npm run typecheck`, `npm run format:check`, `node --import tsx --test test/candidate-email-template-steps.test.ts` and the contract test. Commit `compat: email template acceptance steps and browser journey`.

### Task 15: Documentation and final review

**Files:**
- `docs/compat/plan-79-email-templates.md`: final decisions, deviations met while building, the test list, and an operator note. The note covers: templates arrive by Metadata API; Shared and Hidden folders are admin-only; redeploy templates stored before this plan; uploads from the dialog are limited to about 750 KB; large attachments and the 15-second request bound (Plan 52, "Time limits").
- `docs/compat/plan-52-activity-email.md`: G52-01 narrowed.
- `docs/compatibility.md`:
  - "What works": Classic templates and attachments.
  - "Stored, not enforced": Lightning and Visualforce templates, letterheads, template attachments, folder sharing.
  - "Gaps you're likely to hit": G79-05, G79-06, G79-11, G79-12, G79-14.
  - The "Email beyond single messages" bullet is narrowed to mass email (Plan 80).
- `docs/paths/README.md`: Plan 79 status line.
- `openspec/changes/plan-79-email-templates/tasks.md`: ticked.

- [ ] **Step 1:** Update the docs. `docs/compatibility.md` says plainly that a merge shows only what the sender can read, and that a template in a Shared or Hidden folder is visible to administrators only.
- [ ] **Step 2:** Whole-branch review by strong models, split by area (migration, access and metadeploy; platform merge, send and attachments; web, clients and docs); fold in the must-fix items.
- [ ] **Step 3:** Every check of the Global Constraints, then `npm --prefix compat/clients/node run check`. Commit `docs(plan-79): record, compatibility page and paths`. Then push `plan-79-email-templates` to the fork; the pull request says `Closes #141`, and CI runs the acceptance.
