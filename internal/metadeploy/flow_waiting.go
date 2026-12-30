package metadeploy

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/contract"
	"salescompel/internal/flow"
)

// inUse refuses to have version n of a flow, or all of it when n is 0,
// "deleted" or "replaced" while scheduled actions or saved screen flow runs
// need it. It is "" when nothing does.
func (st *flowState) inUse(name string, n int, verb string) string {
	if count := countFor(st.waiting, n); count > 0 {
		return usedProblem(name, n, count, "scheduled action that hasn't run", "scheduled actions that haven't run", verb)
	}
	if count := countFor(st.runs, n); count > 0 {
		return usedProblem(name, n, count, "screen flow run that hasn't finished", "screen flow runs that haven't finished", verb)
	}
	return ""
}

// countFor is the count of version n, or of all when n is 0.
func countFor(counts map[int]int, n int) int {
	if n != 0 {
		return counts[n]
	}
	total := 0
	for _, count := range counts {
		total += count
	}
	return total
}

func usedProblem(name string, n, count int, one, many, verb string) string {
	what, users := "Flow "+name, "1 "+one
	if n != 0 {
		what = fmt.Sprintf("Version %d of flow %s", n, name)
	}
	if count != 1 {
		users = fmt.Sprintf("%d %s", count, many)
	}
	return fmt.Sprintf("%s has %s and can't be %s.", what, users, verb)
}

// usedRefusal gives flow.ErrWaiting and flow.ErrSavedRuns of the apply step
// the message that validation would have given, had the action been queued or
// the run been started by then.
func usedRefusal(ctx context.Context, tx pgx.Tx, name string, n int, verb string, err error) error {
	var st flowState
	var e error
	switch {
	case errors.Is(err, flow.ErrWaiting):
		st.waiting, e = flow.WaitingVersions(ctx, tx, name)
	case errors.Is(err, flow.ErrSavedRuns):
		st.runs, e = flow.SavedRunVersions(ctx, tx, name)
	default:
		return err
	}
	if e != nil {
		return e
	}
	return &contract.APIError{Status: 409, Code: "CONFLICT", Message: st.inUse(name, n, verb)}
}
