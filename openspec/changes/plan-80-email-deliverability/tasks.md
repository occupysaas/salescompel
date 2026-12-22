# Tasks: plan-80-email-deliverability

See the [implementation plan](../../../docs/superpowers/plans/2026-12-21-plan-80-email-deliverability.md).

- [x] Write the compatibility record and this change.
- [x] Add the settings, token and list email tables and the Contact and Lead fields.
- [x] Enforce the access level on every send path, at queue time and at delivery.
- [x] Read and set the access level through an endpoint.
- [x] Add one-time return addresses and tell uncertain send failures apart.
- [x] Parse delivery status reports.
- [x] Mark bounced emails, Contacts and Leads.
- [x] Poll the bounce mailbox over POP3.
- [x] Count list email against its own daily limit.
- [x] Create and read list emails.
- [x] Prepare and deliver list emails at most once per person.
- [x] Add the Setup page and the bounce warning.
- [x] Add list selection, the list email dialog and its status page.
- [x] Cover the features with JSforce, simple-salesforce and the browser.
- [x] Update the documentation and finish the review.
