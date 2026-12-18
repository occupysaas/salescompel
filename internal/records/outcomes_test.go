package records

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/policy"
)

func TestOutcomesSurviveRollback(t *testing.T) {
	o := new(Outcomes)
	ctx := BeginUnit(t.Context())
	tx := new(retryTestTx)
	refused := errors.New("rolled back")
	f := FlowFailure{Message: "failed"}
	r := EmailReservation{OutboxID: "mail", Count: 2}
	_, err := RetryChunk(ctx, &unitTx{Tx: tx, u: unit(ctx), sink: o}, 1, func(ctx context.Context, tx pgx.Tx, _ map[int]error) error {
		(&Tx{db: tx}).AddFlowFailure(f)
		AddEmailReservation(tx, r)
		return refused
	})
	if err != refused || tx.rollbacks != 1 || !slices.Equal(o.Failures(), []FlowFailure{f}) || !slices.Equal(o.Reservations(), []EmailReservation{r}) {
		t.Fatal(err, o)
	}
}

func TestOutcomesWithoutSink(t *testing.T) {
	new(Tx).AddFlowFailure(FlowFailure{})
	AddEmailReservation(nil, EmailReservation{})
}

func TestRetryChunkDropsReplayedFailures(t *testing.T) {
	o := new(Outcomes)
	_, err := RetryChunk(t.Context(), &unitTx{Tx: new(retryTestTx), u: unit(BeginUnit(t.Context())), sink: o}, 2, func(ctx context.Context, tx pgx.Tx, failed map[int]error) error {
		MarkRow(ctx, 0)
		AddEmailReservation(tx, EmailReservation{Count: 1})
		if failed[1] == nil {
			(&Tx{db: tx}).AddFlowFailure(FlowFailure{Message: "discard"})
			MarkRow(ctx, 1)
			(&Tx{db: tx}).AddFlowFailure(FlowFailure{Message: "rejected"})
			return rejectOutcomesRow(1)
		}
		(&Tx{db: tx}).AddFlowFailure(FlowFailure{Message: "replayed"})
		return nil
	})
	if err != nil || !slices.Equal(o.Failures(), []FlowFailure{{Message: "rejected"}, {Message: "replayed"}}) || len(o.Reservations()) != 2 {
		t.Fatal(err, o)
	}
}

func TestNestedOutcomesTakeOuterRow(t *testing.T) {
	o := new(Outcomes)
	_, err := RetryChunk(t.Context(), &unitTx{Tx: new(retryTestTx), u: unit(BeginUnit(t.Context())), sink: o}, 2, func(ctx context.Context, tx pgx.Tx, failed map[int]error) error {
		MarkRow(ctx, 0)
		_, err := RetryChunk(ctx, tx, 2, func(ctx context.Context, tx pgx.Tx, _ map[int]error) error {
			MarkRow(ctx, 1)
			(&Tx{db: tx}).AddFlowFailure(FlowFailure{Message: "nested"})
			return nil
		})
		if err != nil {
			return err
		}
		if unit(ctx).row != 0 {
			t.Fatal("lost caller row")
		}
		if failed[1] == nil {
			return rejectOutcomesRow(1)
		}
		return nil
	})
	if err != nil || len(o.Failures()) != 1 {
		t.Fatal(err, o)
	}
}

func rejectOutcomesRow(row int) error {
	return &ChunkError{Failures: []MasterFailure{{Rows: []int{row}, Err: errors.New("rejected")}}}
}

func TestOutcomesBoundToTransaction(t *testing.T) {
	ctx := t.Context()
	o := new(Outcomes)
	p, err := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	ex, err := policy.ForAPI(policy.Principal{Tenant: "bound", Role: "admin"}, "65.0")
	if err != nil {
		t.Fatal(err)
	}
	err = WithTenantTx(WithOutcomes(ctx, o), p, ex, func(tx pgx.Tx) error {
		sp, err := tx.Begin(ctx)
		if err != nil {
			return err
		}
		_, err = RetryChunk(ctx, sp, 1, func(_ context.Context, attempt pgx.Tx, _ map[int]error) error {
			(&Automation{db: attempt}).AddFlowFailure(FlowFailure{Message: "captured"})
			AddEmailReservation(attempt, EmailReservation{Count: 1})
			return nil
		})
		if err != nil {
			return err
		}
		return sp.Rollback(ctx)
	})
	if err != nil || len(o.Failures()) != 1 || len(o.Reservations()) != 1 {
		t.Fatal(err, o)
	}
}
