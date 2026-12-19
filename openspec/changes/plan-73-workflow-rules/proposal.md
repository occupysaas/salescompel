# Change: plan-73-workflow-rules

## Why

Orgs that still use Workflow Rules lose their field updates, tasks and delayed
actions when they move: the files are stored, and nothing runs.

## What Changes

- `Workflow` files deploy by merging, and their rules, field updates and tasks
  can be retrieved and deleted one by one.
- Active rules run on every ordinary save: field updates with re-evaluation,
  tasks, and time-dependent actions through the scheduler worker.
- A rule with some actions that can't run yet runs without them, and the
  deploy, Setup and the dry run name them.
- Setup lists the rules and their pending actions, and turns rules on and off.

## Capabilities

### New Capabilities

- `workflow-rules`: deploying, running and managing Workflow Rules.

## Impact

- New package `internal/workflow`; changes in `internal/records`,
  `internal/metadeploy`, `internal/flow/schedule`, `internal/platform`,
  `internal/dryrun` and the web app. One migration.
