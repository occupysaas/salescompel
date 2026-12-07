# Modal alignment and collapsible sidebar — design

Status: draft for maintainer approval (2026-12-07). Off the numbered
roadmap (no Plan number, no roadmap issue), like zeroauthy's
`console-ui-polish`. Branch `plan-ui-modals-sidebar`.

## Intent

`docs/ui-ux.md` sets the rules for modals, but its "Current state" section
says the web app doesn't follow them yet. Create, edit and record detail
are full pages. The six existing dialogs each repeat their own markup and
focus code, and most have no X. This plan moves the app onto the guide, so
people keep their place while they create, edit and look at records.

It also gives the app frame a sidebar that can be hidden and whose groups
read as headings, matching the zeroauthy console (its
`2026-12-02-zeroauthy-console-ui-polish` plan, Task 2).

## Goals

1. **One shared modal component** that implements every rule in
   `docs/ui-ux.md` under "Modals": the standard and full-page sizes, the
   closing rules, the title bar, body and footer layout, and the behaviour
   and accessibility rules.
2. **Every existing dialog uses it:** `DeleteDialog`, `LeaveDialog`,
   `CloseStageDialog`, `AddToCampaign`, `QuoteSync` and `RecordTypePicker`.
   The per-dialog focus traps and `dialog` styles go away.
3. **Screens addressed by a route open as modals over the page underneath.**
   Every current URL keeps working and opens the same screen:

   | Route | Becomes |
   | --- | --- |
   | `/r/:object/:id` | full-page modal, no footer |
   | `/o/:object/new` (incl. `?parent=`) | standard modal; record type choice is its first step |
   | `/r/:object/:id/edit` | standard modal |
   | `/r/Lead/:id/convert` | full-page modal with footer |
   | `/analytics/reports/new`, `/analytics/reports/:id/edit` | full-page modal |
   | `/analytics/dashboards/new`, `/analytics/dashboards/:id/edit` | full-page modal |

4. **The list view editor** (New View / Edit View on an object list), now an
   inline form, becomes a standard modal with its own address.
5. **Collapsible sidebar** (details below).
6. `docs/ui-ux.md` is updated: the layering rule below is added, and
   "Current state" says the app now follows the guide.

## Non-goals and anti-goals

- No URL changes and no server or API changes.
- No visual redesign beyond what the modal structure and sidebar need. No
  icon rail for the collapsed sidebar: it hides completely, as in zeroauthy.
- No new npm dependency. The modal stays on the native `<dialog>` element.
- **Anti-goals:** a modal that closes on a backdrop click; losing the list's
  scroll position, filters or selected view when a modal opens over it; a
  deep link or reload that lands on an empty page behind a modal; unsaved
  form data lost without the discard question; focus lost to `<body>` when
  a modal closes.

## Constraints

- Vue 3.5, vue-router 4.6 (hash history), pinia. Tests use `node:test`
  with Vite SSR loading (see `web/test/frame.test.ts`,
  `web/test/quote-dialog.test.ts`). Playwright specs live in `web/test/*.spec.ts`.
- Every new string goes into all five catalogs in `locales/messages/`
  (`en_US`, `fr`, `de`, `pt_BR`, `iw`), translated. Layout must work right
  to left (`iw`).
- No source file over 500 lines (`sh scripts/check-file-size.sh`).
- Local checks only: unit tests, web type check and build, file size and
  DCO. The Playwright suites and candidate acceptance run in CI after the
  finished branch is pushed (AGENTS.md).
- Commits signed off.

## Approaches

1. **Underlying-route rendering (chosen).** Each modal route carries
   `meta.modal` (`'standard'` or `'full'`) and a fallback for the page that
   goes underneath. The app frame renders the page underneath with
   `<RouterView :route="underlying">`, so it stays mounted, and renders the
   current route's component inside the shared modal. The page underneath
   is the one the person came from, kept in `history.state`, so it also
   survives a reload and back/forward. A deep link uses the fallback.
2. **Nested child routes of each list** (zeroauthy's `RouteModal`
   pattern). Rejected: record URLs (`/r/...`) don't sit under the list
   URLs (`/o/...`), and the guide asks for the page the person came from,
   which may be search results, Home, a related list or another record.
   Nesting would always show the object's list.
3. **Modals held in component state, without routes.** Rejected: the guide
   requires create, edit and detail modals to have addresses so links,
   reloads and the back button work.

## Design

### The shared modal (`web/src/app/AppModal.vue`)

- Props: `title` (string), `size` (`'standard' | 'full'`), `busy`
  (disables the X and footer while a write runs), `dirty` (unsaved
  changes), `initialFocus` (optional selector or element, for
  confirmations that focus their safe choice).
- Slots: default (body) and `footer`. No footer slot means no footer (only
  full-page modals may do this).
- Events: `close` when the person asks to close via X or Escape. If
  `dirty`, it first asks through the discard confirmation and closes only on
  Discard. Footer buttons are the caller's own and close by their own
  handlers. Cancel discards without asking.
- Uses `showModal()`. The `cancel` event (Escape) is prevented and routed to
  the same path as the X. Backdrop clicks do nothing. Tab and Shift+Tab are
  kept inside by one shared trap. On open, focus goes to the first field
  (or `initialFocus`); on close it returns to the opener if it is still in
  the document, otherwise to the `h1` of the page underneath.
- Title is an `h2` linked by `aria-labelledby`. X is at the inline end,
  named `action.close`. Only the body scrolls. Errors render in a
  `role="alert"` region just above the footer.
- Standard: about 36rem wide, height follows content up to the window.
  Full page: the window minus a small margin.
- Stacking: at most a modal over the page plus one confirmation, with the
  layering rule below.

`LeaveDialog` becomes a thin confirmation on top of `AppModal`
(Keep editing focused, Discard as the danger action) and is what `dirty`
uses. `DeleteDialog`, `CloseStageDialog`, `AddToCampaign`, `QuoteSync` keep
their public interfaces (`open`/`close`/`ask`, emitted events) so their
callers change as little as possible.

### Layering rule (added to `docs/ui-ux.md`)

A full-page **detail** modal acts as the page for stacking: an edit or
convert modal may open over it, and that modal's confirmation over that.
So the deepest stack is page → record detail → edit form → discard
confirmation. Forms never open from inside other forms.

### Route modals

- A route-modal host in `AppFrame` decides the underlying route:
  1. On navigation from a page (non-modal route) to a modal route, the page
     becomes the underlying route and its full path is saved in the new
     history entry's state.
  2. Navigating from one modal route to another keeps the same underlying
     page: a record link inside a detail modal changes that modal's
     content, and a form opened from a detail (Edit, Convert, a related
     list's New, New Quote) opens over the detail (layering rule). The host
     therefore tracks a stack of at most two layers under the topmost
     modal: the page, and optionally a detail modal. Both go in history
     state.
  3. On a reload or back/forward, the saved path is used. If there is none
     (deep link, pasted URL), the route's fallback is used:

     | Modal route | Fallback underneath |
     | --- | --- |
     | `/r/:object/:id` | `/o/:object` |
     | `/r/:object/:id/edit`, `/r/Lead/:id/convert` | the record's detail modal over `/o/:object` |
     | `/o/:object/new` | `/o/:object` |
     | `/o/:object/new?parent=<field>:<id>` | the parent's detail modal (object from the field's `referenceTo` in the child's describe) over that object's list; `/o/:object` if it can't be resolved |
     | `/analytics/reports/*` builders | `/analytics/reports` |
     | `/analytics/dashboards/*` builders | `/analytics/dashboards` |

  4. Navigating to a page route (sidebar link, global search, a
     related-list "view all" link) closes every modal. Unsaved changes ask
     first, as today (`onBeforeRouteLeave`).
- **Closing** (X, Escape, Cancel) goes to the layer below: the detail modal
  if the form was opened over it, otherwise the page underneath. It uses
  `router.back()` when the previous history entry is that layer, and
  `router.replace` otherwise, so closing never leaves the app.
- **After a write:**
  - create from a page: replace the form with the new record's detail
    modal over that page
  - create from a detail (related list New, New Quote): close back to that
    detail, whose related lists refresh, so the person keeps their place
  - edit: return to the detail modal
  - delete from detail: close to the page
  - convert: close to the Lead detail, which refreshes and shows the
    converted-lead banner (`RecordView` already renders it). The convert
    modal's own success state and "Back to lead" link go away.
  - builders: as today (the saved report or dashboard view page)
  
  The page underneath, and the detail modal when a form closes over it,
  reload their data.
- **Reload on close:** an `onModalClosed(callback)` composable. The object
  list, record detail, related list page, analytics lists, search results
  and Home register a refresh. They refresh in place without remounting,
  so scroll position, selected view and filters stay.
- **Page title and focus:** `updatePage()` today focuses `main h1` and sets
  `document.title`. With a modal open, the title comes from the topmost
  modal's `h2`, focus follows the modal rules above, and the route
  announcement still fires.
- Record detail, create and edit content (`RecordView`, `RecordForm`) lose
  their own `h1` and full-page Save/Cancel layout. In `RecordForm`, Save
  (primary, last) and Cancel go in the modal footer, and field errors and
  the top error stay inside the modal. Record actions (Edit, Convert, Delete,
  New Quote, Start Sync, Add to Campaign) stay in the detail's title bar,
  next to the X.
- `RecordTypePicker` stops being its own dialog. It becomes the first step
  inside the New modal (Next moves to the form; Cancel closes the New
  modal).
- `beforeunload` protection for dirty forms stays.
- **Unsaved-change tracking** extends to every form modal, as the guide
  requires: lead convert (`lead-convert-state.ts`), the report builder
  (`builder-state.ts`), the dashboard editor (`dashboard-state.ts`) and the
  list view editor gain a `dirty` flag (changed from what was loaded) and
  the same leave guard `RecordForm` has. Today only `RecordForm` has it.
- **Footers:** record create and edit have Cancel, then Save. Lead convert
  has Cancel, then Convert. The report builder has Cancel, Save As, then
  Save. The dashboard editor has Cancel, then Save. The report builder's
  Save As name form stays inline in the body (forms don't open from forms),
  with its own confirm button there. Record detail has no footer.

### List view editor

New View and Edit View open a standard modal over the list. The address is
a query parameter on the list route (name left to the builder; it must not
clash with existing list query parameters), for example
`#/o/Account?viewEditor=new` or `?viewEditor=<viewId>`. Save selects the
saved view and closes; Cancel and X close. Its existing Escape handling
moves into the modal.

### Sidebar

- **Group headings:** top-level groups without their own page (Sales,
  Service, Marketing, Objects) render as toggle buttons: bold, in
  `--p-accent`, with a chevron, `aria-expanded` and `aria-controls`. Groups
  start open. Opening one never closes another. A group holding the current
  page is always shown open, whatever its saved state.
- **Nested items** with their own page and a sub-menu (Contacts,
  Accounts) keep today's chevron behaviour: closed by default, not
  persisted.
- **Hiding the sidebar (wide screens):** a `‹` button in the sidebar's top
  row, next to the Workspace label, hides the sidebar, and the main area
  takes the full width. While it's hidden, a `☰` button at the inline start
  of the header (before the brand) shows it again. Both are `<button>`s with
  localized names, `aria-expanded` and `aria-controls="app-nav"`. Focus moves
  to the other button after each toggle. Both chevrons mirror in RTL
  (`flip-rtl`).
- **Narrow screens** (the existing breakpoint where the drawer appears):
  the drawer stays. Its text "Menu" button becomes the `☰` icon, keeping
  its accessible names (`preview.openNav` / `preview.closeNav`). The hidden
  state from wide screens doesn't apply there.
- **Persistence:** in the preferences store through `preferences-core`
  (errors swallowed, as for theme and locale):
  - `salescompel.sidebar`: `"collapsed"` or absent
  - `salescompel.navGroups`: JSON array of collapsed group keys

  Unavailable storage means the sidebar is shown and every group is open.

### Testing

- Unit (`node:test`, SSR or compiled-template style as in
  `quote-dialog.test.ts`):
  - modal closing rules: backdrop does nothing; X, Escape and footer close;
    X and Escape ask when dirty; disabled while busy
  - focus return
  - underlying-route resolution: from history state, each fallback, and
    the modal-to-modal cases
  - sidebar store with unavailable storage, and the current group always
    open
- Playwright: update every spec that visits create, edit, detail, convert,
  builder or list-view editor screens to find the dialog by role and name
  (`getByRole('dialog', { name: 'New Account' })`). Add journeys for: a deep
  link to an edit URL (list and detail behind it); create from a list
  returning to the new record over that list; closing returns to the list
  with its view and scroll kept; hiding and showing the sidebar surviving a
  reload; RTL modal layout. The `a11y.spec.ts` axe checks cover an open
  modal and the hidden sidebar. These run in CI only.

## Left to the builder

- Internal structure of the route-modal host and how `history.state` is
  written (vue-router `state` option or `router.options.history`).
- The list view editor's query parameter name.
- How to split work across tasks, provided each task leaves the app
  working and tests passing.
- Exact CSS values within the guide's sizes.

## Calls made in this design (for maintainer review)

- Report and dashboard **views** (`/analytics/reports/:id`,
  `/analytics/dashboards/:id`) and the related list page stay pages. Only
  the builders become modals, because the views are destinations like a
  list rather than detail over one.
- Lead convert is full-page with a footer, because it holds three record
  sections.
- The `‹` button sits next to the Workspace label instead of next to Home,
  because Home is still a planned (disabled) item.
- Edit opens over the record detail (layering rule) instead of replacing
  it, so closing the edit form returns to the detail.
- Creating from a detail (related list New, New Quote) returns to that
  detail after Save rather than opening the new record, so the person
  keeps their place. Creating from a list opens the new record.
- A successful lead convert closes to the Lead detail and its banner
  instead of showing the result inside the convert screen.
- Dirty tracking is added to lead convert, both builders and the list view
  editor, because the guide asks before discarding in every form modal.
