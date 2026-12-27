package run

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"salescompel/internal/callout"
	"salescompel/internal/flow"
	"salescompel/internal/records"
)

// changedBeforeStart is the message of an interview of a callout graph that
// never started because what the graph uses changed since it was compiled.
const changedBeforeStart = "The setup this flow uses changed before the interview started, so it didn't run."

// RunInterview runs one interview of the callout graph g on tx, which a
// segment driver bound to its handle (records.NewSegments): the entry of the
// drivers (Plan 105, "Callout graphs and the segment driver"). Unlike Run it
// takes no retry savepoint, so nothing is replayed and no callout repeated.
// budget is the callout budget the interview shares with its subflows and
// with the other interviews of the call; nil gives it a fresh one. A failed
// interview is logged as Run logs one, index being its position in the call.
// When the result is not OK, the caller rolls the interview's work back; an
// error ends the run and is not logged.
func RunInterview(ctx context.Context, tx *records.Tx, g *flow.Graph, o Origin, index int, input map[string]json.RawMessage, budget *callout.Budget, now time.Time) (Result, error) {
	return runOneInterview(ctx, tx, g, o, index, input, budget, now, func(r *runner) { r.mode = runMode(g, records.ModeUser) })
}

// RunScheduledInterview is RunInterview for one record of a queued item or
// of a schedule-triggered flow, run as RunScheduled runs its records: with
// system access, the scheduled limits and the clock now. rec is the stored
// record, nil for a schedule-triggered flow without an object. It is logged
// as the interview at index 0.
func RunScheduledInterview(ctx context.Context, tx *records.Tx, g *flow.Graph, o Origin, rec map[string]any, budget *callout.Budget, now time.Time) (Result, error) {
	ctx = context.WithValue(ctx, scheduledTimeKey{}, now)
	return runOneInterview(ctx, tx, g, o, 0, nil, budget, now, func(r *runner) {
		r.mode, r.scheduled, r.scheduledLimits = records.ModeSystem, []map[string]any{rec}, true
	})
}

// runOneInterview runs the one interview of RunInterview and
// RunScheduledInterview; set gives the runner what differs between them.
func runOneInterview(ctx context.Context, tx *records.Tx, g *flow.Graph, o Origin, index int, input map[string]json.RawMessage, budget *callout.Budget, now time.Time, set func(*runner)) (Result, error) {
	if tx == nil {
		return Result{}, errors.New("run: an interview of a callout graph needs a bound transaction")
	}
	if budget == nil {
		budget = callout.NewBudget()
	}
	ctx, a := tx.Automation(ctx)
	r := runner{origin: o, ctx: ctx, q: tx.FormulaQuerier(), g: g, now: now, auto: a, callouts: budget}
	set(&r)
	out := make([]Result, 1)
	guids := make([]string, 1)
	r.attempt([]map[string]json.RawMessage{input}, guids, nil, out)
	if r.err != nil {
		return Result{}, r.err
	}
	res := out[0]
	if res.OK {
		var err error
		if res, err = r.endInterview(tx, res); err != nil {
			return Result{}, err
		}
	}
	o.reportInterview(tx, index, res, guids[0], now)
	return res, nil
}

// CatalogChanged is the result of an interview of a callout graph that did
// not start because what the graph uses changed since it was compiled. It is
// logged as a failed interview of the call at index.
func CatalogChanged(tx *records.Tx, o Origin, index int, now time.Time) Result {
	i := interview{}
	i.fail(codeCalloutCatalogChanged, changedBeforeStart)
	o.reportInterview(tx, index, i.result, "", now)
	return i.result
}

// endInterview saves the masters the interview queued, as runBatch does at
// the end of an attempt, and maps a failure to the interview's result.
func (r *runner) endInterview(tx *records.Tx, res Result) (Result, error) {
	err := tx.EndChunk(r.ctx)
	if err == nil {
		return res, nil
	}
	var limit *records.LimitError
	if errors.As(err, &limit) && len(r.members) > 0 {
		r.limit(r.members[0])
		return r.members[0].result, nil
	}
	i := interview{}
	var chunk *records.ChunkError
	var api *records.APIError
	switch {
	case errors.As(err, &chunk) && len(chunk.Failures) > 0:
		if e := chunk.Failures[0].Err; errors.As(e, &api) {
			i.fail(api.Code, api.Message)
		} else {
			i.fail("UNKNOWN_EXCEPTION", e.Error())
		}
	case errors.As(err, &api) && api.Status < 500:
		i.fail(api.Code, api.Message)
	default:
		return Result{}, err
	}
	return i.result, nil
}

// reportInterview logs one failed interview, as report does for a call.
func (o Origin) reportInterview(tx *records.Tx, index int, res Result, guid string, now time.Time) {
	if tx == nil || len(res.Errors) == 0 {
		return
	}
	e := res.Errors[0]
	if e.StatusCode == "INVALID_INPUT" && e.Element == "" {
		return
	}
	tx.AddFlowFailure(o.Failure(index, guid, e, now))
}
