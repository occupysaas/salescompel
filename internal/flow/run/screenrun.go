package run

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"salescompel/internal/callout"
	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
	"salescompel/internal/records"
)

var maxScreenStateBytes = 10 << 20

type StepResult struct {
	State    State
	Finished bool
	Err      *Error
	// View describes the screen the step stopped at. Only the ...View and
	// ...Callouts entry points fill it, inside the step's own savepoint.
	View *ScreenView
}

func StartScreen(ctx context.Context, tx *records.Tx, g *flow.Graph, o Origin, inputs map[string]json.RawMessage, now time.Time) (StepResult, error) {
	return screenStep(ctx, tx, g, o, State{Answers: make(map[string]map[string]Answer)}, inputs, nil, now, false)
}

// StartScreenView is StartScreen that also describes the screen it stops at.
// A screen that can't be described fails the step, so none of the step's
// record changes stay and the failure is logged once with the screen as its element.
func StartScreenView(ctx context.Context, tx *records.Tx, g *flow.Graph, o Origin, inputs map[string]json.RawMessage, now time.Time) (StepResult, error) {
	return screenStep(ctx, tx, g, o, State{Answers: make(map[string]map[string]Answer)}, inputs, nil, now, true)
}

func ContinueScreen(ctx context.Context, tx *records.Tx, g *flow.Graph, o Origin, s State, answers map[string]Answer, now time.Time) (StepResult, error) {
	if n := g.Nodes[s.Screen]; n == nil || n.Screen == nil {
		return StepResult{}, fmt.Errorf("interview has no current screen %q", s.Screen)
	}
	return screenStep(ctx, tx, g, o, s, nil, answers, now, false)
}

// ContinueScreenView is ContinueScreen that also describes the screen it stops at, as StartScreenView does.
func ContinueScreenView(ctx context.Context, tx *records.Tx, g *flow.Graph, o Origin, s State, answers map[string]Answer, now time.Time) (StepResult, error) {
	if n := g.Nodes[s.Screen]; n == nil || n.Screen == nil {
		return StepResult{}, fmt.Errorf("interview has no current screen %q", s.Screen)
	}
	return screenStep(ctx, tx, g, o, s, nil, answers, now, true)
}

// JSON can represent a NUL that PostgreSQL text and formula parameters
// cannot. Check decoded strings (including record fields and collections)
// so a literal \u0000 remains valid.
func inputContainsNUL(raw json.RawMessage) bool {
	if !bytes.Contains(raw, []byte(`\u0000`)) {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	for {
		token, err := dec.Token()
		if err != nil {
			return false
		}
		if text, ok := token.(string); ok && strings.ContainsRune(text, 0) {
			return true
		}
	}
}

// StartScreenCallouts is StartScreenView for a step of a callout graph under
// a segment driver (records.Segments), as RunInterview is for Run: tx is
// bound to the driver's handle and the step runs in the driver's unit, with
// no retry savepoint, so nothing is replayed and no callout repeated. The
// step has one callout budget, since a screen step is one transaction. When
// Err is set, the failure is already logged and the caller rolls the step's
// work back (the driver's savepoint).
func StartScreenCallouts(ctx context.Context, tx *records.Tx, g *flow.Graph, o Origin, inputs map[string]json.RawMessage, now time.Time) (StepResult, error) {
	return screenCallouts(ctx, tx, g, o, State{Answers: make(map[string]map[string]Answer)}, inputs, nil, now)
}

// ContinueScreenCallouts is ContinueScreenView for a step of a callout graph
// under a segment driver, as StartScreenCallouts is.
func ContinueScreenCallouts(ctx context.Context, tx *records.Tx, g *flow.Graph, o Origin, s State, answers map[string]Answer, now time.Time) (StepResult, error) {
	if n := g.Nodes[s.Screen]; n == nil || n.Screen == nil {
		return StepResult{}, fmt.Errorf("interview has no current screen %q", s.Screen)
	}
	return screenCallouts(ctx, tx, g, o, s, nil, answers, now)
}

// refusedInputs refuses an input that holds a NUL before the step runs.
func refusedInputs(g *flow.Graph, inputs map[string]json.RawMessage) *Error {
	for _, name := range slices.Sorted(maps.Keys(inputs)) {
		if res := g.Resources[name]; res != nil && res.Input && inputContainsNUL(inputs[name]) {
			return &Error{StatusCode: "BAD_VALUE", Message: fmt.Sprintf("The input parameter %q contains a NUL character.", name)}
		}
	}
	return nil
}

func screenStep(ctx context.Context, tx *records.Tx, g *flow.Graph, o Origin, s State, inputs map[string]json.RawMessage, answers map[string]Answer, now time.Time, describe bool) (StepResult, error) {
	if e := refusedInputs(g, inputs); e != nil {
		return StepResult{Err: e}, nil
	}
	o.Source = "screen"
	i := &interview{guid: s.GUID, screenState: &s}
	var view *ScreenView
	failed, err := tx.Retry(records.BeginUnit(ctx), 1, func(ctx context.Context, attempt *records.Tx, _ map[int]error) error {
		var err error
		view, err = screenAttempt(ctx, attempt, g, o, i, &s, inputs, answers, now, describe, nil)
		return err
	})
	if err != nil {
		return StepResult{}, err
	}
	if failure := failed[0]; failure != nil {
		return screenFailure(tx, o, i, failure, now), nil
	}
	return StepResult{State: s, Finished: i.result.OK, View: view}, nil
}

// screenCallouts runs one step on the driver's handle. The attempt's errors
// are sorted as RetryChunk sorts those of one row: a limit or a chunk error
// fails the step, anything else ends it with the error.
func screenCallouts(ctx context.Context, tx *records.Tx, g *flow.Graph, o Origin, s State, inputs map[string]json.RawMessage, answers map[string]Answer, now time.Time) (StepResult, error) {
	if tx == nil {
		return StepResult{}, errors.New("run: a screen step of a callout graph needs a bound transaction")
	}
	if e := refusedInputs(g, inputs); e != nil {
		return StepResult{Err: e}, nil
	}
	o.Source = "screen"
	i := &interview{guid: s.GUID, screenState: &s}
	view, err := screenAttempt(ctx, tx, g, o, i, &s, inputs, answers, now, true, callout.NewBudget())
	var limit *records.LimitError
	var chunk *records.ChunkError
	switch {
	case err == nil:
		return StepResult{State: s, Finished: i.result.OK, View: view}, nil
	case errors.As(err, &limit):
		return screenFailure(tx, o, i, limit, now), nil
	case errors.As(err, &chunk) && len(chunk.Failures) > 0:
		return screenFailure(tx, o, i, chunk.Failures[0].Err, now), nil
	}
	return StepResult{}, err
}

// screenAttempt runs the step once on tx and updates s. It returns the
// screen it stopped at when describe is set. callouts is the step's callout
// budget; nil makes one on first use.
func screenAttempt(ctx context.Context, tx *records.Tx, g *flow.Graph, o Origin, i *interview, s *State, inputs map[string]json.RawMessage, answers map[string]Answer, now time.Time, describe bool, callouts *callout.Budget) (*ScreenView, error) {
	ctx, auto := tx.Automation(ctx)
	r := runner{ctx: ctx, g: g, origin: o, now: now, q: tx.FormulaQuerier(), auto: auto,
		mode: runMode(g, records.ModeUser), members: []*interview{i}, budget: &budget{}, callouts: callouts}
	if s.Screen == "" {
		r.start(i, inputs)
		if !i.done() {
			r.store(i, "$Flow.InterviewStartTime", value.DateTime(now))
			r.drive()
		}
	} else {
		if err := r.resumeScreen(i, s, answers); err != nil {
			return nil, err
		}
		r.runElements()
	}
	if r.err != nil {
		return nil, r.err
	}
	if len(i.result.Errors) == 0 {
		s.GUID, s.Values, s.Loops = i.guid, i.values, i.loops
		if i.next == "" {
			s.Screen = ""
		} else {
			s.show(i.next)
			s.Path = append(slices.Clip(s.Path), Visit{i.next, maps.Clone(i.loops)})
		}
		if _, err := s.MarshalJSON(); err != nil {
			return nil, err
		}
	}
	var view *ScreenView
	if describe && len(i.result.Errors) == 0 && !r.limited && i.next != "" {
		v, err := DescribeScreen(ctx, tx, g, *s, now)
		var fe *FlowError
		switch {
		case errors.As(err, &fe):
			i.element, i.elementKind = i.next, "screens"
			i.fail(fe.Code, fe.Message)
		case err != nil:
			return nil, err
		default:
			view = &v
		}
	}
	if r.limited {
		return nil, &records.LimitError{Message: limitMessage}
	}
	if len(i.result.Errors) > 0 {
		return nil, &records.ChunkError{Failures: []records.MasterFailure{{Rows: []int{0}, Err: interviewError{i.result}}}}
	}
	return view, tx.EndUnit(ctx)
}

// screenFailure maps the failure that rejected the step to the interview's
// result and logs it.
func screenFailure(tx *records.Tx, o Origin, i *interview, failure error, now time.Time) StepResult {
	if len(i.result.Errors) == 0 { // A saved-state limit or a queued master save can also reject the step.
		var limit *records.LimitError
		var api *records.APIError
		switch {
		case errors.As(failure, &limit):
			i.fail("LIMIT_EXCEEDED", limitMessage)
		case errors.As(failure, &api):
			i.fail(api.Code, api.Message)
		default:
			i.fail("UNKNOWN_EXCEPTION", failure.Error())
		}
	}
	o.report(tx, []Result{i.result}, []string{i.guid}, now)
	return StepResult{Err: &i.result.Errors[0]}
}

func (r *runner) resumeScreen(i *interview, s *State, answers map[string]Answer) error {
	// The caller can reuse the saved state after a rollback. Give this
	// attempt ownership of collections that AssignOwned may change in place.
	s.Values = maps.Clone(s.Values)
	for name, v := range s.Values {
		if v.Type().Collection {
			owned, err := value.Assign("Assign", value.Null(v.Type()), v)
			if err != nil {
				return err
			}
			s.Values[name] = owned
		}
	}
	s.answer(r.g, answers)
	i.next = r.g.Nodes[s.Screen].Next
	i.values, i.loops = s.Values, maps.Clone(s.Loops)
	i.element, i.elementKind = s.Screen, "screens"
	raw, err := s.MarshalJSON()
	if err != nil {
		return err
	}
	i.size, r.bytes = len(raw), len(raw)
	if i.size > maxInterviewBytes {
		r.limit(i)
	}
	return nil
}

func PreviousScreen(g *flow.Graph, s State, answers map[string]Answer) (State, bool) {
	n := g.Nodes[s.Screen]
	if len(s.Path) < 2 || n == nil || n.Screen == nil || !n.Screen.Back {
		return s, false
	}
	s.Values = maps.Clone(s.Values)
	s.answer(g, answers)
	s.Path = s.Path[:len(s.Path)-1]
	prev := s.Path[len(s.Path)-1]
	s.show(prev.Screen)
	s.Loops = maps.Clone(prev.Loops)
	for name, next := range s.Loops {
		loop := g.Nodes[name].Loop
		items := s.Values[loop.CollectionReference]
		if next > 0 && next <= items.Len() {
			index := next - 1
			if loop.IterationOrder == "Desc" {
				index = items.Len() - next
			}
			s.Values[name] = items.Item(index)
		}
	}
	return s, true
}
