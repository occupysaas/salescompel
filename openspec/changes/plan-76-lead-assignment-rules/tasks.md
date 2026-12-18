# Tasks: plan-76-lead-assignment-rules

See the [implementation plan](../../../docs/superpowers/plans/2026-12-17-plan-76-lead-assignment-rules.md).

- [x] Write the compatibility record and this change.
  The release-notes review is pending until Task 12.
- [x] Add the assignment rule tables, the `AssignmentRule` object and the migration of stored Lead files.
- [x] Add the `internal/assignment` package: parse, boolean filters and storage.
- [x] Deploy, check, destructively delete and retrieve Lead assignment rules.
- [x] Run the active Lead assignment rule after the after triggers.
- [x] Honor `Sforce-Auto-Assign` and serve the `AssignmentRule` object on the API.
- [x] Validate and apply `assignmentRuleId` in Bulk API 2.0.
- [x] Serve `candidate/assignmentRules` and the layout checkbox flags.
- [x] Add Setup → Assignment rules and the Lead form checkbox.
- [x] Report Lead assignment rules in the dry run by what runs.
- [x] Add the client and browser coverage.
- [ ] Finish the record, the compatibility page and the paths, and close the change.
  - [x] Update the record, the compatibility page, the paths and the Plan 32 record.
  - [ ] Whole-branch review, every local check and the push.
