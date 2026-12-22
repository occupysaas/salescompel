# Plan 107 — Apex classes and triggers: storage and deploy

Issue: [#203](https://github.com/occupysaas/salescompel/issues/203)

## Track and dependencies

- **Track:** X — Apex (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** [Plan 106](plan-106-apex-parser.md) ([#202](https://github.com/occupysaas/salescompel/issues/202))
- **Roadmap:** §5 item 6 ([#90](https://github.com/occupysaas/salescompel/issues/90)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-apex-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Orgs deploy Apex through the Metadata API, `sf project deploy` and the Tooling API. Today ApexClass and ApexTrigger are stored as files and reported `apex-not-run`.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- ApexClass and ApexTrigger deployed and retrieved through the Metadata API with their `-meta.xml` (API version, status).
- The ApexClass and ApexTrigger objects through REST and the Tooling API, read-only where Salesforce makes them so.
- Deploys that fail with the parser's errors (and the type checker's, once Plan 108 lands), as Salesforce reports compile errors.
- The dry run reporting, per class, whether SalesCompel can compile it.

## Out of scope

- Running Apex.
- Running tests on deploy (Plan 114).

## Code areas

Likely to touch:

- `internal/metadeploy`, `internal/mdapi`, `internal/dryrun`
- `internal/platform`
- `docs/compat/plan-107-apex-storage-deploy.md`
- a migration (it takes its number at merge)

## Decisions needed

- Whether a class that parses but won't compile can still be stored inactive, as for flows.

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Use classes of a few lines. Syntax errors belong in Plan 106's corpus, and here one failing class shows how a deploy reports them.
- Run the deploy, retrieve and REST cases as subtests on one tenant.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-107-apex-storage-deploy-design.md` (optional for a Short plan)
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-107-apex-storage-deploy.md`
5. OpenSpec change: `openspec/changes/plan-107-apex-storage-deploy/`
6. Branch on your fork: `plan-107-apex-storage-deploy`. The pull request says `Closes #<issue>`.
