# Plan 72 observations

Reference trial org, API 66.0, 2026-12-19, one administrator user, synthetic
data. The flow is `P72_Probe` (`processType` `Flow`), run in the browser at
`/flow/P72_Probe?recordId=<Account ID>`. `v1/` and `v2/` hold the two deployed
versions and `scripts/` writes them. Record and organization IDs are left out.

| # | What was done | Result |
|---|---|---|
| 1 | `GET /actions/custom/flow/P72_Probe` while it is active | `NOT_FOUND` "Invalid Action Name: P72_Probe". |
| 2 | Open the flow's URL with `recordId` | The first screen shows the value in display text: `recordId` filled the input variable of that name. |
| 3 | First screen, `allowBack` false, `allowPause` true | Only Next is shown. The org's `enableFlowPauseEnabled` is false, so there is no Pause button. |
| 4 | Focus moves through the empty required text field | "Complete this field." under the field, before Next. |
| 5 | Next with the required text blank, a number that breaks its validation rule, and a blank required field that is shown by a condition | The screen stays. Every error shows at once, each under its field. Required: "Please enter some valid input. Input is not optional." The rule shows its own `errorMessage`. |
| 6 | Tick the checkbox a visibility rule reads | The field appears at once, with no Next. |
| 7 | Number with scale 2: type 12.345, then 1.234 | Shown as 12.35 and 1.23 when the field loses focus. |
| 8 | Next with valid values; the flow then creates an Account and shows screen 2 | The Account is already stored while screen 2 is open. |
| 9 | Display text with merge fields | Date `December 20, 2026`, checkbox `true`, blank values empty. A choice field shows the choice's label (`Blue`), not its stored value (`Blue value`). Multi-select shows `Red;Blue`. |
| 10 | Type in screen 2, then Previous | Screen 1 returns with every answer. The Account stays. |
| 11 | Untick the checkbox so that the conditional field hides, then Next | The Create element runs again: there are two Accounts. The hidden field's value is empty. Screen 2 still holds what was typed before Previous. |
| 12 | Last screen | The button is Finish, not Next. |
| 13 | Finish | The flow starts again at its first screen with empty fields. |
| 14 | Press Enter in a text field | Nothing happens; the screen isn't submitted. |
| 15 | Type more than 255 characters in a text field | The input stops at 255: "Limit reached. You can only use 255 characters…" |
| 16 | Type `P72 <b>bold</b> &amp; {!recordId}` in a text field | Stored as typed. Display text renders it as HTML: the word is bold. |
| 17 | The same Account in a record choice set (v2) | The choice's label is `P72 bold & <record ID>`: the tags are dropped and the merge field in the stored name is evaluated. |
| 18 | Default value of a text field (v2) | Filled in when the screen opens. |
| 19 | Record choice set (limit 3, sorted) and picklist choice set (v2) | The records and the picklist's values are offered after `--None--`. |
| 20 | Standard components `lookup`, `email`, `phone`, `url`, `toggle`, `name` (v2) | All are drawn. Invalid email: "Enter a valid email address, such as name@email.com." Invalid URL: "You have entered an invalid format." |
| 21 | A Create element without a fault connector fails (v2) | The screen is replaced by "An unhandled fault has occurred in this flow" and "An unhandled fault has occurred while processing the flow. Please contact your system administrator for more information." There are no buttons. |
| 22 | Turn on `enableFlowPauseEnabled` and open v1 again | The first screen has a Pause button; that setting was the only difference. |
| 23 | Leave the number field with a value that breaks its validation rule | The rule's message shows at once, before Next. |
| 24 | Pause with the required field blank and the number invalid | Pause doesn't check the answers. A dialog asks for an optional "Pause Reason". After OK, the screen is replaced by the screen's `pausedText`. |
| 25 | Read `FlowInterview` | One row: status `Paused`, `CurrentElement` `S1`, `PauseLabel` the typed reason, `WasPausedFromScreen` true. The failed run of row 21 is there too, with status `Error`. |
| 26 | Resume from the interview's record page | The flow opens in a modal at the same screen with every answer, the invalid number included. The `FlowInterview` row is gone as soon as it opens. |
| 27 | Close that modal with the X | It closes without asking, and no interview is left: the paused run is lost. |

Afterwards the setting was put back to false (the retrieved settings file is
identical to the one from before), the flow was deactivated, and the probe's
Accounts and interviews were deleted.

`FlowInterview` is a queryable object with `InterviewLabel`, `PauseLabel`,
`CurrentElement`, `Guid`, `InterviewStatus` (Running, Paused, Completed,
VersionPaused, Error, Autosaved, Expired, Pending), `WasPausedFromScreen`,
`FlowVersionViewId`, `Error` and `OwnerId`.

Not observed: lookups beyond drawing the field, a user who can't run flows, a
reload in the middle of a flow, and what happens to a paused run when its flow
version changes.
