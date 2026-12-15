# Plan 79 — Email templates and attachments

Issue: [#141](https://github.com/occupysaas/salescompel/issues/141)

## Track and dependencies

- **Track:** C — CRM objects (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** none open (Plan 52 has merged)
- **Roadmap:** §5 item 4 ([#88](https://github.com/occupysaas/salescompel/issues/88)). Scheduled on 2026-12-15 by maintainer decision ([design](../superpowers/specs/2026-12-15-sales-cutover-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Plan 52 sends single plain emails from a record. Teams send the same messages again and again, often with a file, and imported orgs bring their templates; today those are stored and do nothing (G52-01).

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- `EmailTemplate` (text and HTML, with merge fields from the record, its parent and the sender), in folders, through the API and Metadata API deploy and retrieve.
- Template use in `emailSimple` and in the app's email dialog.
- Attachments: files from the record's files, or uploaded with the message, stored as Plan 45's files and linked to the logged email.
- The dry run: templates in an export or retrieve are no longer only `presentation-stored`.

## Out of scope

- Letterhead, Visualforce and Lightning email templates beyond their stored XML.
- Mass email (Plan 80).

## Code areas

Likely to touch:

- `internal/platform` (`email_*.go`), `internal/mail`, `internal/records` (`email_message.go`)
- `internal/metadeploy`, `internal/mdapi`, `internal/files`
- `web/src/`, `locales/messages/`
- `docs/compat/plan-79-email-templates.md`
- a migration if storage changes

## Risks

- Merge fields reach other records: a merge must respect the sender's field-level security and sharing, or a template leaks what the sender can't see.

## Decisions needed

- Which merge-field syntax is in scope (`{!Contact.FirstName}` classic syntax, and whether Lightning `{{{ }}}` merge fields are too).

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-79-email-templates-design.md` (optional for a Short plan)
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-79-email-templates.md`
5. OpenSpec change: `openspec/changes/plan-79-email-templates/`
6. Branch on your fork: `plan-79-email-templates`. The pull request says `Closes #<issue>`.
