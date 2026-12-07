# UI and UX directions for the web app

These rules apply to everything in `web/src`. Follow them in new work. When
you change an existing screen that doesn't follow them yet, bring it into line
(see "Current state" at the end).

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
- clicks an **action in its footer** (Save, Cancel, Delete, Convert, and so
  on), or an action that the modal's content explicitly offers to finish
  the task.

Nothing else closes it:

- **Clicking outside it** (on the backdrop) does nothing.
- **Escape** does nothing. Prevent the native `<dialog>` `cancel` event
  without closing.
- **Navigating** within the app with unsaved changes asks first, through the
  same discard confirmation the X uses.

If the modal holds unsaved changes, the X asks before discarding them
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
- Modals stack at most two deep: a form plus its confirmation. Don't open a
  form from inside another form's modal; finish or close the first one.

## Pages

- List pages and the app frame (navigation, header) stay as pages. Modals
  open over them.
- Create actions are buttons at the inline end of the page title (New
  Quote, New View).
- Record actions (Edit, Delete, Convert, Start Sync) sit in the record's
  title bar and open their modal.

## Testing

- Unit tests check the closing rules: the backdrop and Escape don't close
  the modal; the X and the footer actions do; the X asks when there are
  unsaved changes.
- Playwright finds a modal by role and name
  (`page.getByRole('dialog', { name: 'New Quote' })`) and its controls
  inside it. Never find them by position or CSS structure.

## Current state

The rules above are the target. Today:

- Create and edit (`#/o/:object/new`, `#/r/:object/:id/edit`) and record
  detail (`#/r/:object/:id`) are full pages, not modals.
- `DeleteDialog`, `LeaveDialog`, `CloseStageDialog` and `AddToCampaign` are
  modals, but Escape closes them, there is no X in a title bar, and each
  repeats its own focus-trap code.
- There is no shared modal component yet.

Moving the existing screens over is follow-up work. New screens follow the
rules from the start.
