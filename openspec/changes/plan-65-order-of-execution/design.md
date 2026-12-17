# Design

Create, update and upsert share one ordered list. Delete and undelete use
shorter lists. Per-operation masks preserve system hooks, load behavior
and workflow re-entry. Slot registration accepts an object or wildcard.
Automation receives a metered record API with an explicit access mode.

The transaction owns the counters, depth, per-record after-save entries,
master queue and post-commit queue. Graphs and Batch subrequests have
independent units. Bulk drains every 200 rows and load drains each loader
transaction. Savepoints protect atomic units and partial-success retries.

The record service locks masters before the detail. It calculates the new
aggregate after detail hooks and retains the master's first-entry state.
Draining in lock order validates each net change once. A partial-success
retry drops all rows implicated by a failing master and replays survivors.
A governor failure instead rolls back the entire unit.

The [compatibility record](../../../docs/compat/plan-65-order-of-execution.md)
lists the stage order, decisions, implementation deviations and the seven
reference observations. They confirmed system-before placement, the limit
error's code and master attribution, and moved the Composite chunk boundary
to each subrequest.
