package interviews

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/contract"
	"salescompel/internal/fieldtype"
	"salescompel/internal/flow/run"
	"salescompel/internal/records"
)

// step opens the run for the revision the request saw. A run whose step is
// marked busy is refused first (ErrBusy). An old revision changes nothing
// and answers with the current state; a failing run answers as failed.
func step(ctx context.Context, rtx *records.Tx, tx pgx.Tx, c Caller, id string, revision int64) (*session, *Run, error) {
	s, err := open(ctx, rtx, tx, c, id, "running", "paused")
	if err != nil {
		return nil, nil, err
	}
	if err := busy(ctx, tx, c, &s.row); err != nil {
		return nil, nil, err
	}
	if s.row.revision != revision {
		current, err := s.present()
		if err != nil {
			return nil, nil, err
		}
		if current.Status == "failed" {
			return nil, &current, nil
		}
		return nil, nil, &StaleError{Current: current}
	}
	return s, nil, nil
}

// running makes sure the run isn't paused.
func (s *session) running() error {
	if s.row.status != "running" {
		return contract.Invalid("INVALID_INPUT", "The screen flow run is paused. Resume it first.")
	}
	return nil
}

// read turns the request's answers into the screen's answers. A flow error in
// the screen's own formulas fails the run; nothing has changed by then.
func (s *session) read(raw map[string]json.RawMessage, check bool) (map[string]run.Answer, []run.FieldError, *Run, error) {
	answers, issues, err := run.ReadAnswers(s.ctx, s.rtx, s.graph, s.state, raw, check, s.c.Now)
	var fe *run.FlowError
	if errors.As(err, &fe) {
		r, err := s.fail(fe.Code, fe.Message)
		return nil, nil, &r, err
	}
	return answers, issues, nil, err
}

// Next checks the answers, stores them and runs to the next screen. The
// record changes, the saved run and its revision commit together. A step that
// finishes or fails deletes the run and still returns it without an error, so
// the caller commits the deletion and the failure log; the failed step's own
// record changes are gone. A step of a callout graph is refused with
// ErrCallouts before anything changes: it runs through NextCallouts.
func Next(ctx context.Context, rtx *records.Tx, tx pgx.Tx, c Caller, id string, revision int64, answers map[string]json.RawMessage) (Run, error) {
	s, done, err := step(ctx, rtx, tx, c, id, revision)
	if err != nil || done != nil {
		return orZero(done), err
	}
	if s.graph.Callouts {
		return Run{}, ErrCallouts
	}
	if err := s.running(); err != nil {
		return Run{}, err
	}
	read, issues, done, err := s.read(answers, true)
	if err != nil || done != nil {
		return orZero(done), err
	}
	if len(issues) > 0 {
		return Run{}, &AnswerError{Fields: issues}
	}
	res, err := run.ContinueScreenView(ctx, rtx, s.graph, s.origin, s.state, read, c.Now)
	if err != nil {
		return Run{}, err
	}
	if res.Err != nil {
		return s.end("failed")
	}
	if res.Finished {
		return s.end("finished")
	}
	if err := s.save(res.State, "running", s.row.reason, s.row.resumed, true); err != nil {
		return Run{}, err
	}
	r := s.row.run()
	r.Screen = res.View
	return r, nil
}

// Previous stores the screen's answers without checking them and shows the
// screen before. It undoes nothing.
func Previous(ctx context.Context, rtx *records.Tx, tx pgx.Tx, c Caller, id string, revision int64, answers map[string]json.RawMessage) (Run, error) {
	s, done, err := step(ctx, rtx, tx, c, id, revision)
	if err != nil || done != nil {
		return orZero(done), err
	}
	if err := s.running(); err != nil {
		return Run{}, err
	}
	read, _, done, err := s.read(answers, false)
	if err != nil || done != nil {
		return orZero(done), err
	}
	back, ok := run.PreviousScreen(s.graph, s.state, read)
	if !ok {
		return Run{}, contract.Invalid("INVALID_INPUT", "There is no screen to go back to.")
	}
	if _, err := json.Marshal(back); err != nil { // too large: nothing changes
		return Run{}, err
	}
	if err := s.save(back, "running", s.row.reason, s.row.resumed, s.row.stepped); err != nil {
		return Run{}, err
	}
	return s.present()
}

// Pause stores the screen's answers without checking them, with an optional reason.
func Pause(ctx context.Context, rtx *records.Tx, tx pgx.Tx, c Caller, id string, revision int64, answers map[string]json.RawMessage, reason string) (Run, error) {
	s, done, err := step(ctx, rtx, tx, c, id, revision)
	if err != nil || done != nil {
		return orZero(done), err
	}
	if err := s.running(); err != nil {
		return Run{}, err
	}
	if !s.graph.Nodes[s.state.Screen].Screen.Pause {
		return Run{}, contract.Invalid("INVALID_INPUT", "This screen doesn't allow pausing.")
	}
	if !fieldtype.ValidText(reason, maxReason) {
		return Run{}, contract.Invalid("INVALID_INPUT", "The pause reason must be valid text of at most 255 characters without NUL.")
	}
	read, _, done, err := s.read(answers, false)
	if err != nil || done != nil {
		return orZero(done), err
	}
	saved := run.SaveAnswers(s.graph, s.state, read)
	if _, err := json.Marshal(saved); err != nil { // too large: nothing changes
		return Run{}, err
	}
	if err := s.save(saved, "paused", reason, false, s.row.stepped); err != nil {
		return Run{}, err
	}
	return s.present()
}

// Resume opens the paused run's screen with its answers. The run stays saved
// until it finishes; if it goes a day idle, it returns to paused.
func Resume(ctx context.Context, rtx *records.Tx, tx pgx.Tx, c Caller, id string, revision int64) (Run, error) {
	s, done, err := step(ctx, rtx, tx, c, id, revision)
	if err != nil || done != nil {
		return orZero(done), err
	}
	if s.row.resumed && s.row.status == "running" {
		return s.present()
	}
	if s.row.status != "paused" {
		return Run{}, contract.Invalid("INVALID_INPUT", "The screen flow run isn't paused.")
	}
	if err := s.save(s.state, "running", s.row.reason, true, s.row.stepped); err != nil {
		return Run{}, err
	}
	return s.present()
}

func orZero(r *Run) Run {
	if r == nil {
		return Run{}
	}
	return *r
}
