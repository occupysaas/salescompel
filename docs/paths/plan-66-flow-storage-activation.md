# Plan 66 — Flow storage, versions and activation

Issue: [#114](https://github.com/occupysaas/salescompel/issues/114)

## Track and dependencies

- **Track:** G — Order of execution and Flow (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** none
- **Roadmap:** §5 item 2 ([#86](https://github.com/occupysaas/salescompel/issues/86)). Not in the first-release tiers: it merges whenever it is ready and never holds up the release.

## Why

Imported flows are stored today, but only enough to report `flow-inactive`. A Flow runtime needs flow definitions with versions, one active version per flow, and activation that refuses what the runtime can't run, so an org never believes an unsupported flow is running.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- `Flow` and `FlowDefinition` deploy and retrieve with versions, round-tripping the XML unchanged.
- Activation and deactivation through Metadata API and the app, with one active version per flow.
- A check that says, element by element, whether the runtime supports a flow. Until Plan 67 merges, nothing activates and every active import stays inactive with a reason.
- A flows page in the app: list, versions, status and why a flow can't be activated.
- The SOQL-visible objects that clients query for flows, as far as the documentation and observation show.

## Out of scope

- Running flows (Plan 67 onward).
- A visual flow builder: flows are edited in Salesforce tools or as XML.

## Code areas

Likely to touch:

- `internal/metadeploy`, `internal/mdapi`, `internal/metadata`
- `internal/dryrun`, `web/src/`
- `docs/compat/plan-66-flow-storage-activation.md`
- a migration if storage changes (it takes its number at merge)

## Risks

- The reference trial org expires on 2027-01-03. Task 1 needs an org with this feature (a Developer Edition org has Flow and the declarative tools); if none is available, follow the documentation and log the gap.

## Decisions needed

- Which Flow-related objects (`FlowDefinitionView`, `FlowVersionView`, Tooling objects) are in scope.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-66-flow-storage-activation-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-66-flow-storage-activation.md`
5. OpenSpec change: `openspec/changes/plan-66-flow-storage-activation/`
6. Branch on your fork: `plan-66-flow-storage-activation`. The pull request says `Closes #<issue>`.
