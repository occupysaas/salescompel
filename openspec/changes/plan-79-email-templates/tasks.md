# Tasks: plan-79-email-templates

See the [implementation plan](../../../docs/superpowers/plans/2026-12-18-plan-79-email-templates.md).

- [x] Write the compatibility record and this change.
- [x] Add the email folder and template tables and the `EmailTemplate` object.
- [x] Skip `EmailTemplate` in load, extraction and reconciliation.
- [x] Add the read rule for templates and make `EmailMessage` a parent of files.
- [x] Add the `internal/emailtemplate` package: template metadata and Classic merge fields.
- [x] Share the content and meta pairing between the Metadata API and the dry run.
- [x] Deploy email templates and folders through the Metadata API.
- [x] Retrieve, list, describe and delete email templates and folders.
- [x] Merge templates as the sender.
- [x] Send `emailSimple` with `emailTemplateId`.
- [x] Send attachments and link them to the logged email.
- [x] Add templates and attachments to the app's email dialog.
- [x] Report email templates and folders in the dry run by what is sent.
- [x] Add the client and browser coverage.
- [ ] Finish the record, the compatibility page and the paths, and close the change.
  - [x] Update the record, the compatibility page, Plan 52's record and the paths.
  - [ ] Whole-branch review.
  - [ ] Run every check and push the branch.
