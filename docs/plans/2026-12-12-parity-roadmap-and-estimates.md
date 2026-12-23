# SalesCompel parity roadmap and estimates

As of 2026-12-12. This replaces the plan counts and sequence in the
[2026-10-20 progress roadmap](2026-10-20-progress-and-remaining-roadmap.md),
which stays as the record of Plans 1–13. The order of work up to the first
release is still the [first release roadmap](../superpowers/specs/2026-11-04-salescompel-first-release-roadmap-design.md),
and its §5 lists the work after it. The milestone gates (M0–M10) are still the
ones in the [compatibility roadmap](2026-10-14-salesforce-compatibility-roadmap.md).
This page adds where we stand, measured pace and calendar estimates.

Nearly all of the work is built with AI: Claude and Codex agents write the
code, tests and reviews, and people decide, observe and approve. The estimates
below assume that keeps up.

## Where we stand

Update, 2026-12-22: the table below is the status on 2026-12-12. Since then
Plans 48–50, 52, 57–84, 86 and 87 have merged. They cover the release work,
deltas (M5), email, person accounts, forecasts and territories (M6), and
formulas, rules, flows, processes and approvals (M7). Plans 88–123 are
scheduled; see [docs/paths](../paths/README.md).

| Milestone | Status on 2026-12-12 |
| --- | --- |
| M0 Target inventory | Partial. The first-release scope is fixed; the full Sales Cloud profile is not inventoried. |
| M1 Behavior laboratory | Working. Each plan observes a reference trial org, and jsforce, simple-salesforce and the `sf` CLI run in CI acceptance. |
| M1R Release history | Partial |
| M2 Platform slice | Live application shell (Plan 36) merged; the milestone gate is open. |
| M3 Protocol and query | Mostly built for the first release: REST, SOQL, SOSL, Composite (all forms), Collections, Bulk API 2.0, OAuth and the record lifecycle. SOAP covers only the partner calls the lifecycle needs. |
| M4 Metadata and security | Dynamic schema, field types, users, profiles, permission sets, sharing and a Metadata API deploy/retrieve subset are merged. Full Metadata API, Tooling and the development lifecycle remain. |
| M5 Migration | Extraction, dry run, data load, reconciliation and export are merged. Deltas and cutover rehearsal remain. |
| M6 Sales workflows and UI | Leads, opportunities, products, quotes, campaigns, list views, search, reports, dashboards and multi-currency are merged. Activities and notes (Plan 40) merged on 2026-12-12. |
| M7 Automation and customization | Not started; after the first release. |
| M8 Integrations and events | Not started beyond Composite. |
| M9 Certification | Not reached. |
| M10 Other clouds | Not scoped. |

First release (`0.x` preview): Plans 25–47 have merged, along with optional
Plans 51 and 53–56. Plan 40 merged on 2026-12-12. Plan 52 (outbound email) follows
it. Plans 48–50 (security review, release pipeline, first-run docs) remain.
Optional Plans 57–59 are in review.

## Measured pace

From the `path` issues' close dates:

- 2026-11-04 to 2026-11-15: Plans 25–29, 31 and 33, about 0.6 plans a day.
- 2026-12-02 to 2026-12-11: 20 plans, about 2 a day, with three Codex
  accounts, Claude and several contributors working in parallel.

The first release roadmap budgeted 21–31 feature-sized plans (26–42 with
reserve). About 30 have merged, close to the top of that range, in about five
weeks of active work.

The December pace held for well-specified CRUD-and-API plans, which split into
parallel, independent items. It will not hold for everything:

| What AI speeds up | What it doesn't |
| --- | --- |
| Writing code and tests from a spec | Observing the reference org: each plan needs real probes |
| Task reviews and fix rounds | Design calls on features with no clean answer (Apex runtime, Flow semantics) |
| Parallel work on independent tracks | Maintainer review and merge, and CI wall time |
| Docs and API descriptions | Agent usage limits: Codex accounts run out mid-task |
| | Concurrency and security bugs, which need careful review rounds (Plan 40 needed three for its lock order) |

## Plans to parity

"Parity" here means M9: a certified Sales Cloud and core-platform target, as in
the compatibility roadmap. Budgets count feature-sized plans like Plans 30–56.
Items are from the first release roadmap §5, plus third-party clients (below).

| Phase | Work (roadmap §5 item) | Plans | Pace (plans a day) | Calendar |
| --- | --- | ---: | --- | --- |
| 0. First release | Plans 40, 48–50; optional 52, 57–59 | 4–8 | 0.5–1 | 1–3 weeks |
| 1. Declarative logic | Formulas, validation rules, rollups (1); common Flow and order of execution (2); remaining Flow, approvals, legacy rules, assignment (3). Scheduled as Plans 60–77 | 20–34 | 0.8–1.5 | 2–6 weeks |
| 2. Sales features and cutover | Person Accounts, email deliverability, forecasting, territories (4); deltas and cutover rehearsal (5) | 9–15 | 0.8–1.5 | 1–3 weeks |
| 3. Integrations and clients | SOAP and Data Loader (7); Pub/Sub, CDC, Streaming, outbound messages (8); UI API, GraphQL, Reports API, Connect, External Services (9), scheduled as Plans 88–105; CLI matrix and proxy (12); third-party clients | 25–45 | 0.8–1.5 | 3–8 weeks |
| 4. Code | Apex (6), scheduled as Plans 106–123; source tracking, scratch orgs, sandboxes, packages (10) | 33–65 | 0.3–0.7 | 1.5–7 months |
| 5. Custom UI and packages | LWC, Aura, Visualforce, managed packages (11) | 20–45 | 0.3–0.7 | 1–5 months |
| 6. Certification | Full M1R, full M0 profile, M9 (13) | 8–15 | 0.3–0.5 | 2–7 weeks |
| **Total** | | **119–227** | | |

With the usual 25–35% reserve for redesign, that is about **150–305 plans**,
close to the 185–350 the 2026-10-20 roadmap estimated before Plans 14–56.

Phases 4 and 5 are slower because a runtime for Apex or for imported Lightning
components is a large, uncertain design. Its items depend on each other, so
fewer can run in parallel, and each needs deep review. M10 (Service Cloud and
other clouds) is not included; each cloud needs its own inventory first.

## Calendar estimate

Assuming AI-built work at the pace above, one maintainer approving, no long
pauses, the reserve included, and Apex feasibility work (Phase 4) starting
alongside Phases 1–3 rather than after them:

| Finish line | Estimate | Around |
| --- | --- | --- |
| First release (`0.x` preview) | 1–3 weeks | late December 2026 to mid-January 2027 |
| Sales Cloud parity without Apex and custom UI (Phases 0–3) | 1.5–5 months | late January to May 2027 |
| Core-platform parity, M9 certified (Phases 0–6) | 6–20 months, most likely about a year | mid-2027 to mid-2028 |
| Other clouds (M10) | Not estimated | — |

These are judgments from five weeks of measured pace, not forecasts. The
biggest swing is Phase 4: if an Apex runtime proves infeasible as designed, the
code phases change shape, not just length.

Re-estimate:

- after the first release;
- after the first formulas plan, which calibrates Phase 1;
- after the Apex feasibility plan (Plan 19 is the starting point), which
  calibrates Phases 4–5.

## How demand sets the order

The order of roadmap §5 starts as a judgment call. After the first release it
follows what real orgs need, from two signals, without telemetry:

1. **Dry-run blocker reports.** The dry run ends `report.md` with a **Share
   this summary** block: counts per reason code, plus the standard Salesforce
   object and metadata type names behind `object-absent` and
   `type-not-reviewed`. Custom names, paths and values never appear. People
   paste it into a
   [dry-run blockers issue](https://github.com/occupysaas/salescompel/issues/new?template=dry-run-blockers.yml)
   (label `demand`). Each issue counts as one org. This is the stronger
   signal, because it comes from a real org's metadata.
2. **Votes.** Each §5 item has an issue labeled `roadmap-vote`. A 👍 on it is
   a vote. Votes count for less than reports, because people vote for things
   they don't strictly need, so they only break ties.

`go run ./cmd/demand-tally` reads both from GitHub and prints the ranking. It
works greedily: at each step it picks the item that fully unblocks the most
orgs per plan of estimated cost, given the items already picked. An org is
fully unblocked when every item it needs is built. Ties go to the item more
orgs need per plan, then to votes per plan. Items with no estimate (§5 items
14–18) come last.

[`internal/demand/map.json`](../../internal/demand/map.json) maps reason codes
and standard names to §5 items, and holds each item's plan range: the phase
totals above, split across the phase's items. A test fails when the dry run
gains a reason code the map doesn't classify. Needs with no item (for example
`object-absent:Contract`) are listed separately, as candidates for new items.

Run the tally before scheduling each plan after the first release, and when
re-estimating.

## Risks to the calendar

- **Reference org.** The trial org used for observations expires on
  2027-01-03. Phase 1 onward needs an org with Flow and Apex, such as a
  Developer Edition org, which doesn't expire and includes both. Plan the
  switch before the trial ends.
- **Agent capacity.** The December pace used three Codex accounts plus Claude.
  Usage limits already stop work mid-task. Halving capacity roughly halves the
  pace of Phases 1–3.
- **Review and merge.** Every plan needs maintainer approval and a green CI run.
  At two plans a day, that review is the bottleneck.
- **Clean room.** Phases 4–5 are where copying is most tempting. The
  black-box rules in [CLEAN_ROOM.md](../../CLEAN_ROOM.md) apply unchanged.

## Third-party clients (new roadmap item)

Real tools that people use against Salesforce, run unmodified as black-box
acceptance clients next to jsforce, simple-salesforce and the `sf` CLI in
`compat/clients/`. Phase 3, about 1–2 plans per client.

- **[Jetstream](https://github.com/jetstreamapp/jetstream)** first. It is a
  widely used admin and data tool: query builder, data load, metadata deploy
  and permission editing. It exercises describe, relationship queries
  (including `What.Name`), `toLabel()`, Bulk and Composite loads, and Metadata
  API deploy and retrieve.
  - Prerequisites: OAuth authorization code with PKCE (Plan 26, merged), and
    the Metadata API subset (Plan 35, merged) for its metadata features.
    Registering Jetstream's client id as a connected app may be the only
    missing piece, so this item could start right after the first release.
  - Licence: Apache 2.0 with the Commons Clause, which requires attribution, so
    none of its code may be reused. It is used only as a client.
- **[soql-lib](https://github.com/beyond-the-cloud-dev/soql-lib)** is an Apex
  library. It is useful only once Apex runs (Phase 4), as a black-box workload
  that exercises SOQL from Apex. It is MIT-licensed, which requires
  attribution, so its code may not be reused either.
- **[soql-parser-js](https://github.com/jetstreamapp/soql-parser-js)**
  (Jetstream's MIT parser) could serve as a differential test of which queries
  our parser accepts, as a test dependency only. Optional: the reference org is
  stronger evidence, so add it only if grammar bugs appear.
