# Tasks: plan-79-email-templates

See the [implementation plan](../../../docs/superpowers/plans/2026-12-18-plan-79-email-templates.md).

- [ ] Write the compatibility record and this change.
- [ ] Add the email folder and template tables and the `EmailTemplate` object.
- [ ] Skip `EmailTemplate` in load, extraction and reconciliation.
- [ ] Add the read rule for templates and make `EmailMessage` a parent of files.
- [ ] Add the `internal/emailtemplate` package: template metadata and Classic merge fields.
- [ ] Share the content and meta pairing between the Metadata API and the dry run.
- [ ] Deploy email templates and folders through the Metadata API.
- [ ] Retrieve, list, describe and delete email templates and folders.
- [ ] Merge templates as the sender.
- [ ] Send `emailSimple` with `emailTemplateId`.
- [ ] Send attachments and link them to the logged email.
- [ ] Add templates and attachments to the app's email dialog.
- [ ] Report email templates and folders in the dry run by what is sent.
- [ ] Add the client and browser coverage.
- [ ] Finish the record, the compatibility page and the paths, and close the change.
