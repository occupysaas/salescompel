package platform

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"

	"salescompel/internal/callout"
	"salescompel/internal/records"
)

// SetCalloutClient gives the store a callout runtime that sends through c
// and loads credentials through the store (Plan 105 "Wiring"). A nil c
// leaves the store without one: a flow's callout then fails with
// records.ErrCalloutsOff. Call it before the store serves; it is not safe
// for concurrent use.
func (s *Store) SetCalloutClient(c *callout.Client) {
	if c == nil {
		s.callouts = nil
		return
	}
	s.callouts = &callout.Runtime{Client: c, Source: calloutSource{s: s}}
}

// withCallouts adds the store's callout runtime to ctx for the records
// layer, or returns ctx as it is when the store has none.
func (s *Store) withCallouts(ctx context.Context) context.Context {
	if s.callouts == nil {
		return ctx
	}
	return records.WithCallouts(ctx, s.callouts)
}

var (
	// errSameLogins refuses an identity pool that uses the records login.
	errSameLogins = errors.New("record and identity logins must differ")
	// errLoginsUnread refuses an identity pool when either login can't be
	// read, so the two can't be compared. The database error is not passed on.
	errLoginsUnread = errors.New("record and identity logins could not be compared")
)

// openIdentity opens the identity pool at identityURL, raised to at least
// minConns connections, and refuses it when its login is the one of the
// records pool. On an error it closes the identity pool; the records pool
// stays open for the caller to close.
func openIdentity(ctx context.Context, recordsPool *pgxpool.Pool, identityURL string, minConns int32) (*pgxpool.Pool, error) {
	a, err := checkedPoolSized(ctx, identityURL, "salescompel_identity", minConns)
	if err != nil {
		return nil, err
	}
	var ru, au string
	if recordsPool.QueryRow(ctx, "SELECT session_user").Scan(&ru) != nil || a.QueryRow(ctx, "SELECT session_user").Scan(&au) != nil {
		a.Close()
		return nil, errLoginsUnread
	}
	if ru == au {
		a.Close()
		return nil, errSameLogins
	}
	return a, nil
}
