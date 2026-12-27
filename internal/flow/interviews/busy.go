package interviews

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// A step of a callout graph commits before each callout, so the row lock
// can't keep a second submit of the same step out while it calls out (Plan
// 105, "End the segment", screen step; D105-17). The row is marked busy
// instead: a random token and an expiry, the callout's deadline plus
// busyMargin. A request that finds an unexpired mark is refused and changes
// nothing. One that finds an expired mark, after a crash or a cancelled
// request, clears it and goes on from the saved state.

var (
	// ErrBusy refuses a request while a step of the run is in progress;
	// nothing changed.
	ErrBusy = errors.New("step in progress")
	// ErrStepLost ends a step whose busy mark was cleared and taken over by
	// another request; the step's changes were rolled back.
	ErrStepLost = errors.New("the step was taken over by another request")
	// ErrCallouts refuses a step of a callout graph on the plain path: it
	// runs through StartCallouts or NextCallouts.
	ErrCallouts = errors.New("the step belongs to a flow that calls out")
)

// busyMargin is how long a mark outlasts the deadline of its callout. A
// step's own work, outside its callouts, keeps the request's 15 s bound
// (platform's calloutContext), so a step ends before its last mark expires.
const busyMargin = 60 * time.Second

// clock is the wall clock of a busy mark.
func (c Caller) clock() time.Time {
	if c.Clock != nil {
		return c.Clock()
	}
	return time.Now()
}

// busy checks the mark of x, a row the caller has locked FOR UPDATE: an
// unexpired one by the request's clock refuses the request (ErrBusy), and an
// expired one is cleared so that the step goes on from the saved state.
func busy(ctx context.Context, tx pgx.Tx, c Caller, x *row) error {
	if x.busyToken == "" && x.busyUntil == nil {
		return nil
	}
	if x.busyUntil != nil && x.busyUntil.After(c.Now) {
		return ErrBusy
	}
	if _, err := tx.Exec(ctx, `UPDATE sc_flow.interviews SET busy_token=NULL,busy_until=NULL WHERE tenant_id=$1 AND id=$2 AND user_id=$3`,
		c.Tenant, x.id, c.User); err != nil {
		return err
	}
	x.busyToken, x.busyUntil = "", nil
	return nil
}

// mark marks the session's row busy until a callout of timeout and the
// margin are over, on tx. The first mark of a session makes its token; each
// later one renews it. A row at another revision or with another mark is
// not marked (ErrStepLost).
func (s *session) mark(ctx context.Context, tx pgx.Tx, timeout time.Duration) error {
	token := s.token
	if token == "" {
		b := make([]byte, 16)
		if _, err := rand.Read(b); err != nil {
			return err
		}
		token = hex.EncodeToString(b)
	}
	until := s.c.clock().Add(timeout + busyMargin)
	tag, err := tx.Exec(ctx, `UPDATE sc_flow.interviews SET busy_token=$5,busy_until=$6
 WHERE tenant_id=$1 AND id=$2 AND user_id=$3 AND revision=$4 AND (busy_token IS NULL OR busy_token=$5)`,
		s.c.Tenant, s.row.id, s.c.User, s.row.revision, token, until)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrStepLost
	}
	s.token = token
	return nil
}
