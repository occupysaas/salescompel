# Change: plan-76-lead-assignment-rules

## Why

A deployed `Lead.assignmentRules` file is one stored row today: no rule runs, the `Sforce-Auto-Assign` header and the Bulk `assignmentRuleId` are ignored, and nothing tells an administrator that leads keep their creator as owner. Orgs moving to SalesCompel rely on lead assignment, so the active Lead rule must run where Salesforce runs it, and a rule SalesCompel can't run must never look active.

## What Changes

Parse the Lead file into two setup tables and serve them as the read-only `AssignmentRule` object. Deploy, retrieve and destructively delete the file, activating a declared-active rule only when the support check passes and naming each reason in a `Warning` otherwise. Run the active rule in the `assignment-rules` stage after the after triggers, changing the owner through a system-mode resave. Honor `Sforce-Auto-Assign` on every REST-family write and `assignmentRuleId` on Bulk API 2.0 Lead jobs. Add Setup → Assignment rules, the Lead form's assign checkbox and the dry-run reasons. The [compatibility record](../../../docs/compat/plan-76-lead-assignment-rules.md) holds the sources, decisions D76-01…19 and gaps G76-01…13.

## Capabilities

### New Capabilities

- `assignment-rules` stores Lead assignment rules, activates one only when it can run, and assigns the owner of created and updated Leads from the active or named rule.

## Impact

Adds a migration (`assignment_rules`, `assignment_rule_entries`, the `AssignmentRule` object), the `internal/assignment` package, a Metadata API applier for `AssignmentRules`, the `assignment-rules` stage in `internal/records`, header parsing in `internal/platform`, `assignmentRuleId` in `internal/bulk`, the `candidate/assignmentRules` routes and API description, the layout checkbox flags, a Setup page, the Lead form checkbox, dry-run rules and client coverage. Case rules and escalation, queue assignees, notification emails, Web-to-Lead and a rule editor stay out of scope.
