# Plan 103 — Chatter feeds and Connect REST

Issue: [#199](https://github.com/occupysaas/salescompel/issues/199)

## Track and dependencies

- **Track:** I — Integration surfaces (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Full (needs its own design first)
- **Needs:** none open
- **Roadmap:** §5 item 9 ([#93](https://github.com/occupysaas/salescompel/issues/93)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-integration-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Chatter posts and comments are data many orgs have, and Connect REST is how apps read and write feeds, files and groups. Chatter feed files are left out of extraction today.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- FeedItem, FeedComment and record and user feeds as objects, with @mentions.
- Connect REST feed, user, group and file resources at `/services/data/v65.0/connect/` and `/chatter/`.
- Chatter posts in the record page and the extract, load and export of feed data.

## Out of scope

- Communities and Experience Cloud resources.
- Chatter posts as flow and workflow actions, unless small.

## Code areas

Likely to touch:

- `internal/records`, `internal/files`, `internal/extract`, `internal/load`
- `internal/platform`, `web/src/`, `locales/messages/`
- `docs/compat/plan-103-chatter-connect.md`
- a migration (it takes its number at merge)

## Risks

- Feed visibility follows record sharing; every feed read must apply it.

## Decisions needed

- Which feed item types are supported first.

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Mention parsing and feed shapes need no database.
- Feed visibility must be checked on every read path. Use one tenant with two users and a table of paths.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-103-chatter-connect-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-103-chatter-connect.md`
5. OpenSpec change: `openspec/changes/plan-103-chatter-connect/`
6. Branch on your fork: `plan-103-chatter-connect`. The pull request says `Closes #<issue>`.
