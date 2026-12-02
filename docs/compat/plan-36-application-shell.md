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

## Task 4: caller-filtered layout read API

Both layout read paths now serve the subset above. The master-record-type
path returns one layout object; the collection path wraps it in `layouts`
and supplies its master mapping. Generated layouts have the stable synthetic
ID `00h000000000000000` (no stored row). Empty edit sections stay empty;
clients can fall back to detail sections.

Deleted/unreadable fields, empty rows and sections, hidden children or reference
fields, and related lists with no readable columns are omitted. Write flags
combine catalog capabilities, field permissions, and object create/update
permissions. A hidden/deleted sort field produces an empty sort array.
Related columns serve `field` and `fieldApiName` as qualified child field names,
`name` as the unqualified field name, and the describe label; sort serves
`column` and `ascending: true`.

Unserved: `buttonLayoutSection`, `quickActionList`,
`highlightsPanelLayoutSection`, `miniLayout`, `multirowEditLayoutSections`,
`feedView`, `offlineLinks`, `relatedContent`, `saveOptions`, custom links,
non-Field components, related-list buttons/custom, column format/lookupId,
record-type picklists/URLs, and non-master record types.

Public documentation consulted (2026-12-01):
[DescribeLayoutResult](https://developer.salesforce.com/docs/platform/api/guide/sforce-api-calls-describelayout-describelayoutresult.html)
and the [REST API guide](https://resources.docs.salesforce.com/latest/latest/en-us/sfdc/pdf/api_rest.pdf).
Search excerpts exposed the related-list column and sort types; direct page
fetch remained unavailable. These are independently implemented candidate
choices with synthetic tests, not live Salesforce observations. G36-01 and
G36-02 remain open; no live org was contacted.
