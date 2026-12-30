# Plan 72 — Screen flows

The [design](../superpowers/specs/2026-12-19-plan-72-screen-flows-design.md)
says what screen flows do here. This record holds what it is based on: the
Salesforce documentation and the observations made on the reference trial org
on 2026-12-19 (Task 1), and the decisions, deliberate differences and gaps
that follow. The probe flow and scripts are in
[`compat/fixtures/plan-72/`](../../compat/fixtures/plan-72/), with the
[observation log](../../compat/fixtures/plan-72/observation-log.md).

## Sources

All read 2026-12-19, as search extracts of the pages rather than the full
pages.

- **S1:** *Flow Operators in Decision, Wait, and Collection Filter Elements*,
  <https://help.salesforce.com/s/articleView?language=en_US&id=sf.flow_ref_operators_condition.htm&type=5>.
  Was Selected is true when the user selected that choice or choice set. If
  the same choice is on several screens, the screen visited most recently
  counts. Was Visited is offered for elements in general, not only screens.
- **S2:** *Metadata API, Flow*,
  <https://developer.salesforce.com/docs/platform/api-metadata/references/meta-types/metadata-flow.html>.
  `FlowScreenField.fieldType` names the kind of field; `inputParameters`
  belongs to `ComponentInstance`; a multi-select field stores its choices'
  values joined with semicolons; a field can't have both `defaultValue` and
  `defaultSelectedChoiceReference`.
- **S3:** *Paused Flow Interview Considerations*,
  <https://help.salesforce.com/s/articleView?id=sf.flow_considerations_design_pause.htm&language=en_US&type=5>,
  and *Let Users Pause Flow Interviews*,
  <https://help.salesforce.com/s/articleView?id=platform.flow_pause.htm&type=5>.
  A resumed interview uses the version that was active when it was paused. An
  interview over 1 MB can't be paused. Resuming takes the interview off the
  paused list.
- **S4:** *Lookup Screen Input Component*,
  <https://help.salesforce.com/s/articleView?id=platform.flow_ref_elements_screencmp_lookup.htm&language=en_US&type=5>.
  It follows an existing lookup field, named by Field API Name and Object API
  Name. Dependent lookup filters aren't enforced.
- **O:** observation on the reference trial org (Professional Edition trial,
  API 66.0), as a System Administrator.

The extracts of S3 say that invalid values are dropped when an interview is
paused. The org kept an invalid number (O24, O26). The observation wins.

## Observations

| # | Result |
|---|---|
| O1 | An active screen flow isn't an action: `NOT_FOUND`. |
| O2 | `recordId` in the address fills the input variable of that name. |
| O3, O22 | The Pause button needs an org setting, off by default, as well as `allowPause`. |
| O4, O20, O23 | Leaving a field shows its own errors: required, format, and the flow's validation rule. |
| O5 | Next shows every error at once, each under its field. |
| O6 | Conditional fields appear at once, without Next. |
| O7 | Numbers round to the field's scale. |
| O8 | Records are stored before the next screen shows. |
| O9 | Display text shows a choice's label; a multi-select joins with `;`. |
| O10, O11 | Previous undoes nothing. Next runs the elements again and makes a second record. A field that became hidden is empty. Later screens keep what was typed. |
| O12, O13 | The last screen has Finish, and finishing starts the flow again. |
| O14 | Enter doesn't submit. |
| O15 | Text stops at 255 characters. |
| O16, O17 | Display text renders typed HTML. A record choice's label drops tags and evaluates merge fields held in the record's name. |
| O18, O19 | Defaults fill in when the screen opens; record and picklist choices are offered. |
| O21 | An unhandled fault replaces the screen with a general message. |
| O24, O25, O26 | Pause doesn't check answers and takes an optional reason. Resume opens the same screen with the same answers. |
| O27 | Closing a resumed flow loses it without asking. |

Not observed: lookups beyond drawing the field, a user who can't run flows, a
reload in the middle of a flow, and a paused run whose flow version changes
(S3 covers the last).

## Decisions

The design's D72-01 to D72-12 stand, with these changes from the
[plan](../superpowers/plans/2026-12-19-plan-72-screen-flows.md) and its
execution. Each one overrides the design where they differ.

- **D72-03a, starting twice.** A start carries a `requestId` that the browser
  makes up. The same one returns the same run. A flow that ends before its
  first screen keeps a small record of how it ended for 24 hours, so that a
  repeated start doesn't run it again.
- **D72-05a, display text.** It travels as a small tree of allowed nodes, not
  as HTML. The browser builds elements from it.
- **D72-06a, failed steps.** A step that fails keeps none of its own record
  changes, as Plan 67 does for a failed interview. Earlier steps stay.
- **D72-07a, versions.** A run continues on the version it started with, also
  after a newer version is activated (S3). That version can't be deleted or
  replaced until the run ends
  ([Plan 66, G12](plan-66-flow-storage-activation.md)).
- **D72-07b, resumed runs.** A resumed run is listed under Paused flows while
  it is open too, so closing the tab or changing browsers doesn't hide it. The
  run says whether it was resumed. After a day without activity it is paused
  again, and its 90 days start then.
- **D72-10a, addresses.** The route is `candidate/screenFlows`, with runs
  under `candidate/screenFlows/-/runs`. A condition may name a second field of
  the same screen, and a choice carries its value when a condition on the same
  screen reads it.

## Deliberate differences

- Typed text and record values stay plain text in display text and choice
  labels. Salesforce renders and evaluates them (O16, O17).
- Finish closes the window, or shows "Flow finished" with Run again.
  Salesforce starts the flow again (O13).
- A resumed run stays in Paused flows until it finishes. Closing it in
  Salesforce loses it (O27).
- Closing a running flow asks first.
- A record page has a "Run flow" menu. Salesforce has none; an admin places
  each flow.

## Gaps

| Gap | What differs |
|---|---|
| G72-01 | Quick actions: SalesCompel has none, so a screen flow can't be launched from one. |
| G72-02 | Password fields are refused: their value would be stored with the run. |
| G72-03 | The name component (`flowruntime:name`) is refused. |
| G72-04 | The address component is refused. |
| G72-05 | File upload is refused. |
| G72-06 | Data tables are refused. |
| G72-07 | Sections with columns (`RegionContainer`) are refused. |
| G72-08 | Choices with their own text input (`userInput`) are refused. |
| G72-09 | Fields bound to a record's fields (`ObjectProvided`) are refused. |
| G72-10 | Every other component, custom ones included, is refused by name. |
| G72-11 | `WasSet` is refused, and `WasVisited` works only for screens (S1 offers it for other elements too). |
| G72-12 | A flow's own validation rule shows on Next, not on leaving the field (O23). |
| G72-13 | Display text doesn't follow typing on the same screen. Salesforce's behavior wasn't observed. |
| G72-14 | There is no org-wide switch for pausing (O3, O22). |
| G72-15 | Screen flows can't be subflows. |
| G72-16 | There is no `FlowInterview` object in the API (O25), and nobody else can see or resume a person's run. |
| G72-17 | Salesforce's `/flow/<name>` address isn't served; the app's is `#/flow/<name>`. |
| G72-18 | The menu shows the same flows on every object, since a flow can't say which object it is for. |
| G72-19 | Limits are SalesCompel's own: 10 MB of saved state (1 MB for a paused interview in Salesforce, S3), 200 record choices, 24 hours for a running run and 90 days for a paused one. |
| G72-20 | A choice without a value is refused. |
| G72-21 | `WasSelected` works for a single choice, not for a choice set. |
| G72-22 | A condition that compares a field from an earlier screen with a field of the current one uses the current field's saved answer, not what is being typed. |
| G72-23 | When records in a choice set share the same value, they count as one choice, and the first one's label is used. |
| G72-24 | A screen with `allowFinish` or `showFooter` set to false is refused. What each one hides wasn't observed, and ignoring it would let people past a screen meant to stop them. |

## What a visibility rule shows the browser

Fields appear and disappear while a person types, so the browser gets the
value that a rule compares with, even when it comes from a hidden variable or
a record the flow read. Don't compare a field with a secret in a visibility
rule. A validation rule runs on the server and sends only its result.

## Opening a link runs the flow

A link to a flow starts it, so elements before the first screen run as soon as
the link is opened, as in Salesforce. A flow that changes records before its
first screen changes them each time someone opens the link.

## Tests

The scenarios in
[`openspec/changes/plan-72-screen-flows`](../../openspec/changes/plan-72-screen-flows/)
name the tests for each decision. Database tests need `TEST_DATABASE_URL`,
`TEST_RECORDS_URL` and `TEST_IDENTITY_URL`. The acceptance step
`flows/screen-run` and the Playwright cases run in CI only; this record claims
no result for them.
