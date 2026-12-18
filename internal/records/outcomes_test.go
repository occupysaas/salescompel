package records

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestOutcomesSurviveRollback(t *testing.T) {
	o := new(Outcomes)
	ctx := WithOutcomes(t.Context(), o)
	tx := new(retryTestTx)
	refused := errors.New("rolled back")
	f := FlowFailure{Message: "failed"}
	r := EmailReservation{OutboxID: "mail", Count: 2}
	_, err := RetryChunk(ctx, tx, 1, func(ctx context.Context, _ pgx.Tx, _ map[int]error) error {
		AddFlowFailure(ctx, f)
		AddEmailReservation(ctx, r)
		return refused
	})
	if err != refused || tx.rollbacks != 1 || !slices.Equal(o.Failures(), []FlowFailure{f}) || !slices.Equal(o.Reservations(), []EmailReservation{r}) {
		t.Fatal(err, o)
	}
}

func TestOutcomesWithoutSink(t *testing.T) {
	AddFlowFailure(t.Context(), FlowFailure{})
	AddEmailReservation(t.Context(), EmailReservation{})
}

func TestRetryChunkDropsReplayedFailures(t *testing.T) {
	o := new(Outcomes)
	_, err := RetryChunk(WithOutcomes(t.Context(), o), new(retryTestTx), 2, func(ctx context.Context, _ pgx.Tx, failed map[int]error) error {
		MarkRow(ctx, 0)
		AddEmailReservation(ctx, EmailReservation{Count: 1})
		if failed[1] == nil {
			AddFlowFailure(ctx, FlowFailure{Message: "discard"})
			MarkRow(ctx, 1)
			AddFlowFailure(ctx, FlowFailure{Message: "rejected"})
			return rejectOutcomesRow(1)
		}
		AddFlowFailure(ctx, FlowFailure{Message: "replayed"})
		return nil
	})
	if err != nil || !slices.Equal(o.Failures(), []FlowFailure{{Message: "rejected"}, {Message: "replayed"}}) || len(o.Reservations()) != 2 {
		t.Fatal(err, o)
	}
}

func TestNestedOutcomesTakeOuterRow(t *testing.T) {
	o := new(Outcomes)
	_, err := RetryChunk(WithOutcomes(t.Context(), o), new(retryTestTx), 2, func(ctx context.Context, tx pgx.Tx, failed map[int]error) error {
		MarkRow(ctx, 0)
		_, err := RetryChunk(ctx, tx, 2, func(ctx context.Context, _ pgx.Tx, _ map[int]error) error {
			MarkRow(ctx, 1)
			AddFlowFailure(ctx, FlowFailure{Message: "nested"})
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
