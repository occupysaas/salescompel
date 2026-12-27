package platform

import (
	"context"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/flow/interviews"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/records"
)

// screenDriver is the segment driver of a screen step of a callout graph
// (Plan 105, "Entry points", screen): each run is one records.Segments,
// which owns the step's transactions, as runCalloutInterview's is for a
// REST interview. Its first segment resolves p's access afresh and reads the
// catalog and sharing, as scoped does; every later segment does both again
// (reloadCallout) and checks the step's graph through h.Current. h.Mark marks
// the run busy before each callout. The failures and email reservations of
// a run are flushed once its driver has ended. It refuses a store bound to a
// transaction.
func (s *Store) screenDriver(p Principal) interviews.Driver {
	return func(ctx context.Context, h interviews.Hooks, work func(context.Context, interviews.Caller, *records.Tx, pgx.Tx) error,
		finish func(context.Context, *records.Tx, pgx.Tx, error) error) error {
		if s.tx != nil {
			return errCalloutInTx
		}
		execution, err := policy.ForAPI(p, "65.0")
		if err != nil {
			return err
		}
		o := new(records.Outcomes)
		ctx = s.withCallouts(records.WithFlowEmailer(records.WithOutcomes(records.BeginUnit(ctx), o), s))
		var base calloutAccess
		var scopedP *Principal // the principal the first segment resolved
		var limit error        // a limit error of work, which scoped turns into an API error
		reload := func(ctx context.Context, db pgx.Tx) error {
			return s.reloadCallout(ctx, db, p, "screen flow", h.Current, base)
		}
		segs := records.NewSegments(s.pool, execution, reload, records.SegmentOptions{BeforeCallout: h.Mark})
		var last func(context.Context, pgx.Tx, error) error
		if finish != nil {
			last = func(ctx context.Context, db pgx.Tx, err error) error {
				var rtx *records.Tx
				if scopedP != nil {
					st := *s
					st.tx = db
					rtx = st.recordTx(*scopedP)
				}
				return finish(ctx, rtx, db, err)
			}
		}
		err = segs.Run(ctx, func(ctx context.Context, db pgx.Tx) error {
			fresh := p
			fresh.Location = nil // scoped resolves the access again
			return s.scoped(ctx, db, fresh, metadata.Load, func(st *Store, sp Principal) error {
				base = accessOf(sp)
				scopedP = &sp
				c := interviews.Caller{Tenant: sp.Tenant, User: sp.User, Catalog: sp.Catalog}
				err := work(ctx, c, st.recordTx(sp), st.tx)
				if isLimit(err) {
					limit = err
				}
				return err
			})
		}, last)
		s.flushOutcomes(ctx, p.Tenant, o, err)
		if err != nil && limit != nil {
			return limit
		}
		return err
	}
}
