# Modal Alignment and Collapsible Sidebar Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Move the web app onto the modal rules in `docs/ui-ux.md` (one shared modal; create, edit, detail, convert, builders and the list view editor as modals over the page underneath) and make the sidebar collapsible with accent group headings, as in zeroauthy's console.

**Architecture:** Modal routes carry `meta.modal` and `meta.kind`. A pure module (`modal-layers.ts`) decides which page, and optionally which record detail, sits under the current modal. `route-modal.ts` keeps those layers in `history.state` so reloads and back/forward keep them. `AppFrame` renders the page with `<RouterView :route>` so it stays mounted, and renders each modal route in its own `<RouterView>`. Each screen wraps itself in the shared `AppModal`. Sidebar state lives in the preferences store and is persisted through `preferences-core`.

**Tech Stack:** Vue 3.5, vue-router 4.6 (hash history), pinia 3, vue-i18n 11, Vite 7. Unit tests use `node:test` (`npm --prefix web test`), and Playwright specs are in `web/test/*.spec.ts`, which CI runs.

**Spec:** `docs/superpowers/specs/2026-12-07-ui-modals-sidebar-design.md`

## Global Constraints

- Every current URL keeps working and opens the same screen. No server or API changes. No new npm dependency. Native `<dialog>` + `showModal()` only.
- A modal never closes on a backdrop click. X and Escape take the same path, and both ask before discarding when there are unsaved changes. Footer Cancel discards without asking. While `busy`, the X and the footer are disabled.
- At most: page → record detail modal → form modal → one confirmation.
- Every new string is translated into all five catalogs in `locales/messages/` (`en_US`, `fr`, `de`, `pt_BR`, `iw`). The layout works RTL (`iw`). Chevrons use the existing `flip-rtl` class.
- Labels are separate elements tied to controls with `for`/`id`. Never wrap a `select` in its `label` in new markup.
- localStorage keys: `salescompel.sidebar` (`"collapsed"` or absent) and `salescompel.navGroups` (a JSON array of collapsed group keys). Storage errors are swallowed.
- No source file over 500 lines (`sh scripts/check-file-size.sh`).
- Local checks per task: the task's unit tests, `npm --prefix web test`, `npm --prefix web run build` (vue-tsc + vite), `sh scripts/check-file-size.sh`, and `sh scripts/check-dco.sh`. **Never run Playwright or `scripts/check-candidate-acceptance.sh` locally.** Playwright spec edits are checked in CI after the push.
- Work on local branch `plan-ui-modals-sidebar` from `main`. Every commit uses `git commit -s` and ends with the session's attribution trailers. Push only after Task 9.

## Review Focus

1. **Deep link to an edit URL** (`#/r/Account/<id>/edit` in a fresh tab): the Account list, the Account detail and the edit form are stacked in that order, and X returns to the detail. Pinned by the `fallbackLayers` tests in Task 3 and by a Playwright journey in Task 4.
2. **Browser Back while a modal is open:** Back goes to the layer below without a stray history entry, and a dirty form asks first. Pinned in Task 3 (`closeTarget` + back-or-replace test) and Task 4 (Playwright: dirty edit, Back, "Keep editing").
3. **A record link inside a detail that opens a different object's record** (Account detail → Contact): the modal content changes and the page underneath stays the Account list. X goes back to that list. Pinned in Task 3 (`nextLayers` detail→detail).
4. **Session ends while a modal is open:** the signed-out redirect isn't blocked, and the layers are cleared. Pinned in Task 3 (`nextLayers` to a non-modal route returns `null`) and in `RecordForm`'s existing `ended` path, which Task 4 keeps.
5. **localStorage unavailable or holding junk** (`navGroups` = `"{"`): the sidebar shows and every group is open. Pinned in Task 8.

---

### Task 1: Shared modal component

**Files:**
- Create: `web/src/app/focus-trap.ts`, `web/src/app/ModalShell.vue`, `web/src/app/AppModal.vue`, `web/test/support/sfc-renderer.ts`, `web/test/modal.test.ts`
- Modify: `web/src/records/LeaveDialog.vue` (rebuild on `ModalShell`), `web/src/records/path-state.ts` (`dialogTabStops` moves to `focus-trap.ts` and is re-exported from here so `path-state.test.ts` still passes)

**Interfaces:**
- Produces:
  - `focus-trap.ts`:
    - `tabStops<T extends { type: string; name: string; checked?: boolean; disabled: boolean }>(controls: T[]): T[]`, which is today's `dialogTabStops` renamed.
    - `wrapFocus(stops: HTMLElement[], active: Element | null, shift: boolean): HTMLElement | null` returns the element to focus when Tab or Shift+Tab must wrap. Otherwise it returns `null`.
    - `TABBABLE = 'a[href], button, input, select, textarea, [tabindex]:not([tabindex="-1"])'`
  - `ModalShell.vue`, the structure, focus and keyboard handling with no dirty logic:
    - props: `title: string`, `size?: 'standard' | 'full'` (default `'standard'`), `busy?: boolean`, `initialFocus?: string` (a CSS selector inside the body), `error?: string`
    - emits: `close` (X or Escape, only when not `busy`)
    - slots: `default` (body), `actions` (title bar, before the X), `footer`
    - expose: `open(): void` and `close(): void`. `close()` closes the dialog and returns focus to the opener if `opener.isConnected`, else to `document.querySelector('main h1')`.
    - Markup: `<dialog class="sc-modal" :class="size" aria-labelledby>`, containing a header (`h2` with `data-modal-title`, the `actions` slot, and an X `button` with `aria-label="t('action.close')"`), `<div class="sc-modal-body">`, `<p role="alert" class="p-error">` when `error` is set, and `<footer>` only when the footer slot is used.
    - `@cancel.prevent` routes Escape to the X path. There is no click handler on the backdrop.
    - On open, focus goes to `initialFocus`, else the first tabbable control in the body, else the X.
    - CSS (scoped): standard `inline-size: min(36rem, calc(100vw - 2rem)); max-block-size: calc(100vh - 2rem)`; full `inline-size: calc(100vw - 2rem); block-size: calc(100vh - 2rem)`. The dialog is a flex column and only `.sc-modal-body` has `overflow: auto`. `::backdrop` is `rgb(0 0 0 / .45)`. The footer uses `display: flex; justify-content: flex-end; gap`.
  - `AppModal.vue`: `ModalShell` plus unsaved-change handling.
    - The same props, plus `dirty?: boolean` and `openOnMount?: boolean`.
    - The same emits. `close` is emitted only after `LeaveDialog.ask()` resolves `true` when `dirty`.
    - The same slots.
    - expose: `open()`, `close()`, and `requestClose(): Promise<boolean>` (the X path, callable by route screens for navigation guards).
  - `LeaveDialog.vue` keeps `ask(): Promise<boolean>` and `close(leave?: boolean)`. It is built on `ModalShell`: title `form.unsavedTitle`, body `form.unsavedHint`, footer Keep editing (`initialFocus`) and then Discard (class `p-danger`). Its X and Escape resolve `false`.
  - `test/support/sfc-renderer.ts`: `mountSfc(path: string, props: Record<string, unknown>, t: TestContext): Promise<{ root: FakeElement; focused: () => FakeElement | undefined; app: App }>`. This extracts the custom renderer and fake element from `quote-dialog.test.ts`, with `showModal`, `close`, `focus`, `find(tag)`, `findAll(selector-ish predicate)` and an `isConnected` flag. Point `quote-dialog.test.ts` at it as well.

- [ ] **Step 1: Write failing tests** in `web/test/modal.test.ts`, using `mountSfc` on `/src/app/AppModal.vue`:
  - `backdrop click does not close`: dispatch a click on the `dialog` element itself. `dialog.open === true` and no `close` was emitted.
  - `X and Escape close a clean modal`: clicking the X emits `close` once. Firing `cancel` (with `preventDefault` spied) emits `close` once, and `preventDefault` was called.
  - `X and Escape ask when dirty`: with `dirty: true`, X opens the Leave dialog (a second `dialog` with `open === true`) and nothing is emitted. Clicking Keep editing gives no emit, and focus is on the first modal's X. Clicking Discard emits `close` once.
  - `busy disables the X`: with `busy: true`, the X has `disabled: true`, and `cancel` emits nothing.
  - `focus returns to the opener, or to the page heading when the opener is gone`: after `open()` and `close()`, focus is on the opener element. When `opener.isConnected = false`, focus goes to the `main h1` stub.
  - `wrapFocus wraps both ways`: with stops `[a, b, c]`, Tab on `c` gives `a`, Shift+Tab on `a` gives `c`, and Tab on `b` gives `null`.
- [ ] **Step 2: Run** `cd web && node --experimental-strip-types --test test/modal.test.ts`. Expected: FAIL (modules missing).
- [ ] **Step 3: Implement** `focus-trap.ts`, `ModalShell.vue`, `AppModal.vue`, the rebuilt `LeaveDialog.vue`, the `path-state.ts` re-export and `test/support/sfc-renderer.ts`. Then switch `quote-dialog.test.ts` to the helper.
- [ ] **Step 4: Run** `npm --prefix web test && npm --prefix web run build`. Expected: all PASS, and the build succeeds.
- [ ] **Step 5: Commit** `feat(web): shared modal component with closing rules`.

### Task 2: Move the existing dialogs onto the shared modal

**Files:**
- Modify: `web/src/records/DeleteDialog.vue`, `web/src/records/CloseStageDialog.vue`, `web/src/records/AddToCampaign.vue`, `web/src/records/QuoteSync.vue`
- Test: `web/test/modal-dialogs.test.ts` (new), `web/test/quote-dialog.test.ts`, `web/test/path-state.test.ts` (unchanged and still passing)

**Interfaces:**
- Consumes: `AppModal` and `ModalShell` from Task 1.
- Produces: no new interfaces. Each dialog keeps its public surface:
  - `DeleteDialog`: props `busy`, emit `confirm`, expose `open/close`.
  - `CloseStageDialog`: emits `confirm/open/close`, expose `open/close`, and `close()` still returns whether it was open.
  - `AddToCampaign` and `QuoteSync`: emit `saved`.
  - Each drops its own `trap()` and scoped `dialog` CSS.
  - Footer order: Cancel then the primary action. Delete's primary uses `p-danger`. `initialFocus` is the Cancel button for Delete, CloseStage and QuoteSync, and the campaign field for AddToCampaign.
  - Titles: Delete `action.delete`, the others keep their current `h2` text.

- [ ] **Step 1: Write failing tests** in `modal-dialogs.test.ts`. For each of DeleteDialog, CloseStageDialog and AddToCampaign, after `open()` the dialog has an `h2[data-modal-title]` and an X named `Close`, and focus is on its safe choice. For DeleteDialog, with `busy: true` both the X and the Confirm button are disabled.
- [ ] **Step 2: Run** `cd web && node --experimental-strip-types --test test/modal-dialogs.test.ts`. Expected: FAIL (no `data-modal-title`).
- [ ] **Step 3: Rebuild the four components** on `AppModal`. QuoteSync keeps its rule that Escape doesn't close during the PATCH, which is now the `busy` prop.
- [ ] **Step 4: Run** `npm --prefix web test && npm --prefix web run build`. Expected: PASS. `quote-dialog.test.ts` and `path-state.test.ts` pass unchanged apart from the helper import.
- [ ] **Step 5: Update Playwright specs** that click inside these dialogs (`opportunities.spec.ts`, `campaigns.spec.ts`, `quotes.spec.ts`, `records.spec.ts`, `record-page.spec.ts`) to scope with `page.getByRole('dialog', { name: … })`. There's no local run.
- [ ] **Step 6: Commit** `refactor(web): existing dialogs use the shared modal`.

### Task 3: Route-modal layers, host and page refresh

**Files:**
- Create: `web/src/app/modal-layers.ts`, `web/src/app/route-modal.ts`, `web/test/modal-layers.test.ts`
- Modify:
  - `web/src/app/routes.ts`: add meta. Move the four analytics builder routes out of the `analytics` children to frame-level siblings with the same paths.
  - `web/src/router.ts`: call `installRouteModals(router)`.
  - `web/src/app/AppFrame.vue`: render the page and the modal routes.
  - `web/src/app/route-guard.ts`: make `updatePage` modal-aware.
  - `web/src/records/list-state.ts`: add `refresh()`.
- Test: `web/test/route-guard.test.ts` (extend), `web/test/object-list.test.ts` (extend)

**Interfaces:**
- Produces:
  - `modal-layers.ts` (pure, no Vue imports):
    - `interface Layers { page: string; detail?: string }`
    - `interface RouteLike { path: string; fullPath: string; params: Record<string, string | string[]>; query: Record<string, unknown>; meta: { modal?: 'standard' | 'full'; kind?: 'detail' | 'form' } }`
    - `isModal(r: RouteLike): boolean`
    - `nextLayers(to: RouteLike, from: RouteLike, fromLayers: Layers | null): Layers | null`, following these rules:
      1. `to` is not a modal: `null`.
      2. `from` is not a modal: `{ page: from.fullPath }`.
      3. A form from a detail: `{ page: fromLayers.page, detail: from.fullPath }`.
      4. A detail from a form: `{ page: fromLayers.page }`.
      5. Otherwise: `fromLayers`.
    - `parentReference(to: RouteLike): { field: string; id: string } | null` parses `?parent=<field>:<id>`.
    - `fallbackLayers(to: RouteLike, parentObject?: string): Layers` follows the spec's fallback table. Object names are `encodeURIComponent`-encoded.
    - `closeTarget(top: RouteLike, layers: Layers): string` returns `layers.detail` when `top.meta.kind === 'form'` and there is a detail. Otherwise it returns `layers.page`.
    - `shouldNotifyClosed(to: RouteLike, from: RouteLike): boolean` is `isModal(from) && (!isModal(to) || from.meta.kind === 'form')`.
    - `readSavedLayers(state: unknown): Layers | null` reads `state.scLayers` and checks its shape: `page` is a string starting with `/`, and `detail` is optional.
  - Route meta in `routes.ts`:

    | Route | `modal` | `kind` |
    | --- | --- | --- |
    | `r/:object/:id` | `'full'` | `'detail'` |
    | `o/:object/new`, `r/:object/:id/edit` | `'standard'` | `'form'` |
    | `r/Lead/:id/convert` and the four builder routes | `'full'` | `'form'` |

    Augment `RouteMeta` in `route-modal.ts`.
  - `route-modal.ts`:
    - `layers: Readonly<Ref<Layers | null>>` and `pageRoute: ComputedRef<RouteLocationNormalizedLoaded>`, which is `router.resolve(layers.page)` or the current route.
    - `detailRoute: ComputedRef<RouteLocationNormalizedLoaded | null>`.
    - `installRouteModals(router: Router, deps?: { describe?: (o: string) => Promise<{ fields: { name: string; referenceTo?: string[] }[] }>; history?: Pick<History, 'state' | 'replaceState'> }): void`. It works as follows:
      - In `beforeResolve`, on the first navigation (`from === START_LOCATION`), it uses `readSavedLayers(history.state)`. If there are none, it uses `fallbackLayers`, resolving `parentObject` through `describe(childObject)`. A describe failure is treated as no parent.
      - Later navigations use `nextLayers`.
      - In `afterEach`, it writes `{ ...history.state, scLayers }` with `replaceState`, and it runs the `onModalClosed` callbacks when `shouldNotifyClosed`.
    - `useRouteModal(): { close(): Promise<void>; closeToPage(): Promise<void>; overDetail: ComputedRef<boolean> }`. `close` goes to `closeTarget`. If `history.state.back === target`, it calls `router.back()`; otherwise it calls `router.replace(target)`. `closeToPage` does the same with `layers.page`.
    - `onModalClosed(callback: () => void): void` registers for the calling component's lifetime (`onBeforeUnmount` removes it).
  - `AppFrame.vue` main area:
    - `<RouterView :route="pageRoute" v-slot="{ Component }"><component :is="Component" :key="pageRoute.path" /></RouterView>`
    - then `v-for` over `modalRoutes` (`[detailRoute, route]` filtered to modal routes, keyed by `path`), each `<RouterView :route="r" />`.
    - The page keeps its instance while modals open and close.
  - `updatePage(doc)`: when `doc.querySelector('dialog[open]:last-of-type [data-modal-title]')` exists, it sets `doc.title` from that text, updates the route announcement and does not move focus. Otherwise it behaves as today.
  - `ObjectListState.refresh(): Promise<void>` reloads the first page for the current view, sort and direction. It does not reset `views`, `columns` or `sort`.

- [ ] **Step 1: Write failing tests** in `modal-layers.test.ts`. Use `/r/Account/001x`, `/r/Account/001x/edit`, `/o/Contact/new?parent=AccountId:001x`, `/r/Contact/003y` and `/analytics/reports/new` as route fixtures.
  - `fallbackLayers`:
    - detail → `{ page: '/o/Account' }`
    - edit → `{ page: '/o/Account', detail: '/r/Account/001x' }`
    - convert → `{ page: '/o/Lead', detail: '/r/Lead/00Qx' }`
    - new with parent, given `'Account'` → `{ page: '/o/Account', detail: '/r/Account/001x' }`
    - new with parent, given no parent object → `{ page: '/o/Contact' }`
    - report builder → `{ page: '/analytics/reports' }`
    - dashboard edit → `{ page: '/analytics/dashboards' }`
  - `nextLayers`:
    - list → detail gives `{ page: '/o/Account?view=x' }` (the full path is kept)
    - detail → edit gives `{ page, detail: '/r/Account/001x' }`
    - Account detail → Contact detail keeps `{ page: '/o/Account' }` (Review Focus 3)
    - edit → detail gives `{ page }`
    - any → `/signed-out` gives `null` (Review Focus 4)
  - `closeTarget`: edit over a detail goes to the detail, a form over a page goes to the page, and a detail goes to the page.
  - `shouldNotifyClosed`: form → detail is `true`, detail → detail is `false`, detail → page is `true`.
  - `readSavedLayers`: rejects `{ scLayers: { page: 'http://x' } }`, `null` and `{}`.
  - In `route-guard.test.ts`: `updatePage` with an open dialog titled "Edit Account" sets `doc.title` to `Edit Account | SalesCompel` and does not focus `main h1`.
  - In `object-list.test.ts`: `refresh()` keeps the selected view and sort and re-queries once.
- [ ] **Step 2: Run** `cd web && node --experimental-strip-types --test test/modal-layers.test.ts test/route-guard.test.ts test/object-list.test.ts`. Expected: FAIL.
- [ ] **Step 3: Implement** `modal-layers.ts`, `route-modal.ts`, the meta and route moves, `AppFrame` rendering, `updatePage` and `refresh()`. Back-or-replace in `close()` is what keeps Review Focus 2 free of stray history entries.
- [ ] **Step 4: Run** `npm --prefix web test && npm --prefix web run build`. Expected: PASS. Modal routes now render over the page but don't have a modal wrapper yet. Tasks 4–6 add it, and nothing is pushed before Task 9.
- [ ] **Step 5: Commit** `feat(web): modal routes render over the page underneath`.

### Task 4: Record detail, create and edit as modals

**Files:**
- Modify:
  - `web/src/records/RecordView.vue`, `web/src/records/RecordPage.vue`: full-page modal, no footer
  - `web/src/records/RecordForm.vue`: standard modal with a footer
  - `web/src/records/RecordTypePicker.vue`: becomes a step inside the New modal
  - Refresh registration in `web/src/records/ObjectList.vue`, `web/src/records/RelatedListPage.vue`, `web/src/search/SearchResults.vue`, `web/src/analytics/AnalyticsList.vue`, `web/src/records/RecordPage.vue`
- Test: `web/test/record-view.test.ts`, `web/test/form.test.ts`, `web/test/record-type.test.ts` (extend), and the Playwright specs `records.spec.ts`, `form.spec.ts`, `record-page.spec.ts`, `record-types.spec.ts`, `field-types.spec.ts`, `dynamic-schema.spec.ts`, `products.spec.ts`, `opportunities.spec.ts`, `quotes.spec.ts`, `campaigns.spec.ts`, `app.spec.ts`, `app-security.spec.ts`, `a11y.spec.ts`

**Interfaces:**
- Consumes: `AppModal` (Task 1); `useRouteModal`, `onModalClosed` (Task 3); `RecordState.refresh()`, `RelatedState.retry()` or a new `RelatedState.refresh()` with the same reload semantics; `ObjectListState.refresh()`; `AnalyticsListState.load()`; and the search state's `search(text)`.
- Produces:
  - `RecordView`:
    - Root is `<AppModal size="full" :title="title" open-on-mount @close="close()">`.
    - Record actions (Edit, Convert, the default slot, Delete) go in the `actions` slot.
    - Section headings inside the body become `h3`.
    - Delete success calls `closeToPage()`.
  - `RecordForm`:
    - Root is `<AppModal size="standard" :title="editor.new/edit + label" :dirty="state.dirty && !ended" :busy="state.saving" :error="topError" open-on-mount @close="close()">`. Its footer has Cancel and then Save (`p-primary`, `type="submit" form="<form id>"`).
    - Save goes to:
      - over a detail (`overDetail`) or editing: `close()`
      - creating over a page: `router.replace('/r/<object>/<newId>')`
    - Cancel calls `close()` without asking (set a local `discarding` flag that `canLeave` honours).
    - The existing `onBeforeRouteLeave` and `onBeforeRouteUpdate` guards call `modal.requestClose()` instead of `dialog.ask()`. `beforeunload` and the session-ended path stay.
  - `RecordTypePicker`: no `dialog`. It renders a radio `fieldset` with its own Next and Cancel inside the New modal's body, so the modal shows no footer while the picker is shown. It keeps emits `choose(id)` and `cancel`, and `cancel` calls `close()`.
  - Each listed page calls `onModalClosed(() => state.refresh())`, or the equivalent load.

- [ ] **Step 1: Write failing tests**:
  - `record-view.test.ts`: the rendered RecordView root is a `dialog.sc-modal.full` whose title is the record name, with the Edit link inside the title bar and no `footer`.
  - `form.test.ts`:
    - With `dirty` set, a guard call resolves through `requestClose`: Keep editing gives `false`, Discard gives `true`.
    - Cancel calls `close()` without opening the Leave dialog.
    - Save over a detail calls `close()`. Save over a page replaces to `/r/Account/<newId>`.
  - `record-type.test.ts`: the picker renders without a `dialog` element, and Cancel emits `cancel`.
- [ ] **Step 2: Run** `cd web && node --experimental-strip-types --test test/record-view.test.ts test/form.test.ts test/record-type.test.ts`. Expected: FAIL.
- [ ] **Step 3: Implement** the component changes and refresh registrations.
- [ ] **Step 4: Run** `npm --prefix web test && npm --prefix web run build`. Expected: PASS.
- [ ] **Step 5: Update the listed Playwright specs.** Record titles are read from `getByRole('dialog', { name })` rather than `h1`, and forms are scoped to their dialog. Add journeys to `records.spec.ts`:
  - **deep link to edit:** open `#/r/Account/<id>/edit` fresh. Behind the form are the Account dialog and the list heading. X shows the Account dialog (Review Focus 1).
  - **create from list:** New, fill, Save. The new Account dialog sits over the list, and the list shows the new row after X.
  - **dirty Back:** edit, type, browser Back, Keep editing. The form is still open with the typed value (Review Focus 2).
  - **create from detail:** an Account dialog with the related Contacts list, New, Save. You're back on the Account dialog, and the related list shows the contact.
  - **list kept:** scroll the list, open a record, X. The list's selected view and scroll position are unchanged.
  - Also add an axe scan of an open record dialog and an open form dialog to `a11y.spec.ts`. There's no local run.
- [ ] **Step 6: Commit** `feat(web): record detail, create and edit open as modals`.

### Task 5: Lead convert as a full-page modal

**Files:**
- Modify: `web/src/records/LeadConvert.vue`, `web/src/records/LeadConvertForm.vue`, `web/src/records/lead-convert-state.ts`
- Test: `web/test/lead-convert-state.test.ts`, `web/test/leads.spec.ts` (Playwright)

**Interfaces:**
- Consumes: `AppModal`, `useRouteModal`.
- Produces:
  - `LeadConvertState.dirty: boolean` (getter). It is `true` when any of these differs from its value right after `load()`: `accountId`, `contactId`, `overwriteLeadSource`, `doNotCreateOpportunity`, `opportunityName`, `convertedStatus`, `ownerId`. Keep a private snapshot.
  - `LeadConvertForm`:
    - Root is `<AppModal size="full" :title="t('lead.convert')" :dirty :busy="state.saving" :error open-on-mount @close>`. Its footer has Cancel, then Convert (`type="submit" form=…`, disabled without `convertedStatus`).
    - On success (`state.result` set), it calls `close()`, which goes to the Lead detail underneath, and that detail refreshes and shows the banner.
    - Remove the in-form `ConvertedLeadBanner` and the "Back to lead" link.
    - An already-converted lead shows `lead.unavailable` in the body, with Cancel only.

- [ ] **Step 1: Write failing tests** in `lead-convert-state.test.ts`. After `load()`, `dirty === false`. Setting `opportunityName` makes it `true`, and setting it back makes it `false`.
- [ ] **Step 2: Run** `cd web && node --experimental-strip-types --test test/lead-convert-state.test.ts`. Expected: FAIL.
- [ ] **Step 3: Implement**, including a leave guard that calls `requestClose()`, as in Task 4.
- [ ] **Step 4: Run** `npm --prefix web test && npm --prefix web run build`. Expected: PASS.
- [ ] **Step 5: Update `leads.spec.ts`** so the convert journey uses `getByRole('dialog', { name: 'Convert Lead' })` and expects, after Convert, the Lead dialog showing the converted banner links. There's no local run.
- [ ] **Step 6: Commit** `feat(web): lead convert opens as a full-page modal`.

### Task 6: Report builder and dashboard editor as full-page modals

**Files:**
- Modify: `web/src/analytics/ReportBuilder.vue`, `web/src/analytics/DashboardEditor.vue`, `web/src/analytics/builder-state.ts`, `web/src/analytics/dashboard-state.ts`
- Test: `web/test/report-builder-state.test.ts`, `web/test/dashboard-state.test.ts` (create if absent), `web/test/reports.spec.ts` (Playwright)

**Interfaces:**
- Consumes: `AppModal`, `useRouteModal`, `onModalClosed` (already registered by `AnalyticsList` in Task 4).
- Produces:
  - `BuilderState.dirty: boolean` compares `JSON.stringify({ label, developerName, description, folder, definition })` with a snapshot taken at the end of `load()` and after a successful `save()`.
  - `DashboardEditorState.dirty: boolean` does the same over `{ label, developerName, description, folder, components }`.
  - `ReportBuilder`:
    - Root is `<AppModal size="full" :title="t('analytics.builder')" :dirty :busy="state.saving" open-on-mount @close>`.
    - Its footer has Cancel (`close()`), then Save As (disabled unless `canCopy`; it opens the inline copy form in the body), then Save (`p-primary`).
    - The inline Save As form keeps its own submit and cancel buttons in the body.
    - The bottom `RouterLink` Cancel is removed.
    - Save still navigates to `/analytics/reports/<id>`, which is a page, so the modal closes. The leave guard allows the save navigation by clearing the snapshot first.
  - `DashboardEditor`: the same, with footer Cancel and then Save (`type="submit" form=…`).

- [ ] **Step 1: Write failing tests**:
  - `report-builder-state.test.ts`: after load, `dirty` is `false`. Adding a column makes it `true`. After a mocked successful save, it is `false`.
  - `dashboard-state.test.ts`: changing a component title makes `dirty` `true`.
- [ ] **Step 2: Run** `cd web && node --experimental-strip-types --test test/report-builder-state.test.ts test/dashboard-state.test.ts`. Expected: FAIL.
- [ ] **Step 3: Implement** the changes and the leave guards.
- [ ] **Step 4: Run** `npm --prefix web test && npm --prefix web run build`. Expected: PASS.
- [ ] **Step 5: Update `reports.spec.ts`** to scope builder and editor interactions to `getByRole('dialog', { name: 'Report builder' })` and the dashboard equivalent (use the en_US text of `analytics.builder` and `analytics.dashboardEditor`). Add a journey: open `#/analytics/reports/new` fresh, and the reports list heading is behind the dialog. There's no local run.
- [ ] **Step 6: Commit** `feat(web): report and dashboard builders open as full-page modals`.

### Task 7: List view editor as a standard modal

**Files:**
- Modify: `web/src/records/ObjectListView.vue`, `web/src/records/ListViewEditor.vue`, `web/src/records/list-view-state.ts`
- Test: `web/test/list-view-editor.test.ts`, `web/test/list-views.spec.ts` (Playwright)

**Interfaces:**
- Consumes: `AppModal`, `ObjectListState.selectView`.
- Produces:
  - Address: query parameter `viewEditor` on `/o/:object`, either `new` or a view id. New View calls `router.push({ query: { ...route.query, viewEditor: 'new' } })`, and Edit uses the selected view's id. `editing` is derived from `route.query.viewEditor`. For an id that isn't the selected view, call `state.selectView(id)` first. Ignore an id that isn't editable (`canEditView` false) by removing the parameter with `router.replace`.
  - Closing (`saved`, `cancel`, X) removes `viewEditor`. It uses `router.back()` when the previous entry is the same path without it, and `router.replace` otherwise. Focus returns to the toolbar button.
  - `ListViewEditor`:
    - Root is `<AppModal size="standard" :title="t(draft.id ? 'listView.edit' : 'listView.create')" :dirty :busy :error open-on-mount @close>`.
    - Its footer has Cancel and then Save. Remove its own `@keydown.esc` and `h2`.
    - `dirty` is exported from `list-view-state.ts` as `draftChanged(initial: ListView, draft: ListView): boolean`, comparing label, developerName, visibility, filterScope, filters, columns, sortField and sortDirection.

- [ ] **Step 1: Write failing tests** in `list-view-editor.test.ts`:
  - `draftChanged` is `false` for a fresh copy and `true` after changing `columns`.
  - The editor root is a `dialog.sc-modal.standard` titled with `listView.create`.
- [ ] **Step 2: Run** `cd web && node --experimental-strip-types --test test/list-view-editor.test.ts`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `npm --prefix web test && npm --prefix web run build`. Expected: PASS.
- [ ] **Step 5: Update `list-views.spec.ts`** to open New View and get `getByRole('dialog', { name: 'New View' })` (the en_US `listView.create` text). Add a journey: reload with `?viewEditor=new`, and the editor opens over the list. There's no local run.
- [ ] **Step 6: Commit** `feat(web): list view editor opens as a modal`.

### Task 8: Collapsible sidebar

**Files:**
- Create: `web/src/app/sidebar.ts`, `web/test/sidebar.test.ts`
- Modify: `web/src/stores/preferences.ts`, `web/src/app/NavItem.vue`, `web/src/app/AppFrame.vue`, `web/src/app/app.css`, and `locales/messages/{en_US,fr,de,pt_BR,iw}.json`
- Test: `web/test/frame.test.ts`, `web/test/navigation.test.ts` (extend), `web/test/app.spec.ts` and `web/test/a11y.spec.ts` (Playwright)

**Interfaces:**
- Consumes: `pageRoute` (Task 3). The current page for navigation is the page underneath while a modal is open.
- Produces:
  - `sidebar.ts`:
    - `SIDEBAR_KEY = 'salescompel.sidebar'` and `GROUPS_KEY = 'salescompel.navGroups'`
    - `readCollapsed(storage: PreferenceReader | undefined): boolean`: `true` only for `"collapsed"`, and any throw gives `false`.
    - `readCollapsedGroups(storage): string[]`: parses JSON and keeps only strings. Anything else, or a throw, gives `[]`.
    - `containsCurrent(item: NavItem, path: string): boolean`: recursive over `isCurrentNavigation`.
    - `groupOpen(key: string, collapsed: readonly string[], current: boolean): boolean`: `current || !collapsed.includes(key)`.
  - `usePreferencesStore()` gains:
    - `sidebarCollapsed: Ref<boolean>` and `collapsedGroups: Ref<string[]>`
    - `setSidebarCollapsed(v: boolean): void`, which writes `"collapsed"` or removes the key by writing `""`
    - `toggleGroup(key: string): void`
    - `initialize()` reads both.
  - `NavItem`:
    - new prop `level?: number` (default `0`). Children get `level + 1`.
    - A top-level group (`level === 0`, `children`, no `path`, no `object`) renders its heading as a bold `--p-accent` toggle button showing the label and chevron. Its `aria-expanded` is `groupOpen(...)`, and its `aria-controls` points to the child list. It keeps the existing `preview.itemNavigation` name.
    - Other expandable items keep their current behaviour.
    - The current path comes from `pageRoute.path`.
  - `AppFrame`:
    - The sidebar's top row has the Workspace label and a `‹` button (`app.hideNavigation`, `aria-expanded="true"`, `aria-controls="app-nav"`, class `flip-rtl`).
    - When `sidebarCollapsed`, the frame gets `p-sidebar-hidden`. A `☰` button (`app.showNavigation`, `aria-expanded="false"`, `aria-controls="app-nav"`) appears at the header's inline start, before the brand.
    - After a toggle, focus moves to the other button (`nextTick`).
    - The mobile `p-menu` button shows `☰` with `aria-label` `t(open ? 'preview.closeNav' : 'preview.openNav')`.
    - CSS: hiding with `p-sidebar-hidden`, and the `‹` and `☰`-show buttons, apply only at `@media (min-width: 721px)`. At ≤720px the existing drawer rules win.
  - New catalog keys:

    | Catalog | `app.hideNavigation` | `app.showNavigation` |
    | --- | --- | --- |
    | `en_US` | "Hide navigation" | "Show navigation" |
    | `fr` | "Masquer la navigation" | "Afficher la navigation" |
    | `de` | "Navigation ausblenden" | "Navigation einblenden" |
    | `pt_BR` | "Ocultar navegação" | "Mostrar navegação" |
    | `iw` | "הסתרת הניווט" | "הצגת הניווט" |

- [ ] **Step 1: Write failing tests** in `sidebar.test.ts`:
  - `readCollapsed`: `"collapsed"` gives `true`, `"x"` gives `false`, a throwing storage gives `false`.
  - `readCollapsedGroups`: `'["sales"]'` gives `['sales']`, `'{'` gives `[]`, `'[1,"x"]'` gives `['x']`, a throwing storage gives `[]` (Review Focus 5).
  - `groupOpen('sales', ['sales'], true) === true`, and `groupOpen('sales', ['sales'], false) === false`.
  - `containsCurrent(sales group, '/o/Lead') === true` when Leads is live.

  In `frame.test.ts`, rendered at `/o/Lead` with `sales` collapsed, the Sales heading button has `aria-expanded="true"` and the Leads link has `aria-current="page"`.
- [ ] **Step 2: Run** `cd web && node --experimental-strip-types --test test/sidebar.test.ts test/frame.test.ts`. Expected: FAIL.
- [ ] **Step 3: Implement** the module, store, NavItem, AppFrame, CSS and catalog entries.
- [ ] **Step 4: Run** `npm --prefix web test && npm --prefix web run build`. Expected: PASS, including the catalog parity test in `i18n.test.ts`.
- [ ] **Step 5: Playwright** (`app.spec.ts`):
  - Hide the sidebar and reload: it is still hidden, and Show brings it back with focus on Hide.
  - Collapse Sales and reload: it is still collapsed. Visit a Leads list: Sales is open.
  - At a 600px viewport, the ☰ drawer button opens the navigation.

  In `a11y.spec.ts`, add an axe scan with the sidebar hidden, and one in `iw`. There's no local run.
- [ ] **Step 6: Commit** `feat(web): collapsible sidebar and group headings`.

### Task 9: Guide update, final checks, review and push

**Files:**
- Modify: `docs/ui-ux.md`

- [ ] **Step 1: Update `docs/ui-ux.md`.**
  - Add the layering rule under "Modals → Behaviour and accessibility" ("A full-page detail modal acts as the page for stacking: …"), with the deepest stack spelled out as in the spec.
  - Replace "Current state" with one paragraph saying the app follows the guide as of this plan, and that report and dashboard views and the related-list page are pages by design.
- [ ] **Step 2: Grep for leftovers.**
  - `grep -rn "showModal\|<dialog" web/src --include=*.vue` must list only `ModalShell.vue`.
  - `grep -rn "window.confirm\|alert(\|prompt(" web/src` must be empty.
- [ ] **Step 3: Run all local checks:**
  - `npm --prefix web test`
  - `npm --prefix web run build`
  - `sh scripts/check-file-size.sh`
  - `sh scripts/check-dco.sh`
  - `gofmt -l .` and `go vet ./...` (no Go changes are expected; both must be clean)

  Expected: all pass with no output from `gofmt -l`.
- [ ] **Step 4: Run the whole-branch review** (superpowers:requesting-code-review) against the spec and the Review Focus list. Fix the findings and commit.
- [ ] **Step 5: Commit** `docs: the web app follows the modal guide`.
- [ ] **Step 6: Push** `git push -u origin plan-ui-modals-sidebar`. Then confirm local `main` still tracks `origin/main`. CI runs the acceptance. Report the run URL, and any failed job with its actual failure.
