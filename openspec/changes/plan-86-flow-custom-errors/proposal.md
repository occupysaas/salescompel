# Change: plan-86-flow-custom-errors

## Why

Admins use the Custom Error element to stop a save with their own message,
often instead of a validation rule. Plans 68 and 69 refuse every
record-triggered flow that contains one (G68-01, G69-01), so an org that uses
the element can't activate those flows here. The
[implementation plan](../../../docs/superpowers/plans/2026-12-20-plan-86-flow-custom-errors.md)
defines the scope (a Short plan, no design). The
[compatibility record](../../../docs/compat/plan-86-flow-custom-errors.md)
holds the sources (read 2026-12-20), decisions D86-01…13 and gaps
G86-01…14 that this package restates. No org is authorized: Plan 68's
observation 1c is the only observed shape. The rest is documented or assumed.

## What Changes

- Activation accepts Custom Error elements in before-save and after-save
  flows, with window and field messages. It still refuses them in other flow
  types and on scheduled paths, and refuses an element that breaks the
  documented message rules: one window message, one message per field, no
  compound field, at most 255 characters as written.
- At run time the element fails the triggering record with
  `FIELD_CUSTOM_VALIDATION_EXCEPTION`, one error per message, and no flow
  prefix. In a bulk write or with `allOrNone` false, only that record fails.
- An after-save Custom Error rolls back the record and what that flow and
  earlier flows wrote, as an unhandled fault does (D69-05a). It is not logged
  as a failed interview.
- The dry run stops reporting such flows as `flow-inactive`.

## Capabilities

### Modified Capabilities

- `flows`: Custom Error elements in record-triggered flows.

## Impact

- **Checker:** `internal/flow` (`compile_errors.go`, the trigger and schedule
  checks).
- **Runtime:** `internal/flow/run` (the element's step, the error it returns,
  and the before-save and after-save wrappers).
- **No change** to `internal/records`, the API description, the web app or
  storage. The dry run needs no code change.
- **Tests and clients:** tests on every write path in `internal/platform`,
  and the acceptance step `flows/custom-error`.

Out of scope:
- Custom errors in screen flows (Plan 72's scope) and in delete-triggered
  flows (Plan 87 merged first and refuses them; a follow-up can extend
  `customErrorAllowed`).
- Showing the message text in the app's record form: the app stays as it
  is for validation rules (D86-12, G86-10).
- Changing how Collections `allOrNone` true isolates a row that an
  after-save flow failed (D86-07, G86-12).
