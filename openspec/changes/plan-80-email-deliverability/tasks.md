# Tasks: plan-80-email-deliverability

See the [implementation plan](../../../docs/superpowers/plans/2026-12-21-plan-80-email-deliverability.md).

- [x] Write the compatibility record and this change.
- [ ] Add the settings, token and list email tables and the Contact and Lead fields.
- [ ] Enforce the access level on every send path, at queue time and at delivery.
- [ ] Read and set the access level through an endpoint.
- [ ] Add one-time return addresses and tell uncertain send failures apart.
- [ ] Parse delivery status reports.
- [ ] Mark bounced emails, Contacts and Leads.
- [ ] Poll the bounce mailbox over POP3.
- [ ] Count list email against its own daily limit.
- [ ] Create and read list emails.
- [ ] Prepare and deliver list emails at most once per person.
- [ ] Add the Setup page and the bounce warning.
- [ ] Add list selection, the list email dialog and its status page.
- [ ] Cover the features with JSforce, simple-salesforce and the browser.
- [ ] Update the documentation and finish the review.
