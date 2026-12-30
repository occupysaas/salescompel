package records

import "context"

// The written flag (Plan 105, "Running an action" 1) tells whether the save
// unit has work that is not committed yet: a record insert, update or delete,
// a queued email and its outbox row, a queued outbound message, or a queued
// master save. A callout may not follow uncommitted work in the same
// transaction, so a callout is refused while the flag is set. Reads never set it, resetChunk keeps it, and only a
// rollback to a savepoint taken before the write restores the earlier value
// (unitSavepoint.Rollback).

// markWritten sets the flag. A nil unit has nothing to mark.
func (u *saveContext) markWritten() {
	if u != nil {
		u.written = true
	}
}

// markWrittenOn marks the unit that ctx carries or, failing that, the unit
// bound to db.
func markWrittenOn(ctx context.Context, db database) {
	unit(transactionContext(ctx, db)).markWritten()
}

// wrote marks the automation's unit, and the unit that ctx or its database
// carries, before a write to the flow's queues.
func (a *Automation) wrote(ctx context.Context) {
	a.unit.markWritten()
	markWrittenOn(ctx, a.db)
}

// Written reports whether the automation's unit has written anything that is
// not committed yet. It is false without a unit.
func (a *Automation) Written() bool {
	return a != nil && a.unit != nil && a.unit.written
}
