# Change: plan-85-cutover-rehearsal

## Why

A team can't tell before the real weekend how long its cutover takes or what will go wrong.

## What Changes

`salescompel cutover rehearse` runs extract, dry run, load, delta extract, delta load and reconcile into a new staging tenant and writes one report with times, blockers, differences, a projected freeze window and a checklist. The tenant's scheduled flows and email are off. `salescompel cutover cleanup` deletes such a tenant and no other. The [compatibility record](../../../docs/compat/plan-85-cutover-rehearsal.md) holds decisions D85-01…11 and gaps G85-01…06.

## Capabilities

### New Capabilities

- `cutover-rehearsal` rehearses a cutover in a staging tenant, reports it, and removes the tenant.

## Impact

Adds `internal/cutover`. Changes `internal/platform` (rehearsal tenants), `internal/mail`, `internal/flow/schedule` (skip them), `internal/load` (`Options.Observe`) and `cmd/salescompel`. One migration (its number taken at merge time) adds `public.tenants.rehearsal`.
