# Plan 65 — Order of execution

## Why

Flows, workflow and assignment rules need consistent positions in every
record write path. A detail write previously bypassed a master's validation
rule when recalculating its roll-up.

## What changes

The record service runs ordered stages for save, delete and undelete.
Automation slots share a transaction context that meters work and tracks
re-entry. A net change to a master's aggregate triggers validation before
the chunk ends. A failing master can therefore reject a detail write.

## Impact

REST, Composite and its variants, Bulk ingest, the app and data load share
the record service. Data load retains its stage skips. The existing REST
and Collections endpoints expose the master-rule result. The implementation
uses existing storage and leaves automation slot implementations to later plans.
