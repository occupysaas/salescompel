// Package gate is the only way to the mail transport. It checks the
// organization's email access level for every message (Plan 80, D80-01 to
// D80-04).
package gate

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/mail"
)

// Class says who caused a message. The zero value is refused.
type Class int

const (
	// User is mail that a user or a flow action sends.
	User Class = iota + 1
	// System is mail that SalesCompel itself sends, such as flow error emails.
	System
)

// ErrBlocked means that the access level doesn't allow the message. Its text
// is safe to log and to store.
var ErrBlocked = errors.New("blocked by the email access level")

// TestOnlyGateSends checks that production callers go through the gate.
// errUsed only catches accidental reuse of the same permit.
var errUsed = errors.New("email permit already used")

// Gate hands messages to a transport.
type Gate struct{ sender mail.Sender }

// New wraps s. A nil s is a transport that is off.
func New(s mail.Sender) *Gate {
	if s == nil {
		s = mail.Disabled{}
	}
	return &Gate{sender: s}
}

// Enabled reports whether the transport is on.
func (g *Gate) Enabled() bool { return g.sender.Enabled() }

// allowed is D80-03's table. Everything it doesn't name is refused.
func allowed(level string, c Class) bool {
	switch c {
	case User:
		return level == "all"
	case System:
		return level == "all" || level == "system"
	}
	return false
}

// Check reads the tenant's access level in tx, which must be scoped to
// tenant, and returns ErrBlocked when it doesn't allow c. A tenant without
// settings may send nothing, and neither may a cutover rehearsal's tenant. Any other error says that the level could not be
// read.
func Check(ctx context.Context, tx pgx.Tx, tenant string, c Class) error {
	var level string
	err := tx.QueryRow(ctx, `SELECT s.access_level FROM sc_flow.email_settings s
		JOIN public.tenants t ON t.id=s.tenant_id WHERE s.tenant_id=$1 AND NOT t.rehearsal`, tenant).Scan(&level)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrBlocked
	}
	if err != nil {
		return err
	}
	if !allowed(level, c) {
		return ErrBlocked
	}
	return nil
}

// Permit allows the delivery of one message.
type Permit struct {
	sender mail.Sender
	used   atomic.Bool
}

// Authorize is Check, right before a delivery.
func (g *Gate) Authorize(ctx context.Context, tx pgx.Tx, tenant string, c Class) (*Permit, error) {
	if err := Check(ctx, tx, tenant, c); err != nil {
		return nil, err
	}
	return &Permit{sender: g.sender}, nil
}

// Deliver hands m to the transport. A permit is good for one call, whatever
// its result.
func (p *Permit) Deliver(ctx context.Context, m mail.Message) error {
	if p.used.Swap(true) {
		return errUsed
	}
	return p.sender.Send(ctx, m)
}
