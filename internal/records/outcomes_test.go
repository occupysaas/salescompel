package records

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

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
	if err != refused || tx.rollbacks != 1 || !slices.Equal(o.Failures(), []FlowFailure{f}) || len(o.Reservations()) != 0 || o.EmailCredits()[r.At] != 2 {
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
	if err != nil || !slices.Equal(o.Failures(), []FlowFailure{{Message: "rejected"}, {Message: "replayed"}}) || len(o.Reservations()) != 1 || o.EmailCredits()[time.Time{}] != 1 {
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

func TestFlowEmailNestedReplayCredit(t *testing.T) {
	day := time.Date(2026, 12, 18, 23, 59, 0, 0, time.UTC)
	tx := &unitTx{Tx: new(retryTestTx), u: unit(BeginUnit(t.Context())), sink: new(Outcomes)}
	_, err := RetryChunk(t.Context(), tx, 2, func(ctx context.Context, outer pgx.Tx, failed map[int]error) error {
		if failed[1] == nil {
			_, err := RetryChunk(ctx, outer, 1, func(_ context.Context, inner pgx.Tx, _ map[int]error) error {
				AddEmailReservation(inner, EmailReservation{At: day, Count: 3})
				return rejectOutcomesRow(0)
			})
			if err != nil {
				return err
			}
			if TakeEmailCredit(outer, day.Add(time.Minute), 3) != 0 || TakeEmailCredit(outer, day, 2) != 2 {
				t.Fatal("inner rollback credit")
			}
			AddEmailReservation(outer, EmailReservation{At: day, Count: 2})
			return rejectOutcomesRow(1)
		}
		if TakeEmailCredit(outer, day, 7) != 3 || TakeEmailCredit(outer, day, 1) != 0 {
			t.Fatal("outer rollback credit")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

type emailRollbackTestTx struct {
	retryTestTx
	rollbackErr error
}

func (tx *emailRollbackTestTx) Begin(context.Context) (pgx.Tx, error) { return tx, nil }

func (tx *emailRollbackTestTx) Rollback(ctx context.Context) error {
	tx.rollbacks++
	if err := ctx.Err(); err != nil {
		return err
	}
	return tx.rollbackErr
}

type refusingTestEmailer struct {
	cancel  context.CancelFunc
	refusal *APIError
}

func (e refusingTestEmailer) QueueFlowEmail(ctx context.Context, sp pgx.Tx, _, _ Principal, _ FlowEmail, now time.Time) error {
	AddEmailReservation(sp, EmailReservation{At: now, Count: 1})
	u := unit(ctx)
	u.postCommitChecks = append(u.postCommitChecks, func() error { return nil })
	e.cancel()
	return e.refusal
}

func TestFlowEmailRefusalRollback(t *testing.T) {
	refused := &APIError{Status: 400, Message: "refused"}
	rollbackErr := errors.New("rollback failed")
	for _, tc := range []struct {
		name                 string
		rollbackErr, wantErr error
		credit, remaining    int
	}{
		{"failed rollback", rollbackErr, rollbackErr, 0, 1},
		{"successful rollback", nil, refused, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(BeginUnit(t.Context()))
			defer cancel()
			fake := &emailRollbackTestTx{rollbackErr: tc.rollbackErr}
			tx := &unitTx{Tx: fake, sink: new(Outcomes), u: unit(ctx), emailer: refusingTestEmailer{cancel, refused}}
			a := Automation{db: tx, unit: tx.u}
			day := time.Time{}
			err := a.QueueEmail(ctx, ModeUser, FlowEmail{}, day)
			if err != tc.wantErr || fake.rollbacks != 1 || tx.sink.EmailCredits()[day] != tc.credit || len(tx.sink.Reservations()) != tc.remaining || len(tx.u.postCommitChecks) != tc.remaining {
				t.Fatalf("error=%v rollbacks=%d credits=%v reservations=%v checks=%d", err, fake.rollbacks, tx.sink.EmailCredits(), tx.sink.Reservations(), len(tx.u.postCommitChecks))
			}
		})
	}
}
