# Outbound messages

## Why

An org's workflow rules and record-triggered flows can send a SOAP message to an
outside endpoint when a record changes. SalesCompel stores the
`WorkflowOutboundMessage` definitions (Plan 73) but sends nothing, so an
integration that listens for them goes quiet after a move.

## What Changes

The definition's fields are read and checked at deploy. A workflow rule
(immediate or time-dependent) and an after-save record-triggered flow queue a
message in the save's transaction. A worker sends the SOAP notifications, up to
100 per message, reads the acknowledgment and retries for 24 hours. Requests go
through Plan 104's callout runtime, so its address rule applies.

Setup lists the messages and the waiting and failed deliveries, with Retry,
Delete, the WSDL of each message and a switch that stops it from sending.
Messages stored before this change, and imported ones, start with the switch
off.

## Impact

One migration (two tables in `sc_flow`, a column on `sc_setup.metadata_jobs`),
`internal/workflow`, `internal/outbound` (new), `internal/records`,
`internal/flow`, `internal/metadata`, `internal/metadeploy`, `internal/dryrun`,
`internal/platform`,
`cmd/salescompel` (`--outbound-workers`), `api/candidate-openapi.yaml`, `web/`
and `docs/compatibility.md`. The
[plan](../../../docs/superpowers/plans/2026-12-30-plan-98-outbound-messages.md)
holds the tasks and the
[compatibility record](../../../docs/compat/plan-98-outbound-messages.md) the
sources, decisions and gaps.
