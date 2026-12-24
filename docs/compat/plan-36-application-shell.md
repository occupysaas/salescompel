# Plan 36 — Live application shell

Implementation and candidate decisions. No claim of reference-platform parity.
Design: [Plan 36 spec](../superpowers/specs/2026-12-01-plan-36-application-shell-design.md).
Status: implementation landed (2026-12-01); parallel acceptance tasks awaiting
integration/verification; visual acceptance pending maintainer review.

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

The black-box check is Task 12a: unmodified JSforce 3.11 uses
`conn.request()` to read the served layout (G36-04). The spec names
`describeLayout()`, which this pinned client does not provide.

## Task 4: caller-filtered layout read API

Both layout read paths now serve the subset above. The master-record-type
path returns one layout object; the collection path wraps it in `layouts`
and supplies its master mapping. Generated layouts have the stable synthetic
ID `00h000000000000AAA` (no stored row). Empty edit sections stay empty;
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

## Implementation record (2026-12-01)

The live metadata-driven app replaces the token-paste connected editor and
fixture preview. Plan 36's implementation has landed; Tasks 12a (JSforce
acceptance) and 12b (live Playwright journeys and security) are landing in
parallel and are recorded below as part of this plan. This record does not
claim those parallel tasks or full candidate acceptance passed on this branch.
Interactive visual acceptance remains pending the maintainer.

## Decisions

| ID | Decision | Reason and boundary |
| --- | --- | --- |
| D36-01 | Reuse the preview frame with live describe, layouts and SOQL under the user's token. | Preserve Plan 13's selected visual direction; no privileged app data endpoint or layout-based grant. |
| D36-02 | Keep hash routes and one-release `#/preview/...` redirects. | Existing asset serving supports `/`; old Account/Contact bookmarks map to live routes. |
| D36-03 | Plan 36 owns layout storage and profile assignment; operators use the CLI. | Plan 35 maps Layout XML and Profile assignments into the same storage, including future stored-not-enforced extensions. |
| D36-04 | Resolve profile assignment → `<Label> Layout` → generated layout. | Custom objects work without shell changes; generated layouts use describe order, two columns, and child name fields. |
| D36-05 | Layouts place fields; server describe and permissions decide visibility and editing. | Drop unreadable or removed fields and related lists; combine field and object write flags. |
| D36-06 | First-party OAuth authorization code with PKCE; refresh token in HttpOnly cookie, access token in module memory. | Reload restores the session without tokens in browser storage, Pinia, URLs or JavaScript-readable cookies. |
| D36-07 | Refresh 60 seconds before expiry or once after a 401. | Concurrent refreshes share a request; transient failures back off, while invalid sessions clear memory and show signed-out UI. |
| D36-08 | Object navigation follows queryable global describe; custom objects form an Objects group after Sales. | Objects the user can't query are left out. Until 2026-12-23 unavailable and future destinations stayed visible as planned; the maintainer decided that the sidebar shows only pages that exist. |
| D36-09 | The session language/locale supplies defaults; the switcher is a browser preference. | Partial catalogs fall back to English; User is not updated. |
| D36-10 | External OpenID Connect SSO is a separate follow-up plan. | Built-in OAuth sign-in ships here; provider federation has its own scope and tests (G36-14). |

Lists page 50 rows with `nextRecordsUrl`, select layout-driven columns and
sort through SOQL. Record pages use detail sections and related lists; forms
use edit sections, falling back to detail sections when edit is empty, and
send only changed editable fields on update. Related-list New prefills the
parent lookup. Stored-not-enforced metadata stays visibly marked. Unknown
objects, unknown IDs and hidden records share the not-found presentation.

## Layout body format: version 1

This is the stored SalesCompel body, not the REST `DescribeLayoutResult`
shape. Source: `internal/layout/body.go` (`Body`, `Section`, `RelatedList`,
`DefaultBody`). The Account default is:

```json
{
  "version": 1,
  "detailSections": [
    {
      "heading": "Account Information",
      "useHeading": true,
      "columns": 2,
      "rows": [
        ["Name", "OwnerId"],
        ["Phone", "Website"],
        ["Type", "Industry"],
        ["Compat_Text__c", "Compat_Key__c"],
        ["Fax", "AnnualRevenue"],
        ["NumberOfEmployees", "Description"]
      ]
    },
    {
      "heading": "Address Information",
      "useHeading": true,
      "columns": 2,
      "rows": [["BillingAddress", "ShippingAddress"]]
    }
  ],
  "editSections": [],
  "relatedLists": [
    {
      "relationship": "Contacts",
      "columns": ["Name", "Title", "Email", "Phone"],
      "sort": "Name",
      "limit": 5
    }
  ]
}
```

`rows` holds arrays of field API names. Sections accept one or two columns;
rows cannot exceed that count, and a field cannot repeat within detail or
within edit sections. Version must be 1. Related relationships, columns and
sort fields must exist; related limits are 1–50. Writes validate against the
complete catalog, independently of the caller's field visibility. Later
removed fields are skipped on read. Empty edit sections trigger the form's
detail fallback. Contact has Contact Information and Address Information
sections; both defaults are seeded for new and existing tenants, preserving
existing stored layouts.

Operator example (requires `MIGRATION_DATABASE_URL`; `T` is the tenant):

```sh
go run ./cmd/salescompel layout list --tenant T --object Account
go run ./cmd/salescompel layout show --tenant T --object Account --name 'Account Layout' > layout.json
# Edit layout.json, then validate and replace the stored body:
go run ./cmd/salescompel layout set --tenant T --object Account --name 'Account Layout' --file layout.json
go run ./cmd/salescompel layout assign --tenant T --object Account --profile 'Standard User' --name 'Account Layout'
go run ./cmd/salescompel layout delete --tenant T --object Account --name 'Old Layout'
```

`show` emits the body for round-trip editing; `set` creates or replaces while
preserving an existing layout's identity and assignments. Assigned layouts
cannot be deleted. Writes bump the tenant setup revision. Storage lives in
`sc_setup.layouts` and `sc_setup.layout_assignments` with tenant RLS; no
browser editor or separate Plan 35 storage is introduced.

## Session endpoints and cookies

These are candidate extensions, described in `api/openapi.yaml`, not
Salesforce resources. The constant public client `SalesCompelWeb` uses
`api refresh_token` and the configured public URL's callback.

| Method and path | Behavior |
| --- | --- |
| `GET /candidate/session/start` | Make PKCE verifier and state, sign a short-lived request cookie, validate optional `return` against allowed app hash routes, redirect to OAuth authorize. |
| `GET /candidate/session/callback` | Validate cookie signature, expiry and state; redeem the code server-side; set refresh cookie and redirect to the saved app route. On any failure, clear the request cookie and redirect (303) to `#/signed-out?reason=signInFailed`; no request data goes into that URL. |
| `POST /candidate/session/token` | Refresh access and return `accessToken`, `expiresIn`, and user `id`, `name`, `username`, `language`, `locale`, `timeZone`. Invalid session returns 401 `no_session` and clears its cookie. A transient database error returns 503 and keeps the cookie, so the app shows its retry page. |
| `POST /candidate/session/logout` | Revoke this client's refresh token, clear the session cookie, return 204. |

Exact cookie settings from `internal/platform/session_http.go`:

| Cookie | Path | Lifetime | Flags |
| --- | --- | --- | --- |
| `sc_session_req` | `/candidate/session/callback` | `Max-Age=600`; signed payload expires after 10 minutes; callback clears it. | `HttpOnly`, `SameSite=Strict`, `Secure` except when the configured public URL is loopback HTTP; no Domain. |
| `sc_session` | `/candidate/session` | Browser-session cookie: no `Max-Age` or `Expires`. Server-side lifetime is the refresh token's validity, including expiry, revocation and user deactivation. | `HttpOnly`, `SameSite=Strict`, `Secure` except when the configured public URL is loopback HTTP; no Domain. |

Clearing uses the same path and flags with negative MaxAge (Go emits a
cookie deletion). The request-cookie signing key is ephemeral: a server
restart during sign-in requires a fresh sign-in. Both POST endpoints require
exactly one `X-SalesCompel-Session: 1` header and exactly one `Origin` equal
to the configured public URL; missing, duplicate or mismatched values return
403 `forbidden`. This accompanies SameSite protection. Plan 26's token
lifetimes and non-rotating refresh behavior remain unchanged.

Shared token path: the 401-versus-503 rule lives in the OAuth store
(`tokenLookupError` in `internal/platform/oauth_tokens.go`), not only in the
session endpoint. So it also applies to the OAuth `refresh_token` grant,
`client_credentials` and JWT bearer issuance, and authorization-code
issuance and redemption. That covers the `salescompel` CLI and every other
OAuth client. A missing token or user still gives 400 `invalid_grant`, as
does a revoked token, an inactive user, an inactive app, or a client or
tenant mismatch. Any other database error now gives 500 `server_error`
instead of `invalid_grant`, so clients retry rather than discard a valid
refresh token.

## Acceptance coverage and evidence limits

Go tests cover layout validation, resolution, caller filtering, CLI round
trip, migration upgrade, session state/PKCE, cookies and POST guards,
refresh/logout and isolation. Web units cover navigation, routes, list
columns, layout/form mapping and session behavior. Existing browser suites
cover record/form journeys, dynamic schema and field types on the live shell.
`web/test/a11y.spec.ts` uses synthetic public-API responses to scan page types
with axe in light/dark and English/Hebrew, rejecting serious or critical
violations and saving screenshots. Those screenshots are review evidence,
not golden-image assertions or maintainer sign-off.

Parallel Task 12a adds acceptance steps `layouts/jsforce-seeded` and
`layouts/jsforce-profile-assignment`: pinned unmodified JSforce 3.11 calls
`conn.request()` against the documented layouts endpoint for the seeded
layout and a CLI-assigned profile layout. JSforce 3.11 has no
`describeLayout()` method, so this replaces the spec's named method without
changing the public endpoint under test (G36-04).

Parallel Task 12b adds `web/test/app.spec.ts`: login, reload/session restore,
Accounts navigation, sort/page, record and Contacts related list, Contact
create with parent prefill, edit/delete, planned destination, sign-out, and
Hebrew direction/mirroring across all five catalog languages (`en_US`, `fr`,
`de`, `pt_BR`, `iw`). `web/test/app-security.spec.ts` adds field-level
security on list/record/form and the `hidden record matches unknown id`
sharing check; it closes Plan 34's deferred browser coverage (G34-17).

These two tasks are documented as part of Plan 36 but were not present in
this documentation worktree at review time. Their integration and full
candidate acceptance results must be checked by the controller; no run ID,
pass count or live Salesforce observation is asserted here.

## Visual acceptance

Status: pending maintainer review

Date:

Findings:

- [ ] Review the live app interactively in light and dark themes.
- [ ] Review English and Hebrew (including right-to-left mirroring).
- [ ] Review desktop and a narrow window.
- [ ] Complete one full journey using only the keyboard.
- [ ] Review Playwright screenshots of each page type in each theme and direction.
- [ ] Fix each finding or record it as a follow-up, and record the date and findings above.

Plan 13's interactive visual acceptance item remains open; its spec status
line is unchanged. Automated accessibility checks do not close that item.

## Gaps

These remain open unless marked closed. Candidate choices and synthetic
checks do not establish reference parity. Each row records why it remains
and where it would be fixed.

| ID | Gap | Why and where to fix |
| --- | --- | --- |
| G36-01 | Layout key names unverified | Documentation fetch was refused and no trial session was available; maintainer browser documentation review and a future authorized observation must check the served subset. |
| G36-02 | Changelog review incomplete | Automated release-note fetch was refused; complete the reference/changelog review alongside G36-01. |
| G36-03 | Incomplete non-English catalogs | A key-set recount on 2026-12-02 found `fr`: 59, `de`: 59, `pt_BR`: 59, and `iw`: 52 missing `en_US` keys. Missing keys, including navigation labels, fall back to English; complete these catalogs in a localization follow-up. |
| G36-04 | JSforce layout convenience method unavailable | JSforce 3.11 has no `describeLayout()`; Task 12a uses `conn.request()` against the documented endpoint. Revisit the acceptance adapter if a future client provides that method. |
| G36-05 | Raw server error codes in forms | Closed by Plan 59: banners and field errors show a catalog sentence for the code ([record](plan-59-localized-errors.md)). |
| G36-06 | No browser layout editor | CLI layout management is the bounded scope; a future layout-editor plan would add browser editing, while Plan 35 adds Metadata API deploy/retrieve. |
| G36-07 | Master record type only | Record types and per-record-type layout assignment are out of scope; future record-type work must extend resolution and `describe/layouts` beyond `012000000000000AAA`. |
| G36-08 | Omitted layout features | Compact layouts, highlights panel, buttons, quick actions, custom links and non-Field components are outside this renderer; future layout work adds them, and Plan 35 owns stored-not-enforced extensions. See the unserved API subset above. |
| G36-09 | No inline editing | Plan 36 uses separate edit forms; a future record-page editing feature would add inline behavior. |
| G36-10 | Resolved by Plan 42: saved list views, Recently Viewed and global search | Plan 42 adds saved columns/filters/sort, view picker/editor, FOR VIEW recents and global search/results. [Implementation, limits and pending CI verification](plan-42-list-views-search.md#implemented-behavior-2026-12-03). |
| G36-11 | Non-rotating refresh tokens | Existing Plan 26 behavior is unchanged; token rotation belongs in a future identity/session change. |
| G36-12 | Language preference is browser-only | The switcher does not update User; a future preference-persistence change would write `LanguageLocaleKey` through the public API. |
| G36-13 | Limited lookup picker | Existing 200-option lookup list plus manual ID entry is retained; Plan 42 owns better lookup search. |
| G36-14 | External SSO deferred. **Closed by [Plan 124](plan-124-openid-sign-in.md)** for OpenID Connect; SAML is G124-03 | Maintainer chose a separate follow-up plan: OpenID Connect code/PKCE, discovery and ID-token checks, Federation ID matching to existing users without automatic creation, and zeroauthy-container E2E. Maintainer assigns its number and roadmap/path entries; no new MFA, password-reset or social-login implementation here. |
| G36-15 | Visual acceptance pending | Maintainer has not performed the interactive review; complete the checklist above in a later visual-acceptance commit before closing Plan 13's item. |
| G36-16 | Edit and Delete follow object permissions, not per-record access | Describe supplies object capabilities only. Plan 34 Read shares and read-only org-wide defaults can make an individual record read-only; UserRecordAccess is not implemented, so the shell cannot preflight that access. A follow-up implementing UserRecordAccess must gate these actions per record. Until then the public API enforces access; failed writes show localized edit/delete denial messages, retain the draft or record page, and announce the failure. |


## Vite development

Vite proxies `/services` and `/candidate/session` to `http://127.0.0.1:8080`.
Start the candidate with Vite's origin as its public URL, for example:

```sh
# Set DATABASE_URL and AUTH_DATABASE_URL to the runtime database roles first.
go run ./cmd/salescompel serve -addr 127.0.0.1:8080 --public-url http://localhost:5173
npm --prefix web run dev -- --host localhost --port 5173 --strictPort
```

Use that exact Vite origin in the browser. A different hostname, scheme or
port makes token refresh and logout return 403: their Origin guard compares
against the candidate's configured public URL. The OAuth callback also uses
that public URL, reaching the candidate through Vite's session proxy.

Recount G36-03 with this script (counts absent keys, not translation quality):

```sh
python3 - <<'PYCOUNT'
import json
from pathlib import Path
root = Path('locales/messages')
english = set(json.loads((root / 'en_US.json').read_text()))
for code in ['fr', 'de', 'pt_BR', 'iw']:
    chosen = set(json.loads((root / f'{code}.json').read_text()))
    print(code, len(english - chosen))
PYCOUNT
```
