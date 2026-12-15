# Plan 78 — Person Accounts

Issue: [#140](https://github.com/occupysaas/salescompel/issues/140)

## Track and dependencies

- **Track:** C — CRM objects (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Full (needs its own design first)
- **Needs:** none open
- **Roadmap:** §5 item 4 ([#88](https://github.com/occupysaas/salescompel/issues/88)). Scheduled on 2026-12-15 by maintainer decision ([design](../superpowers/specs/2026-12-15-sales-cutover-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Orgs that sell to individuals use Person Accounts: an Account that is also a Contact. Today the dry run can't place them, and an import splits each one into an unrelated Account and Contact, so B2C orgs can't move.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Person Accounts as an org setting that can't be turned off once on, as in Salesforce, with the person record type on Account.
- `IsPersonAccount`, the `Person*` and `__pc` fields on Account, and the hidden Contact behind each person account, kept in step on every write path (REST, Composite, Bulk, load).
- SOQL, search, list views and reports over person accounts; describe shows the person fields.
- Lead conversion into a person account.
- The app: person account pages, and creating one from the Accounts tab.
- The dry run and load: person accounts in an export load as person accounts, not as split records.

## Out of scope

- Converting existing business accounts to person accounts and back (a later plan, if asked for).
- Household and relationship objects from other clouds.

## Code areas

Likely to touch:

- `internal/metadata` (seed, catalog), `internal/records` (Account and Contact writes, `lead_convert.go`)
- `internal/soql`, `internal/search`, `internal/reports`
- `internal/load`, `internal/dryrun`, `internal/extract`
- `web/src/`, `locales/messages/`
- `docs/compat/plan-78-person-accounts.md`
- a migration (it takes its number at merge)

## Risks

- Person accounts touch Account and Contact everywhere: sharing (a person account's Contact is controlled by its Account), lead conversion, campaign members and activities. The design must list every write path.
- The reference trial org expires on 2027-01-03, and person accounts need to be enabled by Salesforce support on an org. If no org with them is available, follow the documentation and log the gap.

## Decisions needed

- Whether enabling person accounts is reversible in SalesCompel (Salesforce's isn't).
- How the hidden Contact appears in SOQL on Contact (`IsPersonAccount` on Contact).

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-78-person-accounts-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-78-person-accounts.md`
5. OpenSpec change: `openspec/changes/plan-78-person-accounts/`
6. Branch on your fork: `plan-78-person-accounts`. The pull request says `Closes #<issue>`.
