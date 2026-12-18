package records

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
)

type FlowEmail struct {
	Inputs  map[string]json.RawMessage
	Failure FlowFailure
}
type FlowEmailer interface {
	QueueFlowEmail(context.Context, pgx.Tx, Principal, Principal, FlowEmail, time.Time) error
}
type flowEmailerKey struct{}

func WithFlowEmailer(ctx context.Context, e FlowEmailer) context.Context {
	return context.WithValue(ctx, flowEmailerKey{}, e)
}

func flowEmailerFrom(ctx context.Context) FlowEmailer {
	e, _ := ctx.Value(flowEmailerKey{}).(FlowEmailer)
	return e
}

func (tx *unitTx) boundEmailer() FlowEmailer { return tx.emailer }
func (a *Automation) QueueEmail(ctx context.Context, mode SaveMode, m FlowEmail, now time.Time) error {
	leave, err := a.unit.enter()
	if err != nil {
		return err
	}
	defer leave()
	tx, ok := a.db.(interface {
		pgx.Tx
		boundEmailer() FlowEmailer
	})
	if !ok || tx.boundEmailer() == nil {
		return &APIError{Status: 400, Code: "UNKNOWN_EXCEPTION", Message: "Email sending is not turned on for this SalesCompel deployment."}
	}
	writer, err := a.caller(mode)
	if err != nil {
		return err
	}
	ctx = context.WithValue(ctx, saveContextKey{}, a.unit)
	ctx = context.WithValue(ctx, automationCallerKey{}, a.principal)
	if owners, _ := ctx.Value(batchOwnersKey{}).([]int); len(owners) == 1 {
		prior := a.unit.row
		defer func() { a.unit.row = prior }()
		MarkRow(ctx, owners[0])
	}
	ctx = context.WithValue(ctx, batchOwnersKey{}, []int(nil))
	checks := a.unit.postCommitChecks
	err = pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error {
		return tx.boundEmailer().QueueFlowEmail(ctx, sp, a.principal, writer, m, now)
	})
	if err != nil {
		a.unit.postCommitChecks = checks
	}
	return err
}
