package records

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// FlowFailure describes one failed flow interview.
type FlowFailure struct {
	DefinitionID, VersionID, FlowName                                           string
	Version                                                                     int
	Element, ElementKind, Code, Message, Source, RecordID, RunAs, InterviewGUID string
	At                                                                          time.Time
}

// EmailReservation records allowance charged during a flow transaction.
type EmailReservation struct {
	OutboxID string
	Count    int
	At       time.Time
}

type rowFailure struct {
	row     int
	failure FlowFailure
}

// Outcomes collects failures and reservations across transaction rollbacks.
// Like the transaction itself, it is used by one goroutine at a time.
type Outcomes struct {
	failures     []rowFailure
	reservations []EmailReservation
}

type outcomesKey struct{}

// WithOutcomes supplies the sink for the next WithTenantTx call.
func WithOutcomes(ctx context.Context, o *Outcomes) context.Context {
	return context.WithValue(ctx, outcomesKey{}, o)
}

func outcomes(ctx context.Context) *Outcomes {
	o, _ := ctx.Value(outcomesKey{}).(*Outcomes)
	return o
}

func (tx *unitTx) boundOutcomes() (*Outcomes, *saveContext) { return tx.sink, tx.u }

func transactionOutcomes(db database) (*Outcomes, *saveContext) {
	if tx, ok := db.(interface {
		boundOutcomes() (*Outcomes, *saveContext)
	}); ok {
		return tx.boundOutcomes()
	}
	return nil, nil
}

// AddFlowFailure records a failure on the current automation row.
func (a *Automation) AddFlowFailure(f FlowFailure) { addFailure(a.db, a.unit, a.principal.User, f) }

// AddFlowFailure records a failure on the bound transaction.
func (t *Tx) AddFlowFailure(f FlowFailure) { addFailure(t.db, nil, t.principal.User, f) }

func addFailure(db database, u *saveContext, user string, f FlowFailure) {
	if o, bound := transactionOutcomes(db); o != nil {
		if u == nil {
			u = bound
		}
		if f.RunAs == "" {
			f.RunAs = user
		}
		o.failures = append(o.failures, rowFailure{u.row, f})
	}
}

// AddEmailReservation retains a charge even if the attempt rolls back.
func AddEmailReservation(tx pgx.Tx, r EmailReservation) {
	if o, _ := transactionOutcomes(tx); o != nil {
		o.reservations = append(o.reservations, r)
	}
}

// Failures returns the failures retained after replay.
func (o *Outcomes) Failures() []FlowFailure {
	result := make([]FlowFailure, len(o.failures))
	for i, f := range o.failures {
		result[i] = f.failure
	}
	return result
}

// Reservations returns the charges from all attempts.
func (o *Outcomes) Reservations() []EmailReservation {
	return slices.Clone(o.reservations)
}

func (o *Outcomes) reparent(mark, row int) {
	for i := mark; i < len(o.failures); i++ {
		o.failures[i].row = row
	}
}

func (o *Outcomes) beforeReplay(mark int, failed map[int]error) {
	kept := slices.DeleteFunc(o.failures[mark:], func(f rowFailure) bool {
		_, ok := failed[f.row]
		return !ok
	})
	o.failures = o.failures[:mark+len(kept)]
}
