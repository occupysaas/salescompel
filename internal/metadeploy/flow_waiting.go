package metadeploy

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/contract"
	"salescompel/internal/flow"
)

// waitingFor counts the waiting actions of version n, or of all when n is 0.
func (st *flowState) waitingFor(n int) int {
	if n != 0 {
		return st.waiting[n]
	}
	total := 0
	for _, count := range st.waiting {
		total += count
	}
	return total
}

// waitingProblem refuses to have version n of a process, or all of it when n
// is 0, "deleted" or "replaced".
func waitingProblem(name string, n, count int, verb string) string {
	what, actions := "Flow "+name, "1 scheduled action that hasn't run"
	if n != 0 {
		what = fmt.Sprintf("Version %d of flow %s", n, name)
	}
	if count != 1 {
		actions = fmt.Sprintf("%d scheduled actions that haven't run", count)
	}
	return fmt.Sprintf("%s has %s and can't be %s.", what, actions, verb)
}

// waitingRefusal gives flow.ErrWaiting of the apply step the message that
// validation would have given, had the action been queued by then.
func waitingRefusal(ctx context.Context, tx pgx.Tx, name string, n int, verb string, err error) error {
	if !errors.Is(err, flow.ErrWaiting) {
		return err
	}
	count, err := flow.Waiting(ctx, tx, name, n)
	if err != nil {
		return err
	}
	return &contract.APIError{Status: 409, Code: "CONFLICT", Message: waitingProblem(name, n, count, verb)}
}
