# SalesCompel — Design: Plan 36, live application shell

Status: draft for maintainer approval (2026-12-01). Issue #26. Brief:
`docs/paths/plan-36-application-shell.md`. Maintainer-only.

## Intent

SalesCompel has two half-apps in `web/`:

- `#/` (`web/src/connected/ConnectedApp.vue`) talks to the real server. You
  paste a bearer token, pick an object, and list, create, edit or delete
  records in one 477-line component. It has no navigation, no record page,
  no related lists and no layouts.
- `#/preview` (`web/src/preview/`) has the navigation and the look chosen in
  Plan 13: zeroauthy's visual family, a sidebar, "Planned" destinations, light
  and dark themes. Its data is fake fixtures.

Plan 36 turns them into one connected, metadata-driven CRM app that people
sign in to and use for real work. Plans 37–43 (Leads, Opportunities,
Products, Activities, Campaigns, List views, Reports) build their screens on
this shell, so it has to be a frame that new objects can join without
rewriting it.

It also closes the work Plan 13 left open: the interactive visual acceptance
the maintainer couldn't do on fixtures.

## Goals

1. **Sign-in.** People sign in through the existing OAuth login page (Plan
   26). Reloading the page keeps you signed in, and you can sign out.
2. **Navigation.** The preview's sidebar, driven by what the signed-in user
   can see. "Planned" destinations stay disabled until their plan ships.
3. **Lists.** A paged, sortable list of the records the user can see for
   each object.
4. **Record page.** Fields grouped into sections, and related lists, both
   from the record's page layout.
5. **Create and edit.** Forms that follow the same layout, with field-level
   security applied.
6. **Page layouts.** Stored per object, assigned per profile, served at
   Salesforce's `describe/layouts` endpoint, managed through a CLI.
7. **Right-to-left and keyboard access** meeting WCAG 2.2 AA.
8. **E2E.** Playwright drives every journey above in each of the five
   catalog languages (English, French, German, Brazilian Portuguese, Hebrew).
9. **Plan 13's visual acceptance**, done by the maintainer on the live app.

## Non-goals

- The sales objects themselves (Plans 37–41).
- Saved list views, filters and global search (Plan 42).
- Reports and dashboards (Plan 43).
- A browser layout editor. Layouts change through the CLI now and through
  Metadata API deploys after Plan 35.
- Single sign-on with an external OpenID Connect provider. It becomes its
  own small plan right after Plan 36 (see "Follow-up: single sign-on").
- Record types, compact layouts, the highlights panel, quick actions, custom
  buttons, inline editing on the record page, Recently Viewed, Chatter,
  favourites, Lightning App Builder pages, and apps and tabs metadata.

## Anti-goals

These make Plan 36 a failure even if it technically works:

- **The browser shows data the API would refuse.** The app gets everything
  through the same REST and SOQL paths as any client, under the user's own
  token. It has no privileged endpoint and does no filtering of its own that
  the server doesn't also enforce.
- **Tokens anywhere JavaScript can keep them.** No access or refresh token
  in `localStorage`, `sessionStorage`, Pinia, URLs or JavaScript-readable
  cookies.
- **Objects hard-coded into the shell.** Nothing in the shell names Account
  or Contact except seeded default layouts and the planned-destination map.
  Plan 37 must be able to light up Leads by seeding the object and its
  layout, without editing shell components.
- **A layout that grants access.** A layout decides placement only. A field
  the user can't read never renders, and a field they can't edit is read-only,
  whatever the layout says.
- **Silent loss of stored-not-enforced metadata.** Stored fields stay
  visibly marked, as the connected page does today.

## Constraints

- Vue 3, TypeScript, Vite, Pinia, Vue Router and vue-i18n as already pinned.
  No framework or toolchain upgrades on the side.
- Hash routing stays. The Go asset handler serves the index only at `/`, and
  real paths would need server fallback for little gain now.
- No source file over 500 lines (`scripts/check-file-size.sh`).
- New migrations take their number at merge time (CONTRIBUTING.md).
- Clean room: Salesforce behaviour comes from public documentation, and
  Task 1 observes on the trial org when a session is available. Otherwise the
  gap is logged.
- The roadmap's plan shape (§1) applies: observation, migration with an
  upgrade test, OpenAPI with `x-source`, runtime, localized UI, black-box
  tests in the acceptance script, docs.

## Approaches considered

**1. Turn the preview into the live app (chosen).** Keep the preview's frame,
navigation, list, detail and form components, and its theme and right-to-left
groundwork. Replace the fixture store with one that reads describe, layouts
and SOQL. Move the connected page's tested, already metadata-driven field
code (`fields.ts`, `FieldInput.vue`, change tracking, lookup options) into
the new forms, then delete the connected page and the fixtures. Plan 13's
visual acceptance then happens on the design it was meant to approve.

**2. Grow the connected page into the app.** Its data layer works, but it is
one component built around a single object. The preview's frame would be
rebuilt inside it, and the visual acceptance would apply to a redraw.

**3. Start a fresh app and borrow from both.** Cleanest structure, but it
throws away tested work on both sides. Plans 37–41 need a solid frame to add
objects to, not a new architecture.

The maintainer chose 1.

## Decisions the maintainer made

- **Plan 36 owns page layout storage** (not Plan 35). It adds the storage,
  the `describe/layouts` read endpoint, seeded defaults and per-profile
  assignment. Plan 35 later deploys and retrieves `Layout` metadata into and
  out of the same storage. See "Boundary with Plan 35".
- **Layouts change through the CLI** (and Plan 35 deploys later). No browser
  layout editor in Plan 36.
- **Layouts are assigned per profile.** Record-type assignment waits for
  record types.
- **The refresh token lives in an HttpOnly cookie** so reloads keep the
  session. The access token stays in memory.
- **Single sign-on is a separate follow-up plan**, built on plain OpenID
  Connect and tested against a zeroauthy container.

## Design

### Sign-in and session

The app uses the Plan 26 authorization-code flow with PKCE, through a small
first-party session layer on the server. Only the server ever holds the
refresh token.

**Built-in web client.** Alongside the constant `PlatformCLI` client, the
server has a constant public client for the app, `SalesCompelWeb`. Its single
redirect URI is `<public URL>/candidate/session/callback`, its scopes are
`api refresh_token`, and its grants are authorization code and refresh. It
appears in every tenant like `PlatformCLI` and can't be deleted. Usernames
are already unique across tenants, so the login page finds the tenant from
the username, as it does today.

**Session endpoints** (candidate-only, under `/candidate/session/`, described
in the OpenAPI file as candidate extensions, not Salesforce resources):

| Endpoint | Does |
| --- | --- |
| `GET /candidate/session/start` | Makes the PKCE verifier and `state`, keeps them in a short-lived HttpOnly cookie, and redirects to `/services/oauth2/authorize` for `SalesCompelWeb`. An optional `return` hash route is checked against an allowlist of app routes. |
| `GET /candidate/session/callback` | Checks `state`, exchanges the code server-side, sets the refresh cookie and redirects to the app at the saved route. |
| `POST /candidate/session/token` | Uses the refresh cookie to issue a fresh access token and returns it, with the user's ID, name, language, locale and time zone, in the body. |
| `POST /candidate/session/logout` | Revokes the refresh token and clears the cookie. |

**Cookie.** `HttpOnly`, `Secure` (except on loopback HTTP, as Plan 26
already allows), `SameSite=Strict`, `Path=/candidate/session`. The two POST
endpoints also require a custom request header (`X-SalesCompel-Session: 1`)
and a same-origin `Origin`, so a cross-site form can't drive them.

**In the app.** On load the app calls `POST /candidate/session/token`. If
that works it holds the access token in a module variable (as `api.ts` does
today, never in Pinia) and refreshes it shortly before it expires, or once
after a 401. If it fails, the app shows a signed-out page with a "Sign in"
button that goes to `/candidate/session/start`. Signing out calls `logout`
and drops the in-memory token. A deactivated user or a revoked token lands on
the signed-out page with a message, not an error dump.

Plan 26's token lifetimes, lockout and non-rotating refresh tokens are
unchanged. Rotation stays a recorded gap.

### Navigation

The preview's `navigation.ts` structure stays: Home, the Sales group (Leads,
Contacts, Accounts, Opportunities, Products, Price Books, Calendar,
Analytics, Invoices, Video Calls) and the rest.

- Each sales destination maps to an object API name (Leads → `Lead`,
  Opportunities → `Opportunity`, and so on). It is **live** when that object
  appears in `GET sobjects` for this user and is queryable. Otherwise it stays
  **planned**: visible, disabled, with a "Planned" label and no link. Plan 37
  lights up Leads just by seeding `Lead`.
- Destinations with no object (Home, Calendar, Analytics, Invoices, Video
  Calls) stay planned until their plan changes the map.
- **Custom objects** the user can query appear under an "Objects" group,
  sorted by plural label. (Builder's call where the group sits.)
- The preview's "Recently viewed", "My accounts" and similar sub-items stay
  planned. They belong to Plan 42's list views.
- Navigation is a `<nav>` landmark. The current destination has
  `aria-current="page"`, and disabled items are announced as unavailable.

### Routes

| Hash route | Page |
| --- | --- |
| `#/` | Home: a short signed-in landing page with links to the live objects (the full Home stays planned) |
| `#/o/:object` | Object list |
| `#/o/:object/new` | New record (optional `?parent=<field>:<id>` to prefill a lookup from a related list) |
| `#/r/:object/:id` | Record page |
| `#/r/:object/:id/edit` | Edit record |
| `#/r/:object/:id/related/:relationship` | Full related list |
| `#/signed-out` | Signed-out page |

`:object` is the API name, matched case-insensitively and shown canonical.
Unknown objects, unknown IDs and hidden records all show the same accessible
not-found page, so the UI never confirms that a hidden record exists. The
server already returns 404 for hidden records (Plan 34). `#/preview/...`
routes redirect to their live counterparts for one release, then go.

### Lists

- `SELECT Id, <columns> FROM <object> ORDER BY <sort> NULLS LAST, Id` through
  the existing query endpoint, paged with `nextRecordsUrl` (a "Load more"
  button, 50 rows a page).
- **Columns:** the record name field, then the first four fields from the
  user's layout's first detail section that the user can read and that aren't
  the name, textareas or compound fields. Plan 42 replaces this with list
  views.
- **Sorting:** clicking a sortable column header sorts by it, and clicking
  again reverses it. The header carries `aria-sort`.
- Name cells link to the record page. Lookup cells show the related record's
  name (via a parent path in the SOQL) and link to it.
- A "New" button appears only when the object is createable for the user.
- Empty, loading and error states are localized. Errors show the server's
  error code and a localized message, never the raw response.

### Record page

- Fields come from the layout's detail sections, in order, in one or two
  columns as the section says. Each section heading can be collapsed,
  following `useHeading`.
- A field renders only if describe says the user can read it. Values use the
  existing `formatValue` (locale and currency aware). Lookups link to the
  related record, and compound Name and Address render formatted.
- **Related lists** come from the layout's related lists. Each runs its own
  SOQL on the child relationship (`WHERE <field> = :id`), shows the first 5
  rows with the layout's columns, and has a "View all" link to the full
  related list route and a "New" button that opens the child's new form with
  the parent lookup filled in. A related list whose child object or columns
  the user can't read is left out.
- **Actions:** Edit (if updateable) and Delete (if deletable), with an
  accessible confirm dialog. No other buttons in Plan 36.
- **Stored fields:** stored-not-enforced definitions for the object show in a
  marked "Stored, not enforced" panel, as the connected page does today.

### Create and edit

- The form follows the layout's edit sections (`editLayoutSections`).
  Without them it follows the detail sections.
- Fields are editable per describe (`createable` on new, `updateable` on
  edit), and read-only otherwise. Required follows the existing `isRequired`
  rule, including Plan 34's create-only exemption for `OwnerId`.
- Edits send only changed fields (existing `changedFields`). Lookup pickers
  keep the current 200-option list with manual ID entry as the fallback.
  Better lookup search is Plan 42.
- Server field errors map back to their fields. Other errors show at the top
  of the form. Focus moves to the first error.
- Cancel returns to where you came from, and leaving with unsaved changes
  asks first.

### Page layouts

**Storage** (new migration, `sc_setup`, forced row-level security, runtime
grants like the other setup tables):

- `sc_setup.layouts`: `tenant_id`, `id` (prefix `00h`), `object_id`, `name`
  (unique per object), and `body jsonb`. The body holds detail sections,
  edit sections and related lists in a SalesCompel-defined, versioned shape
  validated in Go on write. Each section has a heading, `useHeading`, a
  column count (1 or 2) and rows of field items. Each related list has a
  child relationship name, columns, a sort field and a row limit.
- `sc_setup.layout_assignments`: `tenant_id`, `profile_id`, `object_id`,
  `layout_id`, unique per (profile, object). The foreign keys cascade on
  profile and object delete, and a layout can't be deleted while it is
  assigned.

On write, field names and relationship names must exist on the object. If a
field or object is later removed, the layout stays and the missing item is
skipped on read.

**Which layout a user gets.** The layout assigned to their profile for that
object, then the object's layout named "<Label> Layout", then a generated
layout. The generated layout uses the stable synthetic ID
`00h000000000000AAA` (valid 18-character checksum, no stored row) and puts every field in describe order in one
two-column section and every child relationship in a related list with the
child's name field as its column. Custom objects therefore work right away,
and an admin can store a real layout later.

**Seeded defaults** for Account and Contact ("Account Layout", "Contact
Layout"), with sections and related lists modeled on Salesforce's
documented standard layouts for the fields SalesCompel has (Contacts on
Account, for example). New tenants get them, and the migration seeds
existing tenants.

**Read API: `GET /services/data/vXX.X/sobjects/{object}/describe/layouts`**,
in Salesforce's documented response shape. The subset served:
`layouts[].id`, `detailLayoutSections`, `editLayoutSections` (sections with
`heading`, `useHeading`, `columns`, `rows`, `layoutRows[].layoutItems[]`
with `label`, `editableForNew`, `editableForUpdate`, `required`,
`placeholder` and `layoutComponents[]` of type `Field`), and `relatedLists`
(`name`, `label`, `sobject`, `field`, `columns`, `limitRows`, `sort`). It
also serves `recordTypeMappings` with only the master record type, and
`recordTypeSelectorRequired: false`. The response is already filtered for
the caller: unreadable fields and related lists are left out, and
`editableFor*` reflects field-level security. Fields not served are listed
in the OpenAPI file and on the compatibility page. `GET
.../describe/layouts/{recordTypeId}` accepts only the master record type ID.
The endpoint needs the same permissions as describe.

**CLI** (operator, `MIGRATION_DATABASE_URL`, like the other setup commands):

```
salescompel layout list   --tenant T [--object Account]
salescompel layout show   --tenant T --object Account --name "Account Layout"
salescompel layout set    --tenant T --object Account --name "Account Layout" --file layout.json
salescompel layout assign --tenant T --object Account --profile "Standard User" --name "Account Layout"
salescompel layout delete --tenant T --object Account --name "Old Layout"
```

`set` creates or replaces the layout from a JSON file in the body shape,
validating it first. `show` prints that shape, so `show` → edit → `set`
round-trips. Every write bumps the setup revision, so cached permissions and
layouts refresh.

### Boundary with Plan 35

Plan 35 (claim requested by genben-sb3 on #25) deploys and retrieves the
`Layout` metadata type. After this plan it maps `Layout` XML to and from
`sc_setup.layouts` and `layout_assignments` (assignments come from Profile
`layoutAssignments`). It doesn't add its own layout storage. Layout features
Plan 35 can parse but Plan 36 doesn't render (buttons, quick actions,
custom links, record types) are kept as stored, not enforced, for example in
an extra key of the body. Plan 35 owns that extension. This needs a comment
on #25 so the claimant knows before designing.

### Languages, right-to-left and keyboard

- **Language.** After sign-in, the app uses the user's `LanguageLocaleKey`
  and locale from the session response. The existing switcher changes it for
  this browser only (stored as a preference, as today). It doesn't write to
  the User record. (Builder's call; saving to the User can come later.)
  Field labels come from describe, and shell text comes from the catalogs.
  Partial catalogs fall back to English, as they do today.
- **Right-to-left.** `<html dir>` follows the language's `direction`. Styles
  use logical properties (`margin-inline-start`, `inset-inline-end`, and so
  on), so the sidebar, columns, arrows and form layout mirror. Directional
  icons flip, while IDs, code, numbers and email addresses stay
  left-to-right inside `<bdi>` or `dir="ltr"`.
- **Keyboard and screen readers.** A skip link, then landmarks (header,
  nav, main). Every action can be reached and used from the keyboard in a
  sensible order. On each route change, focus moves to the page heading and
  the title is announced. Dialogs trap focus and return it on close. Focus is
  visible in both themes. List sorting, "Load more" and form errors are
  announced through live regions. Contrast meets AA in light and dark.
- **Automated checks.** Playwright runs `@axe-core/playwright` on each page
  type, in light and dark, in English and Hebrew, and fails on any serious or
  critical violation. (New dev dependency, builder's call to confirm.)

### Plan 13 visual acceptance

When the app is otherwise done, the maintainer reviews it interactively:
light and dark, English and Hebrew, desktop and a narrow window, using the
keyboard only for one full journey. Findings are fixed or recorded as
follow-ups. The result is recorded in the Plan 36 compatibility doc, which
closes Plan 13's open item. Playwright also saves screenshots of each page
type in each theme and direction as evidence. They're not golden-image
tests.

### What gets deleted

`web/src/connected/ConnectedApp.vue`, `catalog.ts` once its functions have
moved, the preview fixtures, preview store and evidence page, and the
`#/preview` routes after their one-release redirect. Tests that drive the
old pages (`records.spec.ts`, `dynamic-schema.spec.ts`,
`field-types.spec.ts`, `preview.spec.ts`) are rewritten against the new app
with equal or wider coverage, not dropped. The imported-UI work from Plan 21
is untouched.

## Testing and acceptance

- **Go:** layout storage, validation, resolution order (profile → default →
  generated), the `describe/layouts` shape and field-level-security
  filtering, CLI round-trip, migration upgrade test, session endpoints
  (state and PKCE checks, cookie flags, the custom header and Origin checks,
  refresh, logout, deactivated user, cross-tenant isolation).
- **Unit (web):** navigation live/planned mapping, list column choice,
  layout-to-form mapping, route parsing.
- **Playwright, in each of the five languages:** sign in through the login
  page, reload and stay signed in, navigate to Accounts, sort and page the
  list, open an Account, see its Contacts related list, create a Contact from
  it with the Account filled in, edit it, delete it, sign out. One planned
  destination is shown disabled. Hebrew asserts `dir="rtl"` and mirrored
  layout.
- **Security in the browser.** A Standard User with a field hidden by
  field-level security never sees it on list, record or form pages. A user
  without access to another user's Private Account gets the not-found page
  from its URL and doesn't see it in lists or related lists. This is the
  browser leg Plan 34 deferred.
- **Unmodified client:** JSforce `sobject('Account').describeLayout()` reads
  the seeded layout and a CLI-assigned profile layout, in the acceptance
  script.
- **Candidate acceptance** passes in full, with the browser legs moved to
  the new app.

## Follow-up: single sign-on

A separate small plan, right after Plan 36. It lets an admin add an OpenID
Connect identity provider whose button appears on the login page. Users are
matched to existing Users by Federation ID, with no automatic account
creation. It uses only authorization code with PKCE, discovery and ID-token
checks, the parts zeroauthy is OpenID-certified for, so any standard
provider works. A seeded zeroauthy container runs its E2E tests, and gaps
found in zeroauthy are logged there. SalesCompel builds no MFA, password
reset or social login of its own. The maintainer decides its number and adds
it to the roadmap and paths index.

## Left to the builder

- Exact JSON body shape for layouts (versioned, documented in the compat
  doc), and the seeded Account and Contact field arrangements.
- Component breakdown under `web/src/` (the 500-line limit applies), store
  shape, and where the "Objects" group sits in the navigation.
- Access-token refresh timing and the exact signed-out and error wording.
- Whether the `#/preview` redirects ship or the routes simply go, if no
  one depends on them.
- The order of tasks in the plan, keeping Task 1 (observation) first.

## Recorded gaps (go on the compatibility page)

No layout editor. No record types, compact layouts, highlights panel,
buttons or quick actions. Only the master record type in `describe/layouts`.
No inline editing. No list views or Recently Viewed (Plan 42). Refresh
tokens still don't rotate (Plan 26's gap, unchanged). The app doesn't save a
language choice to the User.
Single sign-on is in the follow-up plan.
