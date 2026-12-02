# Plan 36 — Live application shell

Implementation and candidate decisions. No claim of reference-platform parity.
Design: [Plan 36 spec](../superpowers/specs/2026-12-01-plan-36-application-shell-design.md).
Status: in progress (2026-12-01).

## Task 1: observation and changelog review

**No trial-org session was available**, so nothing was observed on a live org.
Every row below stays `documented` and is a gap until it is observed.

**Documentation access.** On 2026-12-01 automated fetches of the Salesforce
developer documentation pages for the describe layouts resource and
`DescribeLayoutResult` returned HTTP 403. The shapes below are the subset the
spec commits to, recorded from the maintainer's design. They have not been
re-checked against the pages in this session. Before the pull request, a
maintainer reading the pages in a browser checks the key names (G36-01).

**Changelog review.** Release notes since the Plan 34 review were not
reachable by automated fetch either. This is recorded as G36-02, to be done
with G36-01.

| Contract | Source status | What the candidate serves |
| --- | --- | --- |
| `GET sobjects/{o}/describe/layouts` and `.../describe/layouts/{recordTypeId}` | documented, unverified (G36-01) | `layouts[]`, `recordTypeMappings` (master only), `recordTypeSelectorRequired: false` |
| Layout object | documented, unverified | `id`, `detailLayoutSections`, `editLayoutSections`, `relatedLists` |
| Section | documented, unverified | `heading`, `useHeading`, `columns`, `rows`, `layoutRows[].layoutItems[]` |
| Layout item | documented, unverified | `label`, `editableForNew`, `editableForUpdate`, `required`, `placeholder`, `layoutComponents[]` (`type: "Field"`, `value`) |
| Related list | documented, unverified | `name`, `label`, `sobject`, `field`, `columns`, `limitRows`, `sort` |
| Master record type ID | documented, unverified | `012000000000000AAA` |
| Field-level security in the layout response | default (candidate) | Unreadable fields and related lists removed, `editableFor*` follows field permissions |

The black-box check is Task 12: unmodified JSforce `describeLayout()` must
read the served layout.

## Gaps

| ID | Gap |
| --- | --- |
| G36-01 | `describe/layouts` key names not re-checked against the documentation pages (automated fetch refused) or observed on a trial org |
| G36-02 | Changelog review since Plan 34 not done (automated fetch refused) |
