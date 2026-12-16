package records

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"testing"
)

type retryTestTx struct {
	pgx.Tx
	commits, rollbacks int
}

func (t *retryTestTx) Begin(context.Context) (pgx.Tx, error) { return t, nil }
func (t *retryTestTx) Commit(context.Context) error          { t.commits++; return nil }
func (t *retryTestTx) Rollback(context.Context) error        { t.rollbacks++; return nil }
func TestRetryChunk(t *testing.T) {
	tx := new(retryTestTx)
	refused := errors.New("refused")
	attempts := 0
	failed, err := RetryChunk(BeginUnit(t.Context()), tx, 3, func(ctx context.Context, tx pgx.Tx, skip map[int]error) error {
		attempts++
		if attempts == 1 {
			return &ChunkError{Failures: []MasterFailure{{Rows: []int{1}, Err: refused}}}
		}
		if skip[1] != refused {
			t.Fatal(skip)
		}
		return nil
	})
	if err != nil || failed[1] != refused || attempts != 2 || tx.commits != 1 || tx.rollbacks != 1 {
		t.Fatal(failed, err, attempts, tx)
	}
}

func TestRetryChunkStopsAfterThreeAttempts(t *testing.T) {
	tx := new(retryTestTx)
	errs := []error{errors.New("first"), errors.New("second"), errors.New("third")}
	attempts := 0
	failed, err := RetryChunk(t.Context(), tx, 4, func(_ context.Context, _ pgx.Tx, skip map[int]error) error {
		attempts++
		return &ChunkError{Failures: []MasterFailure{{Rows: []int{len(skip)}, Err: errs[len(skip)]}}}
	})
	if err != nil || attempts != 3 || tx.rollbacks != 3 || tx.commits != 0 || len(failed) != 4 {
		t.Fatal(failed, err, attempts, tx)
	}
	// Each attributed row keeps its master's error; the remaining row takes
	// the first failure of the last attempt.
	for i, want := range []error{errs[0], errs[1], errs[2], errs[2]} {
		if failed[i] != want {
			t.Fatal(i, failed)
		}
	}
}

func TestRetryChunkWithoutProgressFailsRemainingRows(t *testing.T) {
	tx := new(retryTestTx)
	refused, other := errors.New("refused"), errors.New("other")
	attempts := 0
	failed, err := RetryChunk(t.Context(), tx, 3, func(context.Context, pgx.Tx, map[int]error) error {
		attempts++
		return &ChunkError{Failures: []MasterFailure{{Rows: []int{1}, Err: refused}, {Err: other}}}
	})
	if err != nil || attempts != 2 || tx.rollbacks != 2 || tx.commits != 0 || len(failed) != 3 {
		t.Fatal(failed, err, attempts, tx)
	}
	for i := range 3 {
		if failed[i] != refused {
			t.Fatal(failed)
		}
	}
}

func TestRetryChunkLimit(t *testing.T) {
	tx := new(retryTestTx)
	limit := &LimitError{Message: "Too many SOQL queries: 101"}
	failed, err := RetryChunk(t.Context(), tx, 3, func(context.Context, pgx.Tx, map[int]error) error { return limit })
	if err != nil || tx.rollbacks != 1 || tx.commits != 0 || len(failed) != 3 {
		t.Fatal(failed, err, tx)
	}
	for i := range 3 {
		if failed[i] != limit {
			t.Fatal(failed)
		}
	}
}
