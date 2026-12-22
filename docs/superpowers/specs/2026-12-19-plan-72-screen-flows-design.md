# Plan 72 — Screen flows: design

Issue: [#120](https://github.com/occupysaas/salescompel/issues/120).
Brief: [docs/paths/plan-72-screen-flows.md](../../paths/plan-72-screen-flows.md).
Observations: [compat/fixtures/plan-72/observation-log.md](../../../compat/fixtures/plan-72/observation-log.md)
(cited as O1 to O27). Builds on Plan 67 (flow runtime) and Plan 71 (subflows,
Send Email, failure log).

"My call" marks a choice the maintainer hasn't discussed.

## Intent

Screen flows are guided forms that people run from a record page or a link.
They are the remaining flow type that small orgs use most. Today SalesCompel
stores them but refuses to activate them. This plan makes the common ones run
in the app.

## Goals

- An active screen flow runs in the app: Next, Previous, Finish, validation.
- It starts from a "Run flow" menu on a record page, or from a link.
- A person can pause a run and resume it later.
- A reload or a lost connection doesn't lose the run or repeat its record
  changes.
- Localized, accessible and right-to-left, as [docs/ui-ux.md](../../ui-ux.md)
  requires.

## Non-goals

- Salesforce quick actions (maintainer, 2026-12-19). SalesCompel has no
  quick-action support, so launching from one is a gap for a later plan.
- Custom Lightning components.
- Screen flows as subflows. A screen flow can call autolaunched subflows.
- A `FlowInterview` object in the API.
- Salesforce's `/flow/<name>` address.

## Anti-goals

- A double click, a retry or a reload that creates a record twice.
- Data the flow read, but doesn't show, reaching the browser.
- Text that a user typed running as HTML or as a formula.

## Approaches

### Where a run's state lives

- **A. Saved on the server (chosen by the maintainer, 2026-12-19).** A table
  row holds the run. Next sends only that screen's answers. Reload, Previous
  and Pause all use the same row. It costs one migration and a cleanup job.
- **B. Encrypted in the browser.** No table, but a retry can repeat record
  changes, pausing needs a table anyway, and large states travel on every
  click. Rejected.
- **C. Replay from the start on each Next.** Repeats record changes.
  Rejected.

### Showing and hiding conditional fields

- **A. The browser applies the rule, and the server applies it again on Next
  (chosen, my call).** Fields appear at once, as in Salesforce (O6). The
  server's answer is the one that counts.
- **B. Ask the server after every change.** One implementation of the rules,
  but fields lag behind typing. Rejected.

## Decisions

### D72-01 Activation

- The checker accepts `processType` `Flow` with `screens`, choices and choice
  sets, plus every element an autolaunched flow may use.
- **Fields:**
  - text, number, currency, date, date/time and checkbox inputs
  - long text area, display text
  - dropdown, radio buttons, checkbox group and multi-select picklist
  - the standard components lookup, email, phone, URL and toggle
- **Choices:** fixed choices, record choice sets and picklist choice sets.
- **Refused** with `unsupported-option`, each logged as a gap: password fields
  (their value would be stored with the run), name, address, file upload, data
  table, sections with columns, choices with their own text input, fields
  bound to a record's fields, and every other component.
- `WasVisited` works for screens and `WasSelected` for choices. `WasSet` stays
  refused (my call).
- Screen flows stay out of the actions API, in the list as well as by name
  (O1). Today's list returns every active flow, so it needs a filter.

### D72-02 A run

- Starting a flow sets its input variables, runs to the first screen and saves
  the run. Only variables marked available for input can be set; any other
  name is refused as Plan 67 refuses it.
- The run is tied to one user and one flow version. Activating a new version
  doesn't change runs in progress.
- **Next** checks the answers, stores them, runs to the next screen and saves.
  Record changes and the saved run commit in one transaction, so they can't
  disagree. Changes are permanent once the next screen shows (O8).
- **Previous** stores that screen's answers without checking them and shows the
  screen before. It undoes nothing. Next then runs the same elements again,
  so a Create element makes a second record (O10, O11). This matches
  Salesforce, and the compat record says so.
- **Finish** runs the rest of the flow and deletes the saved run. The window
  closes and the record page reloads. Salesforce starts the flow again
  instead (O13); a run started from a link shows a "finished" message with a
  "Run again" button.
- Each step is its own request with its own limits. Only the state counts
  across steps: a run whose saved state passes 10 MB fails with the existing
  limit error (my call).
- The flow's `runInMode` applies as in Plan 67. A screen flow that doesn't set
  one runs with the user's own permissions and sharing.

### D72-03 No repeated steps

- Every saved run has a revision number. Each request names the revision it
  saw, and the server locks the row while it works.
- A request with an old revision changes nothing. The server answers 409 with
  the current screen, and the app shows it. This covers double clicks, two
  tabs and a response lost on the way back.

### D72-04 Validation

- The server checks every visible field on Next and reports all errors
  together, each under its field (O5).
- Required applies only while a field is visible, and a hidden field's value
  is cleared (O5, O11).
- The browser also flags blank required fields and bad email and URL formats
  when the person leaves the field (O4, O20).
- A flow's own validation formulas run on the server, so they show on Next.
  Salesforce also shows them on leaving the field (O23). Gap.
- Text stops at 255 characters (O15). Long text stops at 131,072, the largest
  Salesforce long text column (my call).
- Numbers round to the field's scale (O7).
- Our messages are our own wording, localized. A flow's own messages show as
  its author wrote them.

### D72-05 Text and choices

- Display text keeps its author's basic formatting: paragraphs, bold, italic,
  underline, lists, line breaks and `http`, `https` and `mailto` links. All
  other markup is removed on the server.
- Merged values show as plain text. Salesforce renders typed HTML (O16). We
  don't, for safety. Deliberate difference.
- A choice's label is the record's field as stored. Salesforce evaluates merge
  fields inside it (O17). We don't. Deliberate difference.
- In display text, a choice field shows its label, not its value (O9).
  Everywhere else it is its value.
- Display text is filled in when the screen opens. It doesn't follow typing on
  the same screen. Gap, not observed.
- Record choice sets and the lookup respect the user's access to records and
  fields. A choice set returns at most 200 records (my call). The server
  accepts only a choice that it offers.

### D72-06 Failures

- A fault connector works as in Plan 67.
- With no fault connector, the run ends. The window says that the flow
  couldn't finish and to contact an administrator (compare O21), with a Close
  button. The details go to the Flow failures page and the error email from
  Plan 71, not to the user.
- Changes made before the failed element in the same step follow Plan 67's
  rule (D67-08a). Changes from earlier steps stay.

### D72-07 Pause and resume

- A screen that allows pausing has a Pause button. Pausing doesn't check the
  answers, asks for an optional reason, then shows the screen's paused text
  (O24).
- Salesforce also has an org-wide switch, off by default (O3, O22). We don't
  (my call). Gap.
- "Paused flows" lists the person's own paused runs with flow, reason, date
  and expiry, and offers Resume and Delete. The "Run flow" menu links to it.
- Resume opens the same screen with the same answers (O26).
- A resumed run stays saved until it finishes. In Salesforce, closing the
  window after Resume loses it without asking (O27). Here, closing puts it
  back in the list as it was last saved. Deliberate difference.
- If the flow was deleted or deactivated, or its version no longer passes the
  check, Resume says so and the run can only be deleted (my call).

### D72-08 Closing and cleanup

- Closing an unpaused run asks first, with the app's usual discard dialog. If
  the person agrees, the run is deleted. Record changes from earlier steps
  stay, and the dialog says so once the first Next has run.
- A reload keeps the run, because its ID is in the address.
- The scheduler worker deletes unpaused runs after 24 hours without activity,
  and paused runs after 90 days (my call).

### D72-09 Storage

- A new table, `sc_flow.interviews`: tenant, ID, flow definition and version,
  user, status (`running` or `paused`), current screen, visited screens, state
  as JSON, revision, pause reason, starting record, created and updated times.
- Tenant row-level security as in `sc_flow.scheduled_items`. Every query also
  filters by the user, so nobody else can open a run, administrators
  included.
- Variables, loop positions and the interview GUID are saved in the runtime's
  own types, so a date or a decimal comes back exactly.
- The migration takes its number at merge.

### D72-10 Wire shape

SalesCompel's own endpoints, under `candidate/screen-flows`, documented in
OpenAPI:

| Request | Does |
|---|---|
| `GET ?recordId=` | Active screen flows the menu offers for that record |
| `POST /{name}/runs` | Starts a run with `inputs` |
| `GET /runs?status=paused` | The person's paused runs |
| `GET /runs/{id}` | The current screen (reload) |
| `POST /runs/{id}/next`, `/previous`, `/pause`, `/resume` | One step, with `revision` and, except for resume, `answers` |
| `GET /runs/{id}/lookup?field=&q=` | Searches for a lookup field |
| `DELETE /runs/{id}` | Discards a run |

A step answers with the next screen, the paused or finished state, or a
failure. A screen looks like this:

```json
{
  "id": "…", "revision": 3, "status": "running", "flowLabel": "New visit",
  "screen": {
    "name": "Details", "back": true, "pause": true, "last": false,
    "fields": [
      {"name": "Visit_Date", "type": "date", "label": "Visit date",
       "required": true, "help": "", "value": "2026-12-19"},
      {"name": "Reason", "type": "dropdown", "label": "Reason",
       "choices": [{"id": "Sick", "label": "Sick"}], "value": null,
       "visible": {"logic": "and", "conditions": [
         {"field": "Visit_Date", "operator": "IsNull", "value": false}]}}
    ]
  }
}
```

- Only what the screen needs is sent. Values from outside the screen are
  resolved first, so a visibility rule refers only to fields on that screen.
- Validation errors are a 400 with a list of `{field, message}`; the revision
  doesn't change.
- `last` is true when no path leads from the screen to another screen. The
  button then says Finish.

### D72-11 In the app

- **Run flow menu** on the record page. It lists active screen flows that have
  a text input variable named `recordId`, and is hidden when there are none.
  A flow can't say which object it is for, so the menu shows the same flows on
  every object (my call). Salesforce has no such menu: there, an admin places
  each flow.
- **Addresses:** `#/flow/<name>?recordId=…` starts a flow, and other query
  values set other input variables. After the start the address becomes
  `#/flow-run/<id>`. Opening a link therefore runs the flow's first elements,
  as in Salesforce. The compat record warns about links to flows that change
  records before their first screen.
- The run opens in a standard modal built on `AppModal`, titled with the flow's
  label. Pause is at the inline start of the footer; Previous and Next or
  Finish are at the inline end.
- Focus moves to the first field on each new screen, and to the first error
  after a failed Next. Enter in a text field doesn't submit (O14). Buttons are
  disabled while a step runs.

### D72-12 Who can run

Any signed-in user of the org can run an active screen flow, as with
autolaunched flows today (gap G67-09). Flows that require an extra permission
stay refused at activation.

## Testing

- Checker: each accepted field and choice type, each refusal.
- Runtime: stop and continue at screens, including inside a loop; Previous;
  hidden fields; saving and loading every value type.
- Database: records and the run commit or roll back together; an old revision
  changes nothing; two requests at once create one record; another user and
  another tenant can't see a run; cleanup with an injected clock.
- Safety: typed HTML and merge syntax stay text; unsafe links are removed; a
  choice that wasn't offered is refused; an unreadable field doesn't appear.
- Web: each field type, errors, focus, closing, right-to-left.
- Acceptance: deploy a screen flow, run it from a record page, go back and
  forward, pause, resume and finish.

## Outputs

The compat record `docs/compat/plan-72-screen-flows.md` with every gap and
deliberate difference above, the OpenSpec change, OpenAPI documents and
localized strings in every catalog.

## Left to the builder

- Package and file layout, the JSON form of the saved state, and how the runner
  stops at a screen.
- The HTML sanitizer, within D72-05.
- Exact wording of messages.
