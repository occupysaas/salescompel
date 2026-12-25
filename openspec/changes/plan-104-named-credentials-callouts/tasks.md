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
- [x] Convert rows stored before this change.
- [x] Rotate the operator keys.
- [x] Add the callout address rule, dialer and transport.
- [x] Send callout requests through a credential.
- [x] Add the Setup endpoints.
- [x] Add the Setup page.
- [x] Cover the features with the clients and the browser.
- [ ] The flow HTTP Callout action, after the answer on #200 (a later pull request).
- [x] Write the documentation and run the final review.
