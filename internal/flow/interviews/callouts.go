package interviews

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/contract"
	"salescompel/internal/flow"
	"salescompel/internal/flow/run"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

// Steps of a callout graph (Plan 105, "Entry points", screen). They run in a
// segment driver that the caller owns, since a callout commits the step's
// transaction and calls out with none open.

// Hooks are what a step of a callout graph gives its segment driver.
type Hooks struct {
	// Mark marks the run busy before a callout of timeout
	// (records.SegmentOptions.BeforeCallout).
	Mark func(ctx context.Context, tx pgx.Tx, timeout time.Duration) error
	// Current checks, in a segment after a callout, that the step's graph
	// compiled from catalog is the one it runs; otherwise it returns an
	// error wrapping records.ErrCatalogChanged.
	Current func(ctx context.Context, tx pgx.Tx, catalog *metadata.Snapshot) error
}

// Driver runs one step of a callout graph in segments (records.Segments):
// work in the first segment and on after each callout, then finish in the
// last, as Segments.Run does. In the first segment it reads the caller's
// access and catalog as a request does and passes the Caller with that
// catalog; after each callout it reads them again and calls h.Current.
// finish's rtx is nil when the first segment never reached work.
type Driver func(ctx context.Context, h Hooks, work func(ctx context.Context, c Caller, rtx *records.Tx, tx pgx.Tx) error,
	finish func(ctx context.Context, rtx *records.Tx, tx pgx.Tx, err error) error) error

var (
	// errStepFailed is what a step's work returns for a run that failed, so
	// that the driver rolls the step's writes back while its failure log is
	// kept.
	errStepFailed = errors.New("interviews: the screen flow step failed")
	// errNoCallout refuses a callout during the claim of a step, which runs
	// no flow.
	errNoCallout = errors.New("interviews: the claim of a step can't call out")
)

// claimHooks are the hooks of a claim; it never calls out.
var claimHooks = Hooks{
	Mark:    func(context.Context, pgx.Tx, time.Duration) error { return errNoCallout },
	Current: func(context.Context, pgx.Tx, *metadata.Snapshot) error { return errNoCallout },
}

// in returns the driver's caller d with the request's clocks.
func (c Caller) in(d Caller) Caller {
	d.Now, d.Clock = c.Now, c.Clock
	return d
}

// StartCallouts is Start for a callout graph, through the driver d, which it
// runs twice. The claim checks the start and claims the request id as Start
// does, and commits the new row marked busy: a row lock or an uncommitted
// claim would make the flow's first callout fault, since a callout never
// follows uncommitted work, so the mark keeps other requests out instead.
// The step then runs the flow on the marked row, renews the mark before each
// callout and saves the run in its last segment, which clears the mark. A
// start whose inputs are refused deletes its row; one that fails is saved
// as failed, its record changes rolled back. c carries the tenant, the user
// and the clocks; each run of d gives the catalog.
func StartCallouts(ctx context.Context, d Driver, c Caller, flowName, requestID string, inputs map[string]json.RawMessage) (Run, error) {
	var s *session
	var out Run
	var done bool
	err := d(ctx, claimHooks, func(ctx context.Context, dc Caller, rtx *records.Tx, tx pgx.Tx) error {
		claimed, r, err := claim(ctx, rtx, tx, c.in(dc), flowName, requestID, inputs, false)
		if err != nil {
			return err
		}
		if r != nil {
			out, done = *r, true
			return nil
		}
		s = claimed
		return s.mark(ctx, tx, 0)
	}, nil)
	if err != nil {
		return Run{}, err
	}
	if done {
		return out, nil
	}
	var refused error // the refusal of the inputs, answered once the row is gone
	token := s.token  // the claim's mark; a save sets s.token to "" before it commits
	err = d(ctx, s.hooks(), func(ctx context.Context, dc Caller, rtx *records.Tx, tx pgx.Tx) error {
		if err := s.reopen(ctx, rtx, tx, c.in(dc)); err != nil {
			return err
		}
		if err := s.compile(); err != nil {
			return err
		}
		s.fingerprint = s.graph.Fingerprint()
		res, err := run.StartScreenCallouts(ctx, rtx, s.graph, s.origin, inputs, s.c.Now)
		if err != nil {
			return err
		}
		switch {
		case res.Err != nil && res.Err.Element == "" && (res.Err.StatusCode == "INVALID_INPUT" || res.Err.StatusCode == "BAD_VALUE"):
			refused = contract.Invalid(res.Err.StatusCode, res.Err.Message)
			return errStepFailed
		case res.Err != nil:
			return errStepFailed
		case res.Finished:
			if err := s.save(run.State{}, "finished", "", false, false); err != nil {
				return err
			}
			out = s.row.run()
			return nil
		}
		if err := s.save(res.State, "running", "", false, false); err != nil {
			return err
		}
		out = s.row.run()
		out.Screen = res.View
		return nil
	}, func(ctx context.Context, rtx *records.Tx, tx pgx.Tx, err error) error {
		// Only the bare sentinel is a failed run: joined with another
		// error, the driver failed too. A start unmarked by unmark keeps
		// its row running without state, which a later claim of the
		// request id starts afresh.
		if err != errStepFailed {
			return s.unmark(ctx, tx, token, err)
		}
		s.rebind(ctx, rtx, tx)
		if refused != nil {
			return s.delete()
		}
		if err := s.save(run.State{}, "failed", "", false, false); err != nil {
			return err
		}
		out = s.row.run()
		return nil
	})
	switch {
	case err == errStepFailed && refused != nil:
		return Run{}, refused
	case err != nil && err != errStepFailed:
		return Run{}, err
	}
	return out, nil
}

// NextCallouts is Next for a callout graph, through the driver d, which it
// runs twice. The claim opens the run for the revision the request saw and
// checks the answers as Next does, and commits the row marked busy, as
// StartCallouts does. The step then runs the flow on the marked row, renews
// the mark before each callout and saves the run in its last segment, which
// clears the mark. A step that fails deletes the run, its record changes
// rolled back, and still returns it without an error.
func NextCallouts(ctx context.Context, d Driver, c Caller, id string, revision int64, answers map[string]json.RawMessage) (Run, error) {
	var s *session
	var out Run
	var done bool
	err := d(ctx, claimHooks, func(ctx context.Context, dc Caller, rtx *records.Tx, tx pgx.Tx) error {
		opened, r, err := step(ctx, rtx, tx, c.in(dc), id, revision)
		if err != nil {
			return err
		}
		if r == nil {
			if err := opened.running(); err != nil {
				return err
			}
			var issues []run.FieldError
			if _, issues, r, err = opened.read(answers, true); err != nil {
				return err
			}
			if r == nil && len(issues) > 0 {
				return &AnswerError{Fields: issues}
			}
		}
		if r != nil {
			out, done = *r, true
			return nil
		}
		s = opened
		return s.mark(ctx, tx, 0)
	}, nil)
	if err != nil {
		return Run{}, err
	}
	if done {
		return out, nil
	}
	token := s.token // the claim's mark; a save sets s.token to "" before it commits
	err = d(ctx, s.hooks(), func(ctx context.Context, dc Caller, rtx *records.Tx, tx pgx.Tx) error {
		if err := s.reopen(ctx, rtx, tx, c.in(dc)); err != nil {
			return err
		}
		if err := s.load(); err != nil {
			return err
		}
		s.fingerprint = s.graph.Fingerprint()
		read, issues, r, err := s.read(answers, true)
		if err != nil {
			return err
		}
		if r != nil {
			out = *r
			return nil
		}
		if len(issues) > 0 {
			return &AnswerError{Fields: issues}
		}
		res, err := run.ContinueScreenCallouts(ctx, rtx, s.graph, s.origin, s.state, read, s.c.Now)
		if err != nil {
			return err
		}
		if res.Err != nil {
			return errStepFailed
		}
		if res.Finished {
			out, err = s.end("finished")
			return err
		}
		if err := s.save(res.State, "running", s.row.reason, s.row.resumed, true); err != nil {
			return err
		}
		out = s.row.run()
		out.Screen = res.View
		return nil
	}, func(ctx context.Context, rtx *records.Tx, tx pgx.Tx, err error) error {
		if err != errStepFailed { // as in StartCallouts
			return s.unmark(ctx, tx, token, err)
		}
		s.rebind(ctx, rtx, tx)
		r, err := s.end("failed")
		if err != nil {
			return err
		}
		out = r
		return nil
	})
	if err != nil && err != errStepFailed {
		return Run{}, err
	}
	return out, nil
}

// hooks are the session's hooks for its driver. Mark counts each callout the
// step begins, before marking: a mark that fails still counts, so that the
// step's mark is never cleared early (unmark).
func (s *session) hooks() Hooks {
	return Hooks{
		Mark: func(ctx context.Context, tx pgx.Tx, timeout time.Duration) error {
			s.callouts++
			return s.mark(ctx, tx, timeout)
		},
		Current: s.current,
	}
}

// unmark clears the claim's mark token after a step run that ended with
// err, an error other than a failed run, before any callout began: nothing
// was sent and the step's writes were rolled back, so the step may run again
// at once. After a callout the mark stays until it expires, since the
// outcome of the callout is unknown and a submit before the expiry would
// repeat it (spec "End the segment", screen step). A mark that is no longer
// the token is left alone.
func (s *session) unmark(ctx context.Context, tx pgx.Tx, token string, err error) error {
	if err == nil || s.callouts > 0 || token == "" {
		return nil
	}
	_, e := tx.Exec(ctx, `UPDATE sc_flow.interviews SET busy_token=NULL,busy_until=NULL WHERE tenant_id=$1 AND id=$2 AND user_id=$3 AND busy_token=$4`,
		s.c.Tenant, s.row.id, s.c.User, token)
	return e
}

// reopen reads the session's row again in the first segment of its step: it
// must still be running at the revision the claim saw and carry the claim's
// mark. It takes no row lock, since a callout can't follow one; the mark
// keeps other requests out, and every later write checks it.
func (s *session) reopen(ctx context.Context, rtx *records.Tx, tx pgx.Tx, c Caller) error {
	x, err := scanRow(tx.QueryRow(ctx, selectRow+`i.id=$3 AND i.status='running' AND i.revision=$4 AND i.busy_token=$5`,
		c.Tenant, c.User, s.row.id, s.row.revision, s.token))
	if errors.Is(err, ErrNotFound) {
		return ErrStepLost
	}
	if err != nil {
		return err
	}
	token, callouts := s.token, s.callouts
	*s = *newSession(ctx, rtx, tx, c, x)
	s.token, s.callouts = token, callouts
	return nil
}

// rebind points the session at the driver's last segment, for finish.
func (s *session) rebind(ctx context.Context, rtx *records.Tx, tx pgx.Tx) {
	s.ctx, s.tx = ctx, tx
	if rtx != nil {
		s.rtx = rtx
	}
}

// current checks, in a segment after a callout, that the run's own version
// still belongs to an active flow and compiles with catalog to the graph the
// step's first segment compiled. The errors wrap records.ErrCatalogChanged
// and hold no value and no flow content.
func (s *session) current(ctx context.Context, tx pgx.Tx, catalog *metadata.Snapshot) error {
	var content []byte
	var active bool
	err := tx.QueryRow(ctx, `SELECT v.content,d.active_version IS NOT NULL FROM sc_catalog.flow_versions v
 JOIN sc_catalog.flow_definitions d ON (d.tenant_id,d.id)=(v.tenant_id,v.definition_id) WHERE v.tenant_id=$1 AND v.id=$2`,
		s.c.Tenant, s.row.version).Scan(&content, &active)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !active) {
		return fmt.Errorf("screen flow run: its flow is no longer active: %w", records.ErrCatalogChanged)
	}
	if err != nil {
		return err
	}
	g, report := flow.Compile(catalog, content)
	if !report.Supported || g == nil || g.ProcessType != "Flow" || !g.Callouts || g.Fingerprint() != s.fingerprint {
		return fmt.Errorf("screen flow run: what its flow uses changed: %w", records.ErrCatalogChanged)
	}
	return nil
}
