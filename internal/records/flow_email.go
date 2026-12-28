package records

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
)

// FlowEmail carries evaluated inputs and the origin needed to identify the queued row.
type FlowEmail struct {
	Inputs  map[string]json.RawMessage
	Failure FlowFailure
}

// FlowEmailer lets record automation queue mail in its own transaction.
type FlowEmailer interface {
	// QueueFlowEmail checks, reserves, logs and queues one message in tx. user's
	// permission is checked; writer saves the log. A refusal is an *APIError.
	QueueFlowEmail(ctx context.Context, tx pgx.Tx, user, writer Principal, m FlowEmail, now time.Time) error
}
type flowEmailerKey struct{}

// WithFlowEmailer supplies the emailer inherited by the tenant transaction and its savepoints.
func WithFlowEmailer(ctx context.Context, e FlowEmailer) context.Context {
	return context.WithValue(ctx, flowEmailerKey{}, e)
}

func flowEmailerFrom(ctx context.Context) FlowEmailer {
	e, _ := ctx.Value(flowEmailerKey{}).(FlowEmailer)
	return e
}

func (tx *unitTx) boundEmailer() FlowEmailer { return tx.emailer }

// QueueEmail isolates each message so a handled refusal leaves no partial activity log.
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
	ctx = context.WithValue(ctx, withoutRulesKey{}, false)
	ctx = context.WithValue(ctx, systemWriteKey{}, false)
	if owners, _ := ctx.Value(batchOwnersKey{}).([]int); len(owners) == 1 {
		prior := a.unit.row
		defer func() { a.unit.row = prior }()
		MarkRow(ctx, owners[0])
	}
	ctx = context.WithValue(ctx, batchOwnersKey{}, []int(nil))
	checks := a.unit.postCommitChecks
	restoreCredit := emailRollbackCredit(tx)
	sp, err := tx.Begin(ctx)
	if err != nil {
		return err
	}
	// Inside the savepoint, so a refusal that rolls it back restores the flag.
	a.unit.markWritten()
	if err = tx.boundEmailer().QueueFlowEmail(ctx, sp, a.principal, writer, m, now); err != nil {
		// A rollback that failed may leave the outbox row, so keep the charge.
		if rb := sp.Rollback(context.WithoutCancel(ctx)); rb != nil {
			return rb
		}
		restoreCredit()
		a.unit.postCommitChecks = checks
		return err
	}
	return sp.Commit(ctx)
}
