# Change: plan-79-email-templates

## Why

Plan 52 sends single plain emails. `emailSimple` refuses `emailTemplateId` and attachment IDs, and the app's dialog has neither. Deployed or imported email templates are stored and do nothing (G52-01). Teams send the same messages again and again, often with a file, so Classic templates must merge and send. A merge must never show what the sender can't read.

## What Changes

- **Storage.** Parse Classic email templates and email folders into two setup tables. Templates are served as the read-only `EmailTemplate` object; folders are internal and give `FolderName`. One read rule applies on every path: public and unfiled templates for every API user, `Shared` and `Hidden` folders for View All Data and Modify All Data only.
- **Metadata API.** Deploy, retrieve, list and delete the `email/` content-and-meta pairs, byte for byte, with folder members listed under `EmailTemplate` or under `EmailFolder`.
- **Merge.** Merge `{!Object.Field}` fields from the recipient, the related record, one parent (the recipient's first) and the sender, through SOQL as the sender, in one pass. A field hidden by field-level security merges blank, and a hidden recipient or related record refuses the send.
- **Sending.** Send templates and ContentVersion attachments through `emailSimple`; with a template the recipient's email is addressed. A logged email links the attached files the sender owns.
- **App.** Add a template picker and an attachment list (the record's files and REST uploads) to the dialog.
- **Dry run.** Report templates and folders by what is sent.

The [compatibility record](../../../docs/compat/plan-79-email-templates.md) holds the sources, decisions D79-01…21 and gaps G79-01…18.

## Capabilities

### New Capabilities

- `email-templates` stores Classic email templates and folders, merges them as the sending user and sends them with attachments through `emailSimple` and the app.

## Impact

- **Storage:** a migration (`email_folders`, `email_templates`, the `EmailTemplate` object) and the `internal/emailtemplate` package.
- **Access:** read rules in `internal/policy` and `internal/soql`; `EmailMessage` becomes a parent of files.
- **Metadata API:** a content-pairing helper shared by `internal/mdapi` and the dry run; deploy, retrieve, list and delete in `internal/metadeploy`.
- **Sending:** attachments in `internal/mail`; merge, send and log in `internal/platform`; a narrow `HasAttachment` option in `internal/records`.
- **Also:** skip lists for load, extract and reconcile; the dialog; dry-run rules; client coverage; the API description.

Out of scope:
- Lightning and Visualforce templates beyond storage; letterheads; template attachments; folder sharing.
- The `Folder` object; REST writes and an editor for templates.
- `{!Organization.…}` merge fields; `EmailMessage.EmailTemplateId`; a preview endpoint; an upload endpoint.
- Attachment, ContentDocument and Document IDs as attachments.
- Mass email (Plan 80).
