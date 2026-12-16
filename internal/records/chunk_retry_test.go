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
	_, err := RetryChunk(t.Context(), tx, 4, func(_ context.Context, _ pgx.Tx, skip map[int]error) error {
		return &ChunkError{Failures: []MasterFailure{{Rows: []int{len(skip)}, Err: errors.New("refused")}}}
	})
	var chunk *ChunkError
	if !errors.As(err, &chunk) || tx.rollbacks != 3 || tx.commits != 0 {
		t.Fatal(err, tx)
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
