# Plan 85 — Cutover rehearsal: decisions and gaps

Status: 2026-12-22, in review. Issue
[#147](https://github.com/occupysaas/salescompel/issues/147).
[Design](../superpowers/specs/2026-12-22-plan-85-cutover-rehearsal-design.md),
[guide](../migration/cutover.md).

The commands are SalesCompel's own, so there was no Salesforce behavior to
observe. No Salesforce source was read ([CLEAN_ROOM.md](../../CLEAN_ROOM.md)).

## Decisions

| ID | Subject | Decision |
| --- | --- | --- |
| D85-01 | Where a rehearsal loads | A new staging tenant on whichever server `MIGRATION_DATABASE_URL` names. Maintainer, 2026-12-22. |
| D85-02 | The mark | `public.tenants.rehearsal`, set when the tenant is created, in the same transaction. The runtime logins can read it and not change it. |
| D85-03 | Mail | The mail gate refuses every message of a rehearsal tenant, whatever its email access level. The mail workers skip the tenant. |
| D85-04 | Flows | The scheduler skips rehearsal tenants, so scheduled flows, paths and time triggers don't run. Workers that only maintain data (roll-ups, recycle bin, search, bulk jobs) go on: they reach nobody, and reconcile needs their results. |
| D85-05 | Cleanup | Deletes only a marked tenant, with `--confirm` repeating its name. It ends sign-ins, drops the custom columns and tables in short transactions under the catalog lock, and then deletes the rows in one transaction without that lock, so other tenants keep working. It can be run again after a stop. |
| D85-06 | Freeze window | Delta extract + delta load + reconcile, from that run. Incomplete when one of them didn't finish. A delta covering less than 24 hours is called short. Bundles cut times to the minute, so the shortest span is a minute. |
| D85-07 | Time per object | The loads only. The time since the last committed part belongs to the object just committed. |
| D85-08 | A step that fails | Ends the run. The report is still written, and the tenant stays for inspection. |
| D85-09 | Administrator | One System Administrator with a random password that is not shown. |
| D85-10 | What a report may hold | Counts, names and times. A failed step gives a known message or a database error code; the whole error goes to stderr only. The instance URL is cut to its origin. |
| D85-11 | Given delta bundles | Refused before the tenant is created unless their manifest names the full bundle as their base. |

## Gaps

| ID | Gap |
| --- | --- |
| G85-01 | Flows and email are off in the staging tenant, so a rehearsal doesn't show what scheduled work would do. |
| G85-02 | A rehearsal can't be resumed. Clean up and start again; the extracted bundles can be given as input. |
| G85-03 | The options of `import load` other than `--accept-blockers` (user mapping, metadata ZIP, conflict policy) aren't available. |
| G85-04 | Extract and reconcile are timed as a whole, not per object. |
| G85-05 | The staging tenant's users hold their usernames until cleanup, because usernames are unique across a server. |
| G85-06 | PostgreSQL counts dropped columns towards its limit of 1,600 a table. Every rehearsal of an org adds its custom fields to the shared tables again, so an org with 250 custom fields on Account can be rehearsed about five times on one database. Loading a dump into a new database resets the count. |

## Test map

| What | Where |
| --- | --- |
| Creating and marking the tenant; an existing tenant or a bad name is refused | `internal/platform`: `TestCreateRehearsalTenant`, `TestCreateRehearsalTenantBadName` |
| No mail and no scheduled work | `TestGateBlocksRehearsal`, `TestOutboxSkipsRehearsal`, `TestSchedulerSkipsRehearsal` |
| Cleanup leaves no row, custom column or custom table, doesn't block other tenants, and goes on after a stop | `internal/platform`: `TestDeleteRehearsalTenant`, `TestRestrictedTables` |
| Step order, stops, report after a failure | `internal/cutover`: `TestRehearse*` |
| Projection, times, report, exit codes, from made-up times | `internal/cutover`: `TestProject`, `TestClock`, `TestReport*`, `TestRehearsalExitCode` |
| The whole sequence from a server to a clean database | `internal/platform`: `TestRehearsalEndToEnd` |
| Flags, and what is refused before a tenant is created | `cmd/salescompel`: `TestParseRehearse`, `TestParseCleanup`, `TestRehearseChecksFirst` |
