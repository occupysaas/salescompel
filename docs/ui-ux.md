# UI and UX directions for the web app

These rules apply to everything in `web/src`. Follow them in new work. When
you find a screen that drifts from them, bring it into line (see "Current
state" at the end).

## Navigation

- The sidebar has a tile for each area: Home, Sales, Service, Marketing and
  Settings. A tile shows its area's menu below the tiles and leaves the page
  alone. Home is a page and has no menu.
- Opening a page selects its area. A page in several menus keeps the area in
  use, also after a reload.
- The selected tile and the current entry are green (`--p-selected`,
  `--p-selected-text` and `--p-selected-rule`, with a shade per theme). Red
  is for links and buttons.
- A menu starts with its area's home page. The rest are pages that exist and
  that the person can open.
- Use an arrow pointing into a vertical bar to hide the desktop sidebar. Its
  tile is right of Home, a quarter as wide.
  Mirror it in right-to-left layouts. Remember sidebar visibility separately
  and move focus to the control that reverses the action.
- On narrow screens, close the drawer on navigation or Escape. Escape
  returns focus to the menu button.

## Home pages and charts

- Home sums up Sales, Marketing and Service. Each area with a menu has a home
  page of its own (`web/src/home/`), built from `HomePage` and `HomeCard`.
- Each card loads, fails and retries alone. A card the person has no access to
  is absent; when none is left, the page says so.
- Never show an error or a missing answer as zero. A real zero gets words, such
  as "No deals".
- **Mine / All** covers deals and leads on Home and Sales home, and is
  remembered. Tasks and the forecast are always the person's own.
- A chart shows one measure in one color (`--p-chart`), so it needs no legend.
  Use columns for time and horizontal bars for names (`HomeChart`).
- Every chart can be shown as a table. Columns tell their value on hover and
  focus; bars always show it.
- Text never uses the chart color, and red and green keep their meaning.

## Header

- From the start: the logo, the area selected in the sidebar, search in the
  middle, the documentation link, the language menu (a globe) and the user menu (a person). The
  user menu names the user and holds the theme and Sign out.
- A menu opens with its current choice focused. Arrow keys, Home and End move
  in it; Escape closes it and returns focus to its button.
- On narrow screens the area's name is hidden, and the documentation link is
  in the drawer.

## Search

- The drop-down attached to the search box limits the search to one type of
  record. It starts at All and lists what the person can search.
- The results page keeps the type in its address, so links and reloads work.

## Record IDs and autocomplete

- When a person needs to supply a record ID, offer autocomplete by name
  wherever permitted. Apply this to filters as well as forms. Show names
  alongside IDs so people can distinguish records with the same name.
  Submit the chosen ID and keep direct ID entry available.
- Reuse the record lookup controls in `FieldInput.vue`. Resolve the target
  from field metadata. For multiple targets, let the person choose the
  object type. Respect permissions and any constraints such as price book.
- Keep the field labeled and keyboard accessible. Show loading progress
  and clear stale suggestions when the target changes. If suggestions
  cannot load, keep the entered ID intact.

## Modals

### What opens in a modal

- **Create, edit and delete** happen in modals over the page the person
  came from (a list or a record page), so they keep their place.
- **Detail pages with a lot of data** open in a **full-page modal**. That
  includes a record whose page has several tabs, or several sections and
  related lists that need the whole window. Report and dashboard builders
  count too.
- **Confirmations of consequential actions** (delete, discard changes,
  replace data, as when Start Sync replaces an opportunity's products) ask
  in a modal. Never use the browser's `confirm()`, `alert()` or `prompt()`.
- A modal that shows a create form, an edit form or a detail page has its
  own address (`#/o/Quote/new`, `#/r/Quote/<id>/edit`, `#/r/Quote/<id>`), so
  links, reloads and the back button still work. Closing it returns to the
  page underneath, which reloads its data.

### Sizes

| Size | Use for |
| --- | --- |
| Standard | Create and edit forms, confirmations and short pickers. About 30–40rem wide; height follows the content up to the window, and the body scrolls. |
| Full page | Record detail with tabs or many sections, builders, and anything that needs most of the window. It fills the window apart from a small margin. |

### Closing

A modal closes **only** when the person:

- clicks the **X** in the top right corner, or
- presses **Escape**, which works like the X, or
- clicks an **action in its footer** (Save, Cancel, Delete, Convert, and so
  on), or an action that the modal's content explicitly offers to finish
  the task.

Nothing else closes it:

- **Clicking outside it** (on the backdrop) does nothing.
- **Navigating** within the app with unsaved changes asks first, through the
  same discard confirmation the X uses.

If the modal holds unsaved changes, the X and Escape ask before
discarding them
(`LeaveDialog`). Cancel in the footer counts as a deliberate choice and
discards without asking.

While a save is running, the X and the footer actions are disabled, so the
modal can't close half-way through a write.

### Structure

Every modal has, from top to bottom:

1. **Title bar:** the title (an `h2`, linked with `aria-labelledby`) and the X
   button on the inline-end side (top right in left-to-right languages, top
   left in right-to-left ones). The X has a localized accessible name
   (`action.close`).
2. **Body:** the content. Only the body scrolls; the title bar and footer
   stay in place.
3. **Footer (action bar):** the modal's actions, pinned to the bottom. The
   primary action comes last (inline end), and Cancel comes before it. A
   destructive primary action uses the danger style.

A **full-page modal may have no footer** when the page has no default
action, for example a record detail page whose actions live in its tabs or
sections. It always keeps the title bar and the X. Tabbed pages keep each
tab's own Save at the end of that tab's form.

### Behaviour and accessibility

- Use the native `<dialog>` element opened with `showModal()`, so the rest of
  the page is inert. Use one shared modal component rather than repeating
  the markup and focus code in each dialog.
- When a modal opens, focus moves to its first field. A confirmation focuses
  its safe choice, such as Cancel or Keep editing. Tab and Shift+Tab stay
  inside the modal. When it closes, focus returns to the control that
  opened it.
- Errors appear inside the modal in a `role="alert"` element next to the
  footer, and the modal stays open.
- Labels are separate elements tied to their control by `for`/`id`. Never
  wrap a `select` in its `label`, because the selected option becomes part
  of the field's accessible name (Plan 41 found this in CI).
- Every string is localized in every catalog in `locales/messages/`, and the
  layout works right to left (`iw`).
- Modals stack at most two deep, a form plus its confirmation, not counting
  a full-page detail modal, which acts as the page (next rule). Don't open a
  form from inside another form's modal; finish or close the first one.
- A full-page detail modal acts as the page for stacking: an edit or convert
  modal may open over it, and that modal's confirmation over that. So the
  deepest stack is page, record detail, edit form, discard confirmation.
  Forms never open from inside other forms.
- Build new modals on the shared pieces: `web/src/app/AppModal.vue` (adds
  unsaved-changes handling) or `ModalShell.vue` (confirmations),
  `web/src/app/route-modal.ts` (`useRouteModal`, `onModalClosed`, and the
  route meta `modal` and `kind`) for modals that have an address, and
  `web/src/app/modal-leave-guard.ts` (`useModalLeaveGuard`) to ask before
  navigating away with unsaved changes.

### Rulings

Decisions made while building the modals and sidebar plan (2026-12-07).
Follow them in new screens.

- The document title follows the topmost open modal, so a record detail
  modal titles the tab with the record's name.
- A modal can name the element to focus first. It is looked up anywhere in
  the dialog, including the title bar's actions, not only the body.
- When a modal's own record is deleted, focus moves to the page heading
  underneath, because the control that opened it no longer exists.
- An address for a record that doesn't exist opens a "Page not found" modal
  over the page, like the record would have. The page underneath stays.
- When a modal closes, the page underneath refreshes its list, related
  lists or search results. If that refresh fails, the stale rows go and the
  error shows: never leave old data on screen next to an error.
- When a record fails to reload for a reason other than "not found", the
  error shows and the old copy of the record goes.
- Error codes inside localized text are isolated left to right
  (`<bdi dir="ltr">`) so they read correctly in right-to-left languages.

## Loading

Ruling (maintainer, 2026-12-12): every part of the screen that is waiting
for data from a GET request shows a spinner while it waits.

- **Where:** the spinner goes in the area being loaded: a list, the record
  body, each related list, a report, each dashboard component, search
  results, or a modal's body. It does not cover the whole page. Areas that
  have already loaded, and the app frame, stay usable.
- **One component:** use the shared spinner component everywhere. Don't
  build one-off spinners.
- **Accessible:** the spinner has `role="status"` with the localized
  "Loading…" text, which can be visually hidden. The loading area has
  `aria-busy="true"` until its data arrives.
- **First load:** the spinner takes the place of the area's content, at a
  steady height so the layout doesn't jump when the data arrives.
- **Retry and re-query:** a retry, a new sort or a new view replaces the
  stale rows with the spinner (see the rulings above: never leave old data
  next to an error).
- **Refresh after a modal closes:** the rows stay, so focus returns to the
  control that opened the modal and the scroll position holds. The inline
  spinner sits where "Load more" goes. If the refresh fails, the rows are
  replaced by the error, as above. (Ruling, 2026-12-12: replacing the rows
  here would break the focus-return rule. The maintainer accepts this for
  now. The preferred design, to revisit later, has the dialog write its
  result to the Pinia store so only the affected row changes and no refetch
  is needed.)
- **"Load more":** keeps the rows already shown and puts the spinner where
  the button was.
- **Reduced motion:** under `prefers-reduced-motion: reduce` the spinner
  does not rotate. The "Loading…" text carries the meaning.
- **When it shows:** as soon as the request starts, with no delay timer.
- **Not covered:** saves and deletes (POST, PATCH, DELETE). Their buttons are
  disabled while the request runs, as today.

## Pages

- List pages and the app frame (navigation, header) stay as pages. Modals
  open over them.
- Create actions are buttons at the inline end of the page title (New
  Quote, New View).
- Record actions (Edit, Delete, Convert, Start Sync) sit in the record's
  title bar and open their modal.

## Testing

- Unit tests check the closing rules: the backdrop doesn't close the
  modal; the X, Escape and the footer actions do; the X and Escape ask when
  there are unsaved changes.
- Playwright finds a modal by role and name
  (`page.getByRole('dialog', { name: 'New Quote' })`) and its controls
  inside it. Never find them by position or CSS structure.
- Playwright waits for a loading area by role: the `status` named
  "Loading…" appears, then goes. It never waits a fixed time.
- No test fails because the machine is slow: see "Timing in tests" in
  `AGENTS.md`.

## Current state

The web app follows this guide as of the modals and sidebar plan. Report and
dashboard views and the related-list page are pages by design: they are
destinations like a list, not detail over one. Only the builders are modals.

Loading: the shared spinner, `web/src/app/LoadingSpinner.vue`, is in place
across the loading areas, and a unit test keeps one-off "Loading…" statuses
from coming back.
