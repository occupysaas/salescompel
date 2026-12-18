package records

import (
	"context"
	"slices"
	"time"
)

// FlowFailure describes one failed flow interview.
type FlowFailure struct {
	DefinitionID, VersionID, FlowName                                           string
	Version                                                                     int
	Element, ElementKind, Code, Message, Source, RecordID, RunAs, InterviewGUID string
	At                                                                          time.Time
}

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
type Outcomes struct {
	failures     []rowFailure
	reservations []EmailReservation
}

type outcomesKey struct{}

func WithOutcomes(ctx context.Context, o *Outcomes) context.Context {
	return context.WithValue(ctx, outcomesKey{}, o)
}

func outcomes(ctx context.Context) *Outcomes {
	o, _ := ctx.Value(outcomesKey{}).(*Outcomes)
	return o
}

func AddFlowFailure(ctx context.Context, f FlowFailure) {
	if o := outcomes(ctx); o != nil {
		row := 0
		if u := unit(ctx); u != nil {
			row = u.row
		}
		o.failures = append(o.failures, rowFailure{row, f})
	}
}

func AddEmailReservation(ctx context.Context, r EmailReservation) {
	if o := outcomes(ctx); o != nil {
		o.reservations = append(o.reservations, r)
	}
}

func (o *Outcomes) Failures() []FlowFailure {
	result := make([]FlowFailure, len(o.failures))
	for i, f := range o.failures {
		result[i] = f.failure
	}
	return result
}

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
