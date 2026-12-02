# Plan 36 - Live Application Shell Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use
> superpowers:subagent-driven-development (recommended) or
> superpowers:executing-plans to implement this plan task-by-task. Steps use
> checkbox (`- [ ]`) syntax for tracking.

**Goal:** One connected, metadata-driven CRM app in `web/`: OAuth sign-in
that survives reloads, live navigation, lists, record pages with related
lists, and layout-driven create/edit, on top of page layouts stored per
object and assigned per profile.

**Architecture:** The preview (`web/src/preview/`) becomes the app. Its
fixture store is replaced by describe, `describe/layouts` and SOQL calls made
with the user's own token, and the connected page's field code moves into the
new forms. On the server, a new `internal/layout` package owns layout bodies,
validation and resolution. `sc_setup.layouts` and `layout_assignments` store
them, `describe/layouts` serves them in Salesforce's shape, and a
`salescompel layout` CLI manages them. A small `/candidate/session/` layer
does the OAuth code exchange server-side and keeps the refresh token in an
HttpOnly cookie.

**Tech Stack:** Go 1.25.0, PostgreSQL 17, pgx v5, API v65.0; Vue 3 +
TypeScript + Vite, Pinia, Vue Router (hash history), vue-i18n; Playwright;
`@axe-core/playwright` (new dev dependency).

**Spec:** [Plan 36 design](../specs/2026-12-01-plan-36-application-shell-design.md).
Read it first. Where the plan and the spec differ, the spec wins and the
plan is corrected.

**Reference record:** `docs/compat/plan-36-application-shell.md` (created in
Task 1).

## Global Constraints

- Go 1.25.0 (`GOTOOLCHAIN=go1.25.0`), PostgreSQL 17, pgx v5, API v65.0. No
  new Go dependency. The only new web dependency is `@axe-core/playwright`
  (dev).
- Vue, Vite, Pinia, Vue Router and vue-i18n stay at their pinned versions.
  Hash routing stays.
- The app gets data only through public REST/SOQL paths under the user's
  token. No privileged endpoint for the app (spec, Anti-goals).
- No token in `localStorage`, `sessionStorage`, Pinia, URLs or
  JavaScript-readable cookies.
- Shell components never name Account or Contact. Only the seeded layouts
  (Go) and the planned-destination map (`navigation.ts`) do.
- A layout never grants access: unreadable fields and related lists are
  dropped, and `editableFor*` follows field-level security.
- No source file over 500 lines: `sh scripts/check-file-size.sh` before
  every commit. `internal/platform/http.go` (401) and `oauth_store.go` (405)
  are near the limit, so new code goes in new files
  (`http_layouts.go`, `session_http.go`, `oauth_web_client.go`).
- The migration takes its number at merge time (0009 if nothing lands
  first). Run `scripts/check-migrations.sh` before the PR.
- Every commit `git commit -s`. Work on `main` until Plan 49 adds the
  release branch (maintainer decision). A commit per task.
- Every Plan 24–34 acceptance gate stays green. Rewritten browser specs keep
  or widen the coverage they replace.

## Review Focus

- **Open redirect through `return`.** `GET /candidate/session/start?return=`
  with `//evil.example`, `https://evil.example`, `javascript:` or an encoded
  variant lands on `#/`, never off-origin. Test:
  `TestSessionStartRejectsForeignReturn` (Task 6).
- **A layout naming a field that is later deleted or hidden.** The record
  page and `describe/layouts` skip it, with no 500 and no empty label.
  Test: `TestLayoutSkipsMissingAndUnreadableItems` (Task 3).
- **A user deactivated, or a token revoked, mid-session.** The next API call
  or refresh puts the app on `#/signed-out` with the "session ended"
  message, not an error dump. Tests: `TestSessionTokenAfterDeactivation`
  (Task 6) and `session ends when the user is deactivated` (Task 12).
- **A custom object created after the migration.** It has no stored layout,
  gets the generated one, appears under "Objects", and its list, record and
  form pages work. Tests: `TestGeneratedLayoutForNewCustomObject` (Task 3)
  and `custom object works without a stored layout` (Task 12).
- **Hidden record and unknown ID look the same.** Both show the same
  not-found page with the same heading and links. Test:
  `hidden record matches unknown id` (Task 12).

---

## File map

| Files | Responsibility |
| --- | --- |
| `internal/migration/migrations/00NN_layouts.sql`, `internal/migration/layouts_test.go` | Tables, RLS, grants, default layouts for existing tenants |
| `internal/platform/runtime_privileges.go` | Add `layouts`, `layout_assignments` to `setupTables` |
| `internal/layout/body.go`, `validate.go`, `resolve.go`, `generate.go`, `seed.go`, `describe.go` (+ tests) | Body type, validation, resolution order, generated layout, Account/Contact defaults, Salesforce response shape |
| `internal/metadata/seed.go` | New tenants get the default layouts (call into `layout.SeedDefaults`) |
| `internal/platform/http_layouts.go`, `http.go` (one dispatch line) | `describe/layouts` routes |
| `internal/platform/layout_admin.go`, `cmd/salescompel/layout.go` (+ tests) | Store methods and the `layout` CLI |
| `internal/platform/oauth_web_client.go`, `oauth_store.go` (one branch) | Constant `SalesCompelWeb` client |
| `internal/platform/session_http.go` (+ test) | `/candidate/session/*` |
| `api/candidate-openapi.yaml` | `describe/layouts` (x-source documented) and session endpoints (candidate extension) |
| `web/src/session.ts`, `web/src/api.ts` | Session bootstrap, refresh, token holder, typed errors |
| `web/src/app/` (`AppFrame.vue`, `NavItem.vue`, `navigation.ts`, `HomePage.vue`, `SignedOut.vue`, `NotFound.vue`) | Frame and navigation (moved from `preview/`) |
| `web/src/records/` (`ObjectList.vue`, `RecordPage.vue`, `RelatedList.vue`, `RelatedListPage.vue`, `RecordForm.vue`, `LayoutSection.vue`, `FieldInput.vue`, `fields.ts`, `layout.ts`, `columns.ts`, `metadata.ts`) | Lists, record page, forms, layout and describe access |
| `web/src/router.ts` | New routes, `#/preview` redirects |
| `locales/messages/{en_US,fr,de,pt_BR,iw}.json` | New keys in all five catalogs (partial catalogs fall back to English) |
| `web/test/*.spec.ts`, `web/test/*.test.ts`, `web/playwright.config.ts` | Unit and browser tests |
| `compat/clients/node/src/candidate-layouts.ts` (+ test), acceptance wiring | JSforce `describeLayout` step |
| `docs/compat/plan-36-application-shell.md`, roadmap, paths index, Plan 13 spec | Record, gaps, visual acceptance |

Deleted: `web/src/connected/ConnectedApp.vue`, `connected/catalog.ts`,
`web/src/preview/` (fixtures, store, evidence, layout), `web/src/stores/preview.ts`
and their tests, once Tasks 7–11 replace them.

---

### Task 0: OpenSpec change

**Files:** `openspec/changes/plan-36-application-shell/`.

- [ ] Write `proposal.md`, `design.md` (the spec's maintainer decisions and
      builder calls), `tasks.md` mirroring this plan, and
      `specs/application-shell/spec.md` with one requirement per behaviour:
      session, navigation, list, record page, related lists, forms, layout
      storage, layout resolution, `describe/layouts`, CLI, RTL, keyboard.
      Requirement IDs `app-NN`, referenced from code as `// spec: app-NN`
      as Plans 29–34 do.
- [ ] Regenerate digests: `.git/sc-openspec-digest.py openspec/changes/plan-36-application-shell`.
- [ ] Commit `docs: add Plan 36 OpenSpec change`.

### Task 1: Observation and changelog review

**Files:** `docs/compat/plan-36-application-shell.md`, `docs/compat/sources.yaml`.

- [ ] Review Salesforce release notes since the Plan 34 review for page
      layouts, `describe/layouts`, Lightning record pages and related lists.
- [ ] If a trial-org session is available (CLEAN_ROOM.md), observe:
      `GET sobjects/Account/describe/layouts` (top-level keys, section and
      item keys, `relatedLists` keys) as System Administrator and as a user
      whose profile hides a field on the layout; the master record type ID;
      the standard Account and Contact layouts' sections and related lists.
      Capture shapes and key names only.
- [ ] Otherwise record each as `documented` with its source, and list it as
      a gap.
- [ ] Append sources to `docs/compat/sources.yaml` (keep existing bytes).
- [ ] Commit `docs: record Plan 36 observations and sources`.

### Task 2: Layout storage migration

**Files:** `internal/migration/migrations/00NN_layouts.sql`,
`internal/migration/migrate.go` (register), `internal/migration/layouts_test.go`,
`internal/platform/runtime_privileges.go`.

**Interfaces:**
- Produces: tables `sc_setup.layouts(tenant_id, id varchar(18) '00h…',
  object_id, name varchar(255), body jsonb, PRIMARY KEY(tenant_id,id),
  UNIQUE(tenant_id,object_id,name))` and
  `sc_setup.layout_assignments(tenant_id, profile_id, object_id, layout_id,
  PRIMARY KEY(tenant_id,profile_id,object_id))`. The FKs to objects and
  profiles cascade, and the FK to layouts is `ON DELETE RESTRICT`.

- [ ] Failing test `TestMigrationLayoutsUpgrade`: a Plan 34 database with
      two tenants migrates. Each tenant then has exactly "Account Layout"
      and "Contact Layout" whose bodies equal `layout.DefaultBody("Account")`
      and `layout.DefaultBody("Contact")` (Task 3), and no assignments.
- [ ] `TestMigrationLayoutsRLS`: both tables have RLS forced, the records
      login reads only its tenant's rows, and deleting an assigned layout
      fails with a foreign-key violation.
- [ ] Write the migration. The seeded bodies are literal JSON in the SQL
      (the migration is frozen once released). `TestMigrationLayoutsUpgrade`
      pins it to the Go defaults.
- [ ] Add both tables to `setupTables` in `runtime_privileges.go`, and
      grant the runtime role SELECT only.
- [ ] Run `go test ./internal/migration/ ./internal/platform/ -run 'Layout|Privilege'`. Expected: PASS.
- [ ] Commit `feat: add page layout storage`.

### Task 3: Layout package

**Files:** `internal/layout/{body,validate,resolve,generate,seed}.go` and
tests; `internal/metadata/seed.go`.

**Interfaces:**
- Produces:
  - `type Body struct { Version int; Detail []Section; Edit []Section; Related []RelatedList }`
    (JSON `version`, `detailSections`, `editSections`, `relatedLists`).
    `Version` is `1`.
  - `type Section struct { Heading string; UseHeading bool; Columns int; Rows [][]string }`.
    `Rows` holds field API names, one row per slice, up to `Columns` per row.
  - `type RelatedList struct { Relationship string; Columns []string; Sort string; Limit int }`.
  - `type Layout struct { ID, Name, Object string; Body Body; Generated bool }`.
  - `func Validate(o metadata.Object, b Body) error`, which returns
    `contract.Invalid("INVALID_LAYOUT", …)`.
  - `func Resolve(ctx context.Context, db records.Executor, tenant, profileID string, o metadata.Object) (Layout, error)`.
  - `func Generated(o metadata.Object) Layout`.
  - `func DefaultBody(object string) Body` for `"Account"` and `"Contact"`.
  - `func SeedDefaults(ctx context.Context, tx pgx.Tx, tenant string) error`.

- [ ] Failing tests in `validate_test.go`. These are rejected: unknown
      field, unknown relationship, `Columns` not 1 or 2, a row longer than
      `Columns`, the same field twice in detail sections, `Limit` outside
      1–50, a related column not on the child object, `Version` not 1. A
      valid default body passes.
- [ ] `resolve_test.go` (DB) checks the resolution order. The profile's
      assigned layout comes first. Next is the object's "<Label> Layout".
      Otherwise the result is `Generated`, with `Generated: true`.
- [ ] `TestGeneratedLayoutForNewCustomObject`: a custom object made with
      `metadata` admin after setup resolves to one two-column section with
      all fields in describe order, plus one related list per child
      relationship whose column is the child's name field.
- [ ] `Resolve` returns stored bodies unfiltered. Per-caller filtering is
      Task 4's `ForCaller`.
- [ ] Implement. `DefaultBody("Account")`: section "Account Information"
      (2 columns) with Name, OwnerId, Phone, Website, Type, Industry and
      the rest of Account's seeded fields in describe order. Section
      "Address Information" holds BillingAddress and ShippingAddress.
      Related list Contacts has columns Name, Title, Email, Phone, sort
      Name, limit 5. `DefaultBody("Contact")`: section "Contact
      Information" with Name, AccountId, OwnerId, Title, Email, Phone,
      and section "Address Information" with MailingAddress. No related
      lists until Plans 37–41. Use only fields the seeded catalog has, and
      drop any above that it lacks.
- [ ] Call `layout.SeedDefaults` from `metadata.SeedTenant`, so new tenants
      match migrated ones.
- [ ] Run `go test ./internal/layout/ ./internal/metadata/`. Expected: PASS.
- [ ] Commit `feat: add page layout model, validation and resolution`.

### Task 4: `describe/layouts` endpoint

**Files:** `internal/layout/describe.go` (+ test),
`internal/platform/http_layouts.go` (+ `http_layouts_test.go`),
`internal/platform/http.go`, `api/candidate-openapi.yaml`.

**Interfaces:**
- Consumes: `layout.Resolve`, `records.Describe(p, object)`.
- Produces: `func layout.ForCaller(l Layout, d records.Object /* caller's describe */, children map[string]records.Object) DescribeLayouts`,
  serialized in Salesforce's shape (spec, "Read API").
  `const MasterRecordTypeID = "012000000000000AAA"`.

- [ ] Failing test `TestDescribeLayoutsShape`: as System Administrator, the
      response has `layouts[0].id`, `detailLayoutSections[].layoutRows[].layoutItems[].layoutComponents[0]`
      `{type:"Field",value:"Name"}`, `editLayoutSections`, `relatedLists[0]`
      with `name:"Contacts"`, `sobject:"Contact"`, `field:"AccountId"`,
      `limitRows:5`, `recordTypeMappings` holding only the master, and
      `recordTypeSelectorRequired:false`.
- [ ] `TestLayoutSkipsMissingAndUnreadableItems`: hide `Phone` from Standard
      User with field permissions, and delete a custom field named in a
      stored layout. Standard User's response has neither, and no empty
      `layoutItems`. A field readable but not editable has
      `editableForUpdate:false`.
- [ ] `TestDescribeLayoutsRecordType`: `describe/layouts/012000000000000AAA`
      returns the single layout. Any other ID returns 404 `NOT_FOUND`. A
      hidden object returns 404, as describe does.
- [ ] Implement, with dispatch in `http.go` beside `describe`
      (`parts[2] == "describe" && len(parts) >= 4 && parts[3] == "layouts"`)
      calling `handleDescribeLayouts` in `http_layouts.go`.
- [ ] Add both paths to `api/candidate-openapi.yaml` with `x-source:
      documented`. List unserved properties in the description.
- [ ] Run `go test ./internal/layout/ ./internal/platform/ -run 'DescribeLayouts|Layout|OpenAPI'`. Expected: PASS.
- [ ] Commit `feat: serve describe/layouts`.

### Task 5: `salescompel layout` CLI

**Files:** `internal/platform/layout_admin.go` (+ test),
`cmd/salescompel/layout.go` (+ `layout_test.go`), `cmd/salescompel/main.go`.

**Interfaces:**
- Produces: `func (s *Store) Layouts(ctx, tenant, object string) ([]LayoutInfo, error)`,
  `SetLayout(ctx, tenant, object, name string, body []byte) (string, error)`,
  `AssignLayout(ctx, tenant, object, profile, name string) error`,
  `DeleteLayout(ctx, tenant, object, name string) error`, and
  `ShowLayout(ctx, tenant, object, name string) ([]byte, error)`. Each write
  bumps `sc_setup.revisions` in the same transaction.
  `type LayoutInfo struct { ID, Object, Name string; Profiles []string }`.

- [ ] Failing tests in `layout_test.go`: `show` → `set` round-trip gives
      byte-identical `show` output. `set` with an invalid body exits
      non-zero, prints the `INVALID_LAYOUT` message and stores nothing.
      `assign` to an unknown profile or layout fails. `delete` of an
      assigned layout fails with "layout is assigned to: Standard User".
      `list` prints `id\tobject\tname\tprofiles` sorted by object then name.
- [ ] `TestSetLayoutBumpsRevision`: the revision increases, and a cached
      policy reload sees the new layout.
- [ ] Implement, following `sharing.go`'s flag style. Add `case "layout":`
      to `main.go`.
- [ ] Run `go test ./cmd/salescompel/ ./internal/platform/ -run Layout`. Expected: PASS.
- [ ] Commit `feat: add the layout CLI`.

### Task 6: Web client and session endpoints

**Files:** `internal/platform/oauth_web_client.go`, `oauth_store.go`
(`LookupApp` branch), `oauth_tokens.go` (allow the constant client where
`PlatformCLIClientID` is special-cased), `session_http.go` (+
`session_http_test.go`), `http.go` (dispatch under `o.PublicURL != ""`),
`api/candidate-openapi.yaml`.

**Interfaces:**
- Produces: `const WebClientID = "SalesCompelWeb"`, with redirect
  `<PublicURL>/candidate/session/callback`, scopes `api refresh_token`, and
  grants `authorization_code refresh_token`.
- Cookies: `sc_session_req` (PKCE verifier, state and return route, 10
  minutes, `Path=/candidate/session/callback`) and `sc_session` (refresh
  token, `Path=/candidate/session`). Both are `HttpOnly`, `SameSite=Strict`,
  and `Secure` unless the public URL is loopback HTTP.
- `POST /candidate/session/token` returns 200 with
  `{"accessToken","expiresIn","user":{"id","name","username","language","locale","timeZone"}}`,
  or 401 `{"error":"no_session"}`.
- Both POSTs require `X-SalesCompel-Session: 1` and an `Origin` equal to
  the public URL. Otherwise they return 403.

- [ ] Failing tests in `session_http_test.go`:
  - `TestSessionStartRedirects`: 302 to `/services/oauth2/authorize` with
    `client_id=SalesCompelWeb`, `code_challenge_method=S256`, a matching
    `state`, and the request cookie set.
  - `TestSessionStartRejectsForeignReturn`: `return` values `//evil.example`,
    `https://evil.example`, `javascript:alert(1)`, `%2F%2Fevil.example` and
    `/#/o/Account` (not a hash route) are all stored as `#/`. `#/o/Account`
    is kept.
  - `TestSessionCallback`: a wrong or missing `state` gives 400 and no
    cookie. A valid one sets `sc_session` with the flags above and 302s to
    `/` + the return route.
  - `TestSessionToken`: it returns an access token that works on
    `/services/data/v65.0/sobjects`. Without the header or with a foreign
    `Origin` it returns 403. Without a cookie it returns 401.
  - `TestSessionTokenAfterDeactivation`: after `DeactivateUser`, `token`
    returns 401 and clears the cookie.
  - `TestSessionLogout`: the refresh token is revoked (introspect
    inactive) and the cookie is cleared with `Max-Age=0`.
  - `TestSessionCrossTenant`: a session's token never reads another
    tenant's records.
- [ ] Implement. `start` reuses Plan 26's verifier and state helpers.
      `callback` calls `RedeemCode` with `WebClientID`. `token` calls
      `RefreshAccess`, then reads the user's name, language, locale and time
      zone from `sc_setup.users`.
- [ ] Add the four paths to the OpenAPI file as `x-candidate-extension: true`.
- [ ] Run `go test ./internal/platform/ -run 'Session|OAuth'`. Expected: PASS
      (the Plan 26 OAuth tests stay green).
- [ ] Commit `feat: add browser sessions for the web app`.

### Task 7: App frame, session and navigation

**Files:** `web/src/session.ts`, `web/src/api.ts`, `web/src/app/*`,
`web/src/router.ts`, `web/src/main.ts`, `web/src/App.vue`, catalogs,
`web/test/navigation.test.ts`, `web/test/session.test.ts`.

**Interfaces:**
- Produces:
  - `session.ts`: `bootstrap(): Promise<SessionUser | null>`,
    `signIn(returnRoute: string): void` (navigates to
    `/candidate/session/start?return=`), `signOut(): Promise<void>`,
    `accessToken(): Promise<string>` (refreshes 60 s before expiry and once
    after a 401), and `onSessionEnded(cb: (reason: "expired" | "signedOut") => void)`.
    `SessionUser` mirrors the token response's `user`.
  - `api.ts`: `api<T>(path, method?, data?, signal?)` gets its token from
    `accessToken()` and throws `ApiError { status: number; code: string; fields: string[] }`.
    `setToken` goes away.
  - `app/navigation.ts`: `liveNavigation(items: NavItem[], sobjects: ObjectSummary[]): NavItem[]`.
    `NavItem` gains `object?: string` and `state: "live" | "planned"`. Map:
    leads→Lead, contacts→Contact, accounts→Account, opportunities→Opportunity,
    products→Product2, priceBooks→Pricebook2. Custom objects (names ending
    `__c`) that are queryable go into an `objects` group sorted by
    `labelPlural`.
- [ ] Failing unit tests. `navigation.test.ts`: Accounts and Contacts are
      live when present. Leads stays planned without `Lead`, and goes live
      when `Lead` is added. A custom object appears under `objects`. A
      non-queryable object doesn't appear. `session.test.ts` (fetch
      mocked): a 401 on `token` triggers `onSessionEnded("expired")`, a
      refresh happens before expiry, and `signOut` clears the token.
- [ ] Move `PreviewLayout.vue`/`PreviewNavItem.vue` to `app/AppFrame.vue` and
      `app/NavItem.vue`. Planned items are not links and have
      `aria-disabled="true"` and a visible "Planned" label. The live item
      has `aria-current="page"`. Add a skip link to `#main`.
- [ ] Routes from the spec table, with `#/signed-out` and `#/` (Home).
      `router.beforeEach` waits for `bootstrap()` and sends signed-out users
      to `#/signed-out?return=<route>`. After navigation, focus moves to
      `h1` and `document.title` updates.
- [ ] `<html lang dir>` follows the session user's language, then the
      stored preference.
- [ ] Run `npm --prefix web test` and `npm --prefix web run build`. Expected: PASS.
- [ ] Commit `feat: connect the app frame to the session and live navigation`.

### Task 8: Object lists

**Files:** `web/src/records/{ObjectList.vue,columns.ts,metadata.ts}`,
`web/test/columns.test.ts`, catalogs.

**Interfaces:**
- Produces: `metadata.ts`: `describe(object)`, `layouts(object)` and
  `sobjects()`, cached per session and cleared on sign-out.
  `columns.ts`: `listColumns(d: Description, l: DescribeLayout): Field[]` (the
  name field plus the first four readable layout fields that are not the
  name, `textarea` or compound) and `listQuery(object, cols, sort, dir): string`
  (`ORDER BY <sort> <dir> NULLS LAST, Id`, lookups as `<Relationship>.Name`).
- [ ] Failing `columns.test.ts`: the column choice skips textarea,
      compound and unreadable fields. The query for Account sorted by Name
      descending is
      `SELECT Id,Name,Owner.Name,Phone,Website,Type FROM Account ORDER BY Name DESC NULLS LAST, Id`
      (adjust to Task 3's final Account body). Lookups use the relationship
      name.
- [ ] Implement `ObjectList.vue`: 50 rows a page, a "Load more" button
      using `nextRecordsUrl`, sortable headers with `aria-sort`, name and
      lookup links, "New" only when `createable`, and localized empty,
      loading and error states. Errors show `ApiError.code` with a
      localized message.
- [ ] Run unit tests and build. Expected: PASS.
- [ ] Commit `feat: add object lists`.

### Task 9: Record page and related lists

**Files:** `web/src/records/{RecordPage.vue,LayoutSection.vue,RelatedList.vue,RelatedListPage.vue,layout.ts}`,
`web/test/layout.test.ts`, catalogs.

**Interfaces:**
- Produces: `layout.ts`: `sections(l: DescribeLayout, mode: "detail" | "edit"): ViewSection[]`
  (edit falls back to detail) and `relatedQuery(rl: RelatedList, parentId: string, limit: number): string`.
- [ ] Failing `layout.test.ts`: sections keep order and columns. Edit falls
      back to detail when `editLayoutSections` is empty. `relatedQuery`
      for Contacts on an Account ID gives
      `SELECT Id,Name,Title,Email,Phone FROM Contact WHERE AccountId = '<id>' ORDER BY Name NULLS LAST, Id LIMIT 5`,
      with the ID checked against `/^[a-zA-Z0-9]{15,18}$/` before use.
- [ ] Implement `RecordPage.vue`: collapsible headings (`aria-expanded`),
      values through `formatValue`, lookup links, formatted compound fields,
      Edit and Delete by describe flags, and an accessible confirm dialog
      (focus trap, Escape cancels, focus returns). A
      "Stored, not enforced" panel lists stored fields from
      `candidate/sobjects/{o}/storedFields`. A 404 renders the shared
      `NotFound`.
- [ ] `RelatedList.vue`: the first 5 rows, "View all" →
      `#/r/:object/:id/related/:relationship`, and "New" →
      `#/o/<child>/new?parent=<field>:<id>`. It is left out when the child
      isn't readable. `RelatedListPage.vue` pages through all rows the way
      `ObjectList` does.
- [ ] Run unit tests and build. Expected: PASS.
- [ ] Commit `feat: add record pages and related lists`.

### Task 10: Create and edit forms

**Files:** `web/src/records/{RecordForm.vue,FieldInput.vue,fields.ts}` (moved
from `connected/`), `web/test/fields.test.ts` (moved), `web/test/form.test.ts`,
catalogs.

**Interfaces:**
- Consumes: `sections(l, "edit")`, the existing `isRequired(f, creating)`,
  `changedFields`, `toApiValue` and `fromApiValue`.
- Produces: `parentPrefill(query: string, d: Description): Record<string, string> | null`
  (accepts only `<field>:<id>` where the field is a createable reference).
- [ ] Failing `form.test.ts`: `parentPrefill("AccountId:001…", contactDescribe)`
      returns `{AccountId:"001…"}`. An unknown field, a non-reference
      field or a malformed ID returns `null`. The moved `fields.test.ts`
      passes unchanged.
- [ ] Implement `RecordForm.vue`: layout edit sections, `createable` or
      `updateable` per mode, and only changed fields sent on edit. Server
      field errors (`ApiError.fields`) map to their inputs with
      `aria-invalid` and `aria-describedby`, focus goes to the first
      error, other errors show at the top. Cancel goes back. Leaving dirty
      asks first (router guard and `beforeunload`).
- [ ] Run unit tests and build. Expected: PASS.
- [ ] Commit `feat: add layout-driven create and edit forms`.

### Task 11: RTL, keyboard, accessibility checks and removals

**Files:** `web/src/style.css`, `theme.css`, `web/src/app/*`,
`web/src/records/*`, `web/src/router.ts`, `web/package.json` (+ lock),
`web/test/a11y.spec.ts`; delete the old connected and preview files.

- [ ] Replace physical CSS properties with logical ones across `app/` and
      `records/`. Directional icons get `.flip-rtl`
      (`[dir=rtl] .flip-rtl { transform: scaleX(-1) }`). IDs, emails, URLs,
      phone numbers and code render in `<bdi>` or `dir="ltr"`.
- [ ] Live regions announce sort changes, "Load more" results, save and
      delete outcomes, and form error counts.
- [ ] Add `@axe-core/playwright` (dev) and `a11y.spec.ts`: Home, list,
      record, form, signed-out and not-found pages, in light and dark, in
      `en_US` and `iw`. It fails on any `serious` or `critical` violation.
- [ ] `#/preview/...` routes redirect to the matching `#/o`/`#/r` route.
      Delete `ConnectedApp.vue`, `connected/catalog.ts`, the preview
      fixtures, store and evidence page, `stores/preview.ts`, and
      `preview.spec.ts` / `preview-store.test.ts`.
- [ ] Run `npm --prefix web test`, the build, and `sh scripts/check-file-size.sh`. Expected: PASS.
- [ ] Commit `feat: right-to-left, keyboard access and accessibility checks; retire the old pages`.

### Task 12: Browser E2E and client acceptance

**Files:** `web/test/app.spec.ts`, `web/test/app-security.spec.ts`,
`web/test/helpers/*`, `web/playwright.config.ts`; rewrite
`records.spec.ts`, `dynamic-schema.spec.ts`, `field-types.spec.ts` against the
new app; `compat/clients/node/src/candidate-layouts.ts` (+ test),
`scripts/check-candidate-acceptance.sh` wiring.

- [ ] `app.spec.ts`, parameterized over `en_US`, `fr`, `de`, `pt_BR`, `iw`:
      sign in through the login page, reload and stay signed in, open
      Accounts from the navigation, sort and load more, open an Account,
      see the Contacts related list, create a Contact from it (Account
      prefilled), edit it, delete it, and sign out (then `#/` goes to
      signed-out). Leads shows as planned and disabled. For `iw`, `html[dir=rtl]`
      holds and the navigation's bounding box is on the right. Save
      screenshots of each page type per theme and direction to the output
      directory.
- [ ] `app-security.spec.ts`:
      - `field hidden by field-level security never renders`: on list,
        record and form pages for Standard User.
      - `hidden record matches unknown id`: another user's Private Account
        URL and a made-up ID give identical `NotFound` text, and the hidden
        Account is missing from the list and related lists.
      - `session ends when the user is deactivated`: deactivate through the
        admin API mid-session, and the next navigation shows `#/signed-out`
        with the session-ended message.
      - `custom object works without a stored layout`: create one through
        the CLI fixture, and list, record and form all work.
- [ ] `candidate-layouts.ts`: unmodified JSforce
      `conn.sobject("Account").describeLayout()` returns the seeded layout's
      sections. After `salescompel layout assign` of a test layout to
      Standard User, a Standard User connection gets that layout. Register
      it as a required acceptance step.
- [ ] Update `testMatch` in `playwright.config.ts` for the new specs.
- [ ] Run `scripts/check-candidate-acceptance.sh --out "$TMP/acc.json"`.
      Expected: all required steps pass, with no new skips.
- [ ] Commit `test: add the application shell browser and client acceptance`.

### Task 13: Documentation, gaps and visual acceptance

**Files:** `docs/compat/plan-36-application-shell.md`,
`docs/compat/plan-27-dynamic-schema.md` (remove "token field until Plan 36"),
`docs/compat/README.md` (compatibility page), the roadmap (Plan 36
implementation record), `docs/paths/README.md`, the Plan 13 spec status line.

- [ ] Reference record: decisions, layout body format (version 1) with
      a CLI example, session endpoints, the `describe/layouts` served subset,
      and the gaps list from the spec. Each gap gets an ID `G36-NN`.
- [ ] **Maintainer step:** interactive visual acceptance (spec, "Plan 13
      visual acceptance"). Record the date, what was checked and the
      findings. Fix each finding in this task or record it as a follow-up.
      Then mark Plan 13's open item closed in its spec status line.
- [ ] Mark Plan 34's deferred browser leg (G34-17) closed by
      `app-security.spec.ts` in `docs/compat/plan-34-sharing.md`.
- [ ] Roadmap implementation record and paths-index update (Plan 36 landed,
      Plans 37, 38, 40 and 42 now unblocked by 36).
- [ ] Commit `docs: Plan 36 implementation record and visual acceptance`.
