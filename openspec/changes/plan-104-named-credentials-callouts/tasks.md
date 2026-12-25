# Tasks: plan-104-named-credentials-callouts

See the [implementation plan](../../../docs/superpowers/plans/2026-12-24-plan-104-named-credentials-callouts.md).

- [x] Write the compatibility record and this change.
- [x] Make room in `migrate.go` (move only).
- [x] Add the credential tables, their privileges and the identity transaction helper.
- [x] Parse operator keys and seal secrets with AES-256-GCM.
- [x] Add `$Credential`, Blob, BLOB and BASE64ENCODE for header formulas.
- [x] Parse and refuse credential metadata.
- [x] Deploy and delete the two credential types.
- [x] Generate retrieve and export, and classify the types in the dry run.
- [x] Check principal access.
- [ ] Convert rows stored before this change.
- [ ] Rotate the operator keys.
- [ ] Add the callout address rule, dialer and transport.
- [ ] Send callout requests through a credential.
- [ ] Add the Setup endpoints.
- [ ] Add the Setup page.
- [ ] Cover the features with the clients and the browser.
- [ ] The flow HTTP Callout action, after the answer on #200.
