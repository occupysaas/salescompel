package records

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// QueueOutbound queues the outbound message of object named name, in any case,
// for one record that the save has written. A message whose switch is off
// queues nothing. One that is missing or can't be sent, and a record of another
// object, are an *APIError. The flow's mode doesn't matter: the queue holds
// only the record's id, and the worker reads the record as the message's own
// user (D98-02).
func (a *Automation) QueueOutbound(ctx context.Context, object, record, name string, now time.Time) error {
	leave, err := a.unit.enter()
	if err != nil {
		return err
	}
	defer leave()
	refused := &APIError{Status: 400, Code: "UNKNOWN_EXCEPTION", Message: "The outbound message " + object + "." + name + " doesn't exist or can't be sent."}
	o, err := a.principal.Catalog.Object(object)
	if err != nil || o.Prefix == "" || !strings.HasPrefix(record, o.Prefix) {
		return refused
	}
	tx, ok := a.db.(pgx.Tx)
	if !ok {
		return errors.New("an outbound message requires a record transaction")
	}
	ctx = context.WithValue(ctx, saveContextKey{}, a.unit)
	set, _, err := workflowSet(ctx, tx, a.principal, o)
	if err != nil {
		return err
	}
	stored := ""
	for n := range set.Messages {
		if strings.EqualFold(n, name) {
			stored = n
		}
	}
	if stored == "" || !canSend(a.principal, o, set, stored) {
		return refused
	}
	// The same guard as in batch: a rollback of this savepoint restores the
	// written flag also on a plain transaction.
	if _, ok := tx.(interface{ saveUnit() *saveContext }); !ok {
		sink, _ := transactionOutcomes(tx)
		tx = &unitTx{Tx: tx, sink: sink, u: a.unit}
	}
	sp, err := tx.Begin(ctx)
	if err != nil {
		return err
	}
	if err = queueOutbound(ctx, sp, a.principal.Tenant, o.Name, record, []string{stored}, now); err != nil {
		if rb := sp.Rollback(context.WithoutCancel(ctx)); rb != nil {
			return rb
		}
		return err
	}
	return sp.Commit(ctx)
}
