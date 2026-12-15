package metadeploy

import (
	"context"
	"time"

	"salescompel/internal/rollup"
)

// RunOnce runs one unit of work: a deploy or retrieve job of any tenant, or
// one batch of a roll-up recalculation job. After a turn that ran a deploy
// job, the next turn runs a roll-up batch first if one is open; otherwise
// deploy jobs come first. So neither kind of work can hold up the other.
func (e *Engine) RunOnce(ctx context.Context) (bool, error) {
	if e.rollupTurn {
		e.rollupTurn = false
		if ran, err := e.runRollupTurn(ctx); ran || err != nil {
			return ran, err
		}
	}
	ran, err := e.RunOnceDeploy(ctx)
	if ran {
		e.rollupTurn = true
		return true, err
	}
	if err != nil {
		return false, err
	}
	return e.runRollupTurn(ctx)
}

// runRollupTurn runs one roll-up batch of the first tenant after the one
// that ran last, so one tenant cannot starve the others.
func (e *Engine) runRollupTurn(ctx context.Context) (bool, error) {
	tenant, ran, err := rollup.RunNext(ctx, e.Pool, e.lastRollup)
	if tenant != "" {
		e.lastRollup = tenant
	}
	return ran, err
}

// startRollups prepares the roll-up jobs when the worker starts: a job left
// Running by a worker that stopped resumes from its saved position, and Done
// jobs older than 30 days are deleted.
func (e *Engine) startRollups(ctx context.Context) error {
	if err := rollup.ResetRunning(ctx, e.Pool); err != nil {
		return err
	}
	return e.cleanRollups(ctx)
}

// cleanRollups deletes the Done roll-up jobs older than 30 days, beside the
// 30-day cleanup of metadata jobs.
func (e *Engine) cleanRollups(ctx context.Context) error {
	return rollup.CleanDone(ctx, e.Pool, e.cutoff())
}

// cutoff is the moment before which finished work is deleted.
func (e *Engine) cutoff() time.Time {
	return e.now().AddDate(0, 0, -30)
}
