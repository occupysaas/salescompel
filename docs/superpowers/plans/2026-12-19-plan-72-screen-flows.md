# Plan 72 — Screen flows: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Active screen flows run in the app, from a record page or a link, with Next, Previous, Finish, Pause and Resume.

**Architecture:**
- **`internal/flow`** compiles `screens`, `choices` and `dynamicChoiceSets`, and accepts the flow type `Flow`.
- **`internal/flow/run`** drives one interview until it reaches a screen, then hands back its state. It also builds the screen's description and checks answers.
- **`internal/flow/interviews`** stores runs in `sc_flow.interviews`. Each step locks the row, runs, and saves in the transaction that writes the records.
- **`internal/platform`** serves `candidate/screenFlows`.
- **`web/src/flows`** draws a screen in a route modal.

**Tech Stack:** Go, PostgreSQL 17, pgx v5, Vue 3 (`web/`), the Node acceptance client (`compat/clients/node`). One migration, no new dependency.

**Spec:** [docs/superpowers/specs/2026-12-19-plan-72-screen-flows-design.md](../specs/2026-12-19-plan-72-screen-flows-design.md) ·
**Observations:** [compat/fixtures/plan-72/observation-log.md](../../../compat/fixtures/plan-72/observation-log.md) ·
**Record:** `docs/compat/plan-72-screen-flows.md` (Task 1) ·
**Issue:** [#120](https://github.com/occupysaas/salescompel/issues/120)

## Refinements of the spec

Reading the code changed these details. Where they differ, this plan wins.

1. **The route is `candidate/screenFlows`,** in the camelCase its neighbours use, not `screen-flows`. Runs are under `candidate/screenFlows/-/runs`, so a flow named `runs` can't collide: a flow name can't start with a hyphen.
2. **Display text travels as a small tree, not HTML.** The server parses the author's markup into allowed nodes and the browser builds elements from them. No HTML string reaches the page, so no sanitizer dependency is needed.
3. **Starting a run takes a `requestId`** that the browser makes up. Sending the same one again returns the same run. Without it, a lost reply to the start could repeat the records a flow creates before its first screen.
4. **A step that fails keeps none of its own changes.** That is what the runner does today for a failed interview (`runBatch` replays without it). Earlier steps stay committed.
5. **The actions list needs a filter.** `serveFlowActionList` lists every active flow and would show screen flows (O1).

## Global Constraints

- **Scope:** exactly the fields, choices and refusals of D72-01. No quick actions, no screen flow as a subflow.
- **One transaction per step.** Record changes, the saved run and its revision commit together.
- **Nothing extra reaches the browser:** only the screen description. Never the state, a hidden variable or a record the flow read.
- **Typed text stays text.** No HTML rendering and no merge evaluation of a value a user typed or a record holds.
- **Access:** a run belongs to one user. Every query filters by tenant and user. Any other caller gets 404, administrators included.
- **Limits:** text 255 characters, long text 131,072, saved state 10 MB, record choices 200, pause reason 255.
- **Cleanup:** running runs after 24 hours without activity, paused runs after 90 days, by the scheduler worker.
- **Package boundaries:** `internal/records` imports neither `internal/flow` nor `internal/platform`; `internal/flow` doesn't import `internal/platform`.
- **Migration number** is taken at merge (CONTRIBUTING.md "Migration numbers").
- **Repository rules:** no source file over 500 lines; injected clocks; no test compares elapsed time to a limit; top-level test names are unique across packages; no `t.Skip` in gated tests; web work follows docs/ui-ux.md; every string in all five catalogs; clean room.
- **Local checks:** focused `go test` per task, `go vet ./...`, `gofmt -l .`, `sh scripts/check-file-size.sh`, `sh scripts/check-dco.sh <base> HEAD`, web tests, type check and build. Before pushing, `npm --prefix compat/clients/node run check`. Full acceptance and Playwright run in CI.
- **Test database:** container `sc-p72-pg` on 127.0.0.1:55472. Suites sharing it run with `-p 1`.
- Every commit is `git commit -s` with the session's attribution lines.

## Review Focus

1. **Next is clicked twice, or the reply is lost and the person clicks again.** Expect one record and the second screen. Pinned by `TestScreenStepStaleRevision` and `TestScreenStepConcurrent` (Task 5).
2. **A name typed as `<img onerror=…>` or `{!$Flow.InterviewGuid}`, then shown on the next screen and used as a choice label.** Expect the literal characters. Pinned by `TestScreenMergedTextIsLiteral` (Task 4).
3. **A request that answers a hidden field, a field that isn't on the screen, or a choice that wasn't offered.** Expect the hidden answer dropped, and an error for the other two. Pinned by `TestScreenAnswersRefused` (Task 4).
4. **A person loses access to the record or field between two screens, or their paused run's flow is deactivated.** Expect the next step to use today's permissions, and Resume to say why it can't. Pinned by `TestScreenStepUsesCurrentAccess` and `TestScreenResumeUnavailable` (Task 5).
5. **A screen inside a loop, then Previous across two passes.** Expect the earlier screen with the earlier answers, and no crash on Next. Pinned by `TestScreenInLoopPrevious` (Task 3).

---

### Task 1: Compat record and OpenSpec change

Done by the controller; the observations are finished.

**Files:**
- Create: `docs/compat/plan-72-screen-flows.md` (layout of `docs/compat/plan-71-subflows-actions.md`); `openspec/changes/plan-72-screen-flows/{proposal.md,design.md,tasks.md,specs/flows/spec.md}`

- [ ] **Step 1:** Read the public documentation for the parts not observed: screen component metadata names, `WasVisited` and `WasSelected`, required components, and paused flows. Record URLs and access dates.
- [ ] **Step 2:** Write the record: sources, O1 to O27 summarized, decisions D72-01 to D72-12 with this plan's refinements, gaps G72-01 onwards (one per "Gap" and refused component in the spec), and a "Deliberate differences" list.
- [ ] **Step 3:** Write the OpenSpec change, one requirement per goal, with scenarios named after the tests below.
- [ ] **Step 4:** Commit `docs(plan-72): compatibility record and OpenSpec change`.

### Task 2: Checker — screens, fields and choices

**Files:**
- Create: `internal/flow/screen.go` (types), `internal/flow/compile_screens.go`, `internal/flow/compile_choices.go`, `internal/flow/compile_screens_test.go`
- Modify: `internal/flow/graph.go`, `internal/flow/compile.go` (schemas, dispatch, declarations), `internal/flow/compile_resource.go` (`reference`), `internal/flow/compile_logic.go` (operators), `internal/flow/active.go`
- Test: `internal/flow/testdata/screens/` (copy `compat/fixtures/plan-72/v1` and `v2`)

**Interfaces:**
- Produces:
  ```go
  type FieldKind string // "text" "number" "currency" "date" "datetime" "checkbox" "longText" "displayText"
                        // "dropdown" "radio" "checkboxGroup" "multiselect" "lookup" "email" "phone" "url" "toggle"
  type ScreenOp struct {
      Label, PausedText string
      PausedParts       []Part
      Back, Finish, Pause bool // allowBack, allowFinish, allowPause; each true when absent
      Fields            []ScreenField
      Last              bool   // no path leads to another screen
  }
  type ScreenField struct {
      Name                string
      Kind                FieldKind
      Type                value.Type
      Label, Help         []Part
      Text                []Part   // displayText
      Required            bool
      Default             *Operand
      Choices             []string // choice or choice set names, in order
      Rule                *FormulaRef // validation
      RuleMessage         []Part
      VisibleLogic        string
      Visible             []Condition
      Object, LookupField string // lookup: objectApiName, fieldApiName
  }
  type Choice struct { Name string; Label []Part; Type value.Type; Value *Operand }
  type ChoiceSet struct {
      Name, Object, DisplayField, ValueField, SortField, SortOrder, FilterLogic string
      Filters                         []Filter // the type recordLookups already uses
      Limit                           int            // 1 to 200; 200 when absent or above
      PicklistObject, PicklistField   string         // set for a picklist choice set
      Type                            value.Type
  }
  // Node gains Screen *ScreenOp. Graph gains Choices map[string]*Choice, ChoiceSets map[string]*ChoiceSet.
  // Node.Boundary() stays false for screens; Task 3 handles them separately.
  func ListActive(ctx context.Context, tx pgx.Tx) ([]Definition, error)        // now only AutoLaunchedFlow
  func ListActiveScreens(ctx context.Context, tx pgx.Tx) ([]Version, error)    // processType Flow, by label
  ```
- Rules:
  - Each field that takes input is a readable resource under its own name, with its `Type`. Component fields are read as `<Field>.value`, and lookup as `<Field>.recordId`; both resolve to that resource. Assigning to a screen field is refused as `unsupported-option`.
  - Component parameters: `lookup` takes literal `fieldApiName`, `objectApiName`, `label`, `required`, and an optional `recordId` default, and the field must be a single-target reference in the catalog. `email`, `phone`, `url`, `toggle` take `label`, `value`, `required`. Any other parameter is `unsupported-option`, named `<component>.<parameter>`.
  - Refusals give `unsupported-option` naming the thing: `PasswordField`, `RegionContainer`, `ObjectProvided`, `userInput` on a choice, and any other `extensionName` in full. Headers and layout hints (`showHeader`, `showFooter`, `inputsOnNextNavToAssocScrn`, `styleProperties`) are accepted and ignored.
  - A reference to a refused field isn't reported again as `invalid-reference`.
  - `WasVisited` needs a screen on its left, `WasSelected` a choice. `WasSet` stays refused.
  - `Last` is computed over every connector, loop and fault path.
  - A `screens` element in any flow type other than `Flow` is refused. `callable` in `targets.go` already refuses screen flows as subflows.
  - The kinds and the type are **not** registered here: Task 6 does that when they can run. Tests register them and clean up with `Unregister` and `UnregisterType`.

- [ ] **Step 1: Write the failing tests:**
  - `TestScreenProbesCompile`: v1 compiles with the 11 fields of S1 in order, `Back` false on S1, `Pause` false and `Last` true on S3. v2 is refused with exactly two reasons, `PasswordField` and `flowruntime:name`, and compiles once those two fields and the mention of `Who` in its display text are removed.
  - `TestScreenFieldRefusals`: a table with one row per refusal above.
  - `TestScreenFieldReferences`: a field, `Look.recordId` and `Mail.value` work in an assignment, a decision, a formula and display text; assigning to a field is refused; an unknown name is `invalid-reference`.
  - `TestScreenLast`: a decision with one branch to a screen is not last; a fault path to a screen is not last; a loop back to the screen is not last.
  - `TestScreenOnlyInScreenFlow`; `TestListActiveExcludesScreenFlows`; `TestListActiveScreens`.
- [ ] **Step 2:** `go test ./internal/flow -run 'Screen|ListActive' -count=1` fails.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `go test -p 1 ./internal/flow ./internal/metadeploy ./internal/dryrun -count=1` passes.
- [ ] **Step 5:** Commit `flow: check screens, screen fields and choices`.

### Task 3: Runtime — stop at a screen, save, continue

**Files:**
- Create: `internal/flow/value/encode.go`, `internal/flow/value/encode_test.go`, `internal/flow/run/screenrun.go`, `internal/flow/run/state.go`, `internal/flow/run/screenrun_test.go`
- Modify: `internal/flow/run/run.go` (`step`, `drive`), `internal/flow/run/interview.go`, `internal/flow/run/logic.go` (two operators)

**Interfaces:**
- Consumes: `Node.Screen`, `Graph.Choices`.
- Produces:
  ```go
  // value: exact round trip, type included; numbers as fractions, times with full precision.
  func (v Value) Encode() ([]byte, error)
  func Decode(raw []byte) (Value, error)

  // run
  type State struct {
      GUID, Screen string                        // Screen is "" before the first one
      Path         []Visit                       // screens shown, oldest first; the last is the current one
      Values       map[string]value.Value
      Answers      map[string]map[string]value.Value // last answers by screen, kept for returning to it
      Loops        map[string]int
  }
  type Visit struct { Screen string; Loops map[string]int }
  func (s State) MarshalJSON() ([]byte, error)
  func (s *State) UnmarshalJSON([]byte) error

  type StepResult struct { State State; Finished bool; Err *Error }
  func StartScreen(ctx context.Context, tx *records.Tx, g *flow.Graph, o Origin, inputs map[string]json.RawMessage, now time.Time) (StepResult, error)
  func ContinueScreen(ctx context.Context, tx *records.Tx, g *flow.Graph, o Origin, s State, answers map[string]value.Value, now time.Time) (StepResult, error)
  func PreviousScreen(g *flow.Graph, s State, answers map[string]value.Value) (State, bool) // false when there is none
  ```
- Rules:
  - `step` treats a screen like a finished member: it leaves the scan, with `next` still set to the screen. `execute` and `runBatch` are unchanged for flows without screens.
  - `StartScreen` and `ContinueScreen` run one member through `Tx.Retry`, as `runBatch` does, so a failure undoes the step and is reported with the source `screen`. An input the flow doesn't have gives `INVALID_INPUT` and isn't logged.
  - Running mode is `runMode(g, records.ModeUser)`. Limits, steps and query counts are fresh for each step. Retained bytes start at the state's size.
  - `ContinueScreen` stores the answers under the field names, then follows the screen's connector. Hidden fields are stored as null.
  - `PreviousScreen` runs nothing. It records the answers, drops the last `Visit` and restores that visit's loop positions. Variables keep their values. It returns false when the screen's `Back` is false.
  - `$Flow.InterviewStartTime` is saved and stays the start time; `CurrentDate` and `CurrentDateTime` are those of the step.
  - `WasVisited` is true when the screen is in `Path` or has answers.
  - Encoded state over 10 MB fails the step with `limitMessage`.

- [ ] **Step 1: Write the failing tests:**
  - `TestValueEncodeRoundTrip`: every kind, null of every kind, a collection, a record, 1/3 from a formula, and a date/time with microseconds. Each decodes equal and with the same type.
  - `TestScreenRunStopsAndContinues`: v1 stops at S1; answers lead to S2 with one Account; then S3; then `Finished`.
  - `TestScreenStateSurvivesJSON`: the same run, marshalling and unmarshalling the state between every step.
  - `TestScreenPreviousKeepsAnswers`: S2's text survives Previous and Next, and Next creates a second Account (O10, O11).
  - `TestScreenInLoopPrevious`: a loop over three items with a screen in it. Forward twice, back once, forward to the end. Each screen sees the right item.
  - `TestScreenStepFailure`: a Create that fails after one that succeeded leaves neither record, returns `Err` naming the element, and logs one failure with source `screen`. With a fault connector to a screen, it stops there with `$Flow.FaultMessage` set.
  - `TestScreenStateTooLarge`: the cap is a package variable the test lowers.
- [ ] **Step 2:** `go test ./internal/flow/value ./internal/flow/run -run 'Encode|Screen' -count=1` fails.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `go test -p 1 ./internal/flow/... -count=1` passes.
- [ ] **Step 5:** Commit `flow: run a screen flow one step at a time`.

### Task 4: Screen description and answers

**Files:**
- Create: `internal/flow/run/screenview.go`, `internal/flow/run/screenchoices.go`, `internal/flow/run/screenanswers.go`, `internal/flow/richtext/richtext.go`, and a test file beside each

**Interfaces:**
- Consumes: Task 2's types, Task 3's `State`.
- Produces:
  ```go
  // richtext. Marks and tags: p, br, b, i, u, ul, ol, li, a.
  type Node struct { Tag string `json:"tag,omitempty"`; Text string `json:"text,omitempty"`; Href string `json:"href,omitempty"`; Children []Node `json:"children,omitempty"` }
  func Parse(parts []Segment) []Node
  type Segment struct { Text string; Literal bool } // Literal: a merged value, never parsed as markup

  // run; the JSON is the spec's D72-10 shape
  type ScreenView struct {
      Name  string      `json:"name"`
      Back  bool        `json:"back"`
      Pause bool        `json:"pause"`
      Last  bool        `json:"last"`
      Fields []FieldView `json:"fields"`
  }
  type FieldView struct {
      Name     string        `json:"name"`
      Type     flow.FieldKind `json:"type"`
      Label    string        `json:"label"`
      Help     string        `json:"help"`
      Required bool          `json:"required"`
      Scale    int           `json:"scale"`
      MaxLength int          `json:"maxLength"`
      Value    any           `json:"value"`     // choice fields: choice id or a list of them
      ValueLabel string      `json:"valueLabel"` // lookup: the chosen record's name
      Choices  []ChoiceView  `json:"choices"`
      Content  []richtext.Node `json:"content"`
      Visible  *VisibleView  `json:"visible"`
  }
  type ChoiceView struct { ID string `json:"id"`; Label string `json:"label"` }
  type VisibleView struct { Logic string `json:"logic"`; Conditions []ConditionView `json:"conditions"` }
  type ConditionView struct { Field string `json:"field"`; Operator string `json:"operator"`; Value any `json:"value"`; Result *bool `json:"result"` }
  type FieldError struct { Field string `json:"field"`; Code string `json:"code"`; Message string `json:"message"` }

  func DescribeScreen(ctx context.Context, tx *records.Tx, g *flow.Graph, s State, now time.Time) (ScreenView, error)
  func ReadAnswers(ctx context.Context, tx *records.Tx, g *flow.Graph, s State, raw map[string]json.RawMessage, check bool, now time.Time) (map[string]value.Value, []FieldError, error)
  ```
- Rules:
  - A condition whose left side is a field on this screen is sent with its other side resolved. Any other condition is evaluated on the server and sent as `Result` with an empty `Field`.
  - The server works out visibility from the submitted answers, repeating until it settles, since a hidden field reads as null and may hide another. A cycle settles after as many passes as there are fields.
  - Choice ids are `<choice>` or `<set>.<value>`. The answer stores the choice's value. `WasSelected` and display text use the remembered id. Multi-select values join with `;`.
  - Record choices run through `records.Automation.QueryGroup` in the flow's mode and are read again when answers arrive. A chosen record that is no longer returned is refused.
  - A lookup answer must be a record of the target object that the user can read, checked by a query in user mode whatever the flow's mode.
  - `check` false (Previous, Pause) keeps each answer that has the right type and drops the rest. An out-of-range number or a missing required value is kept as it is (O24).
  - Error codes, which the web app localizes: `REQUIRED`, `TOO_LONG`, `BAD_VALUE`, `BAD_EMAIL`, `BAD_URL`, `BAD_CHOICE`, `NO_RECORD`, `RULE`. Only `RULE` has a message, the author's, as plain text.
  - A request naming a field that isn't on the screen is an error for the whole request (`INVALID_INPUT`), not a field error.
  - Numbers round half away from zero to the field's scale.
  - `richtext.Parse` keeps `href` only for `http`, `https` and `mailto`. It drops `script` and `style` with their content, and unwraps every other unknown tag. Unclosed tags close at the end of their parent.

- [ ] **Step 1: Write the failing tests:**
  - `TestRichText`: a table of each allowed tag, nesting, entities, an unclosed `<b>`, `javascript:` and `data:` links, an `onclick` attribute, `<script>`, and a `<` that starts no tag.
  - `TestScreenMergedTextIsLiteral`: `P72 <b>bold</b> &amp; {!$Flow.InterviewGuid}`, as an answer and as an Account name, comes back character for character in display text and as a record choice's label (O16, O17).
  - `TestDescribeScreenProbes`: golden JSON for v1's S1 and S2 and the trimmed v2's S1. The golden file holds no value of a variable that the screen doesn't show.
  - `TestScreenAnswersValid`: each kind; 12.345 at scale 2 stores 12.35; a choice stores its value while display text shows its label (O7, O9).
  - `TestScreenAnswersRefused`: each error code; two errors reported together (O5); an unknown field; a choice not offered; an answer for a hidden field dropped.
  - `TestScreenAnswersHidden`: a hidden required field isn't required and stores null; a chain of three dependent fields settles.
  - `TestScreenAnswersUnchecked`: the paused probe, blank required and number 50 (O24).
  - `TestScreenChoiceAccess`: a record and a field the user can't read never appear in a record choice set or a lookup in user mode.
- [ ] **Step 2:** `go test ./internal/flow/richtext ./internal/flow/run -run 'RichText|Screen' -count=1` fails.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `go test -p 1 ./internal/flow/... -count=1` passes.
- [ ] **Step 5:** Commit `flow: describe screens and check answers`.

### Task 5: Saved runs

**Files:**
- Create: `internal/migration/migrations/NNNN_flow_interviews.sql`, `internal/migration/flow_interviews_test.go`, `internal/flow/interviews/store.go`, `internal/flow/interviews/step.go`, `internal/flow/interviews/store_test.go`, `internal/flow/interviews/step_test.go`
- Modify: `internal/migration/migrate.go` (`manifest`), `internal/flow/schedule/worker.go` (beside `runlog.Prune`)

**Interfaces:**
- Consumes: Tasks 3 and 4.
- Produces, all taking the transaction-bound `*records.Tx` and its `pgx.Tx`:
  ```go
  type Caller struct { Tenant, User string; Catalog *metadata.Snapshot; Now time.Time }
  type Run struct {
      ID string; Revision int64; Status string // "running" "paused" "finished" "failed"
      FlowName, FlowLabel, RecordID, Reason string
      CreatedAt, UpdatedAt time.Time; ExpiresAt *time.Time // paused only
      Screen *run.ScreenView; PausedText []richtext.Node; Changed bool // a step after the start has run
  }
  var ErrNotFound, ErrUnavailable error
  type StaleError struct { Current Run }
  type AnswerError struct { Fields []run.FieldError }

  func Start(ctx, rtx, tx, c Caller, flowName, requestID string, inputs map[string]json.RawMessage) (Run, error)
  func Get(ctx, rtx, tx, c Caller, id string) (Run, error)
  func Next(ctx, rtx, tx, c Caller, id string, revision int64, answers map[string]json.RawMessage) (Run, error)
  func Previous(ctx, rtx, tx, c Caller, id string, revision int64, answers map[string]json.RawMessage) (Run, error)
  func Pause(ctx, rtx, tx, c Caller, id string, revision int64, answers map[string]json.RawMessage, reason string) (Run, error)
  func Resume(ctx, rtx, tx, c Caller, id string, revision int64) (Run, error)
  func Paused(ctx, tx, c Caller) ([]Run, error) // newest first
  func Discard(ctx, tx, c Caller, id string) error
  func Prune(ctx context.Context, tx pgx.Tx, tenant string, now time.Time) error
  ```
- Schema: the columns of D72-09, plus `request_id text NOT NULL`, unique on `(tenant_id,user_id,request_id)`, and `resumed boolean NOT NULL DEFAULT false`. `definition_id` cascades on delete. Row-level security, owner and grants as `sc_flow.scheduled_items`. The same migration adds `'screen'` to the `source` check of `sc_flow.interview_failures`.
- Rules:
  - Every step reads its row with `FOR UPDATE`, filtered by tenant and user. A different revision returns `StaleError` with the current screen.
  - A finished or failed step deletes the row, and the function still returns a `Run` and a nil error so that the transaction commits and the failure is logged.
  - `Next` on a screen with `AnswerError` changes nothing.
  - `Pause` needs the screen's `Pause`, else `INVALID_INPUT`. `Resume` sets the status to `running` and `resumed` to true.
  - A resumed run that goes 24 hours without activity returns to `paused` instead of being deleted, and its 90 days start then.
  - `Resume`, `Get` and the steps return `ErrUnavailable` when the version is gone, no longer compiles, or the flow has no active version. A running run continues on its own version when only the active version changed.

- [ ] **Step 1: Write the failing tests:**
  - `TestFlowInterviewsTable`: row-level security is on and forced; another tenant sees nothing; `screen` is an accepted failure source.
  - `TestScreenStepCommitsTogether`: rolling back after `Next` leaves neither the Account nor a new revision.
  - `TestScreenStepStaleRevision`: the same `Next` twice gives one Account and `StaleError` holding S2.
  - `TestScreenStepConcurrent`: two transactions call `Next` at once; one Account.
  - `TestScreenStartRequestID`: the same id returns the same run and runs the first elements once; another user's equal id doesn't collide.
  - `TestScreenRunOwner`: another user, and an administrator, get `ErrNotFound` from every function.
  - `TestScreenStepUsesCurrentAccess`: create permission removed between screens fails the step with the permission error.
  - `TestScreenPauseResume`: the invalid number and the reason come back (O24, O26). After `Resume`, the run is still there (D72-07).
  - `TestScreenResumeUnavailable`: a deactivated flow, and a version that no longer compiles.
  - `TestScreenNewVersionActivated`: a running run finishes on its own version.
  - `TestInterviewsPrune`: an injected clock at 23 and 25 hours, at 89 and 91 days, and for a resumed run.
- [ ] **Step 2:** `go test -p 1 ./internal/migration ./internal/flow/interviews -run 'FlowInterviews|Screen|InterviewsPrune' -count=1` fails.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `go test -p 1 ./internal/migration ./internal/flow/... -count=1` passes.
- [ ] **Step 5:** Commit `flow: save screen flow runs between steps`.

### Task 6: HTTP API and activation

**Files:**
- Create: `internal/platform/http_screen_flows.go`, `internal/platform/http_screen_flows_test.go`
- Modify: `internal/platform/http_setup_routes.go`, `internal/flow/run/register.go`, `api/candidate-openapi.yaml`, `compat/clients/node/src/candidate-openapi-flows.ts`, `compat/clients/node/test/candidate-openapi-inventory-plan71.ts` (or a sibling for this plan), `web/src/setup/flow-failures-api.ts` (`SOURCES`), `locales/messages/*.json` (the `screen` source label)

**Interfaces:**
- Produces, for any signed-in user:

  | Request | Success |
  |---|---|
  | `GET candidate/screenFlows?recordId=<id>` | `{flows: [{name, label, description}]}`: those with a text, non-collection input named `recordId` |
  | `POST candidate/screenFlows/{name}/runs` `{requestId, inputs}` | 201 and a run |
  | `GET candidate/screenFlows/-/runs?status=paused` | `{runs: [{id, revision, flowName, flowLabel, reason, recordId, updatedAt, expiresAt}]}` |
  | `GET candidate/screenFlows/-/runs/{id}` | a run |
  | `POST …/runs/{id}/next`, `/previous`, `/pause`, `/resume` | a run |
  | `GET …/runs/{id}/lookup?field=&q=` | `{records: [{id, name}]}`, at most 20, by name |
  | `DELETE …/runs/{id}` | 204 |

  A run is `{id, revision, status, flowLabel, recordId, changed, screen, pausedText}`. `screen` is null unless the status is `running`.
- Errors: 400 `INVALID_ANSWERS` with `fields: [{field, code, message}]`; 400 `INVALID_INPUT`; 404 `NOT_FOUND`; 409 `STALE_REVISION` with `run`; 409 `FLOW_UNAVAILABLE`. A failed step is 200 with status `failed` and no detail of the error.
- Inputs from the address arrive as text. A string is converted to the variable's type; a record or collection variable refuses it.
- The steps run in `Store.withinTx` with `records.BeginUnit`, so the Plan 71 flush logs failures and sends the error email.
- `register.go` adds `RegisterType("Flow", "")` and the kinds `screens`, `choices`, `dynamicChoiceSets`.

- [ ] **Step 1: Write the failing tests:**
  - `TestScreenFlowHTTPJourney`: start, a 400 with two field errors, next, previous, next, pause, list, resume, finish. Then GET is 404.
  - `TestScreenFlowHTTPStale`: 409 carries the current screen. `TestScreenFlowHTTPFailure`: status `failed`, no element or message in the body, one entry in `candidate/flowFailures` with source `screen`.
  - `TestScreenFlowHTTPMenu`: lists only active screen flows with a text `recordId` input.
  - `TestScreenFlowHTTPInputs`: text converted to number, date and boolean; an output-only variable and an unknown one refused.
  - `TestScreenFlowHTTPLookup`: only readable records; a field that isn't a lookup is 400; `%` and `_` in `q` match literally.
  - `TestScreenFlowNotAnAction`: absent from the list, and `NOT_FOUND` or today's equivalent by name (O1).
  - `TestDeployScreenFlowActivates`: a deploy of v1 with status Active ends active; v2 as observed stays inactive with its two reasons.
- [ ] **Step 2:** `go test -p 1 ./internal/platform -run 'ScreenFlow' -count=1` fails.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Those pass, and so do `go test -p 1 ./api ./internal/demand ./internal/dryrun ./internal/metadeploy -count=1`, `go test -p 1 ./internal/platform -run 'OpenAPI|Flow|AccessMatrix' -count=1` and `npm --prefix web test`.
- [ ] **Step 5:** Commit `platform: screen flow API, and screen flows activate`.

### Task 7: Web — the run window

**Files:**
- Create in `web/src/flows/`: `screen-flows-api.ts`, `screen-run-state.ts`, `screen-visibility.ts`, `FlowRun.vue`, `ScreenField.vue`, `ScreenLookup.vue`, `RichText.vue`, `PauseDialog.vue`; `web/test/screen-run.test.ts`, `web/test/screen-visibility.test.ts`
- Modify: `web/src/app/routes.ts`, `web/src/app/modal-layers.ts`, `web/src/router.ts`, `locales/messages/*.json` (all five)

**Interfaces:**
- Consumes: Task 6's endpoints.
- Produces:
  - Routes `/flow/:name` and `/flow-run/:id`, both `{ modal: 'standard', kind: 'form' }`. Without a page underneath, the fallback is `/`.
  - `class ScreenRunState { start(name, query), open(id), next(), previous(), pause(reason), resume(id), discard(); run, answers, errors, busy, error }`
  - `visibleFields(view: ScreenView, answers: Answers): Set<string>`, following Task 4's rules. Both suites read the cases in `internal/flow/run/testdata/visibility.json`, so the two implementations can't drift.

```text
New visit                                             [X]
----------------------------------------------------------
Account: Acme
* Visit date   [ Dec 19, 2026 ]
  Reason       [ --None--   v ]
  Enter a visit date.
----------------------------------------------------------
[Pause]                              [Previous] [Next]
```

- Behaviour:
  - After a start, the route is replaced by `/flow-run/<id>`, so a reload opens the run and Back doesn't start another.
  - A 409 `STALE_REVISION` shows the screen it carries, with a note that the flow had already moved on.
  - A network error keeps the answers and the screen, with Retry. Retry sends the same revision, or the same `requestId` for a start.
  - Closing: a running run always asks. Discarding deletes it. The dialog adds that saved changes stay when `changed` is true. A resumed run asks only with unsaved answers, isn't deleted, and says that it stays in Paused flows. Finished, failed and paused windows close without asking.
  - Finish closes the window when the run has a record or a page under it, and that page reloads. Otherwise it shows "Flow finished" with Run again and Close.
  - `RichText.vue` renders nodes with `h()`. `v-html` isn't used. Links open in a new tab with `rel="noopener noreferrer"`.
  - Errors sit under their field, tied with `aria-describedby`. Focus goes to the first error, or to the first field of a new screen. Radio and checkbox groups are `fieldset` with `legend`.
  - A choice label and a flow's own text are in `<bdi>`.

- [ ] **Step 1: Write the failing tests:** start then route replacement; next sends only visible fields and the revision; field errors land on their fields and clear on the next submit; a stale reply swaps the screen; a retry reuses `requestId`; buttons are disabled while busy; each closing case above; every error code has a string in every catalog; `<img onerror>` in a rich text node shows as text; the shared visibility cases.
- [ ] **Step 2:** `npm --prefix web test` fails on the new files.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `npm --prefix web test` and `npm --prefix web run build` pass.
- [ ] **Step 5:** Commit `web: run a screen flow`.

### Task 8: Web — Run flow menu and Paused flows

**Files:**
- Create: `web/src/flows/RunFlowMenu.vue`, `web/src/flows/PausedFlows.vue`, `web/src/flows/paused-flows-state.ts`, `web/test/paused-flows.test.ts`
- Modify: `web/src/records/RecordView.vue` (`#actions`), `web/src/app/routes.ts`, `web/src/router.ts`, `locales/messages/*.json`

**Interfaces:**
- Consumes: Task 6's menu and paused list, Task 7's routes.
- Produces: route `/paused-flows`; the menu links to `/flow/<name>?recordId=<id>`.

- Behaviour:
  - The menu is a button that opens a list of links, closes on Escape and returns focus to the button. It is absent while loading, when the request fails, and when there are no flows. It isn't shown for a converted lead.
  - The menu's last entry is "Paused flows", with the person's number of paused runs, when there are any.
  - Paused flows shows flow, reason, last change and expiry, with Resume and Delete. Delete confirms in an `AppModal`. A `FLOW_UNAVAILABLE` reply keeps the row and explains that it can only be deleted.
  - A run over a record opens as a form over the record's detail modal, which `modal-layers` already allows. Closing it reloads the record.

- [ ] **Step 1: Write the failing tests:** the menu's hidden cases and links; flow names and record ids are encoded; the list loads, resumes and deletes; an unavailable flow keeps its row; closing a run returns to the record's address.
- [ ] **Step 2:** `npm --prefix web test` fails on the new file.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `npm --prefix web test` and `npm --prefix web run build` pass.
- [ ] **Step 5:** Commit `web: start screen flows from a record, and resume paused ones`.

### Task 9: Acceptance, docs, close-out

**Files:**
- Create: `compat/fixtures/plan-72/acceptance/P72_Visit.flow-meta.xml`, `compat/clients/node/src/candidate-screen-flow-steps.ts`, `compat/clients/node/test/candidate-screen-flow-steps.test.ts`, `web/test/screen-flows.spec.ts`
- Modify: `compat/clients/node/src/candidate-flow-steps.ts` and the two tests that list its steps, `compat/clients/node/src/candidate-acceptance-browser-coverage.ts`, `docs/compatibility.md`, `docs/compat/plan-67-flow-runtime.md` (the gap for screen operators), `docs/deployment.md` (cleanup needs a scheduler worker), `docs/paths/README.md`, `openspec/changes/plan-72-screen-flows/tasks.md`

- [ ] **Step 1:** Add the acceptance step `flows/screen-run`: deploy `P72_Visit`, start it with a record, send an invalid answer, go on, back and on again, pause, resume and finish. Check the records it made, then clean up.
- [ ] **Step 2:** Add Playwright cases: run `P72_Visit` from an Account page with the keyboard only; reload on the second screen; pause and resume; close with the discard dialog; the same first screen in `iw`. Each runs the axe check that the other specs use.
- [ ] **Step 3:** Update the docs above. `docs/compatibility.md` lists the supported fields, the refused ones and the deliberate differences, and warns that a link to a flow runs its first elements on opening.
- [ ] **Step 4:** Run the local checks in Global Constraints. All pass.
- [ ] **Step 5:** Commit `plan-72: acceptance, compatibility and close-out`. After the final review, renumber the migration if `main` moved, run `scripts/check-migrations.sh`, push, and open the pull request with `Closes #120` and the `full-ci` label, because the plan changes the flow runner that every save uses.
