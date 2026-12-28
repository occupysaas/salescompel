package records

import (
	"context"
	"errors"

	"salescompel/internal/callout"
)

// The refusals of Automation.Callout (Plan 105, D105-04). The flow maps them
// to its fault codes; none of them names a value of the call.
var (
	// ErrCalloutNotAvailableHere: the automation runs outside a segment
	// driver (a save unit, a process, a callout subflow of a flow that is
	// not a callout graph). CALLOUT_NOT_AVAILABLE_HERE.
	ErrCalloutNotAvailableHere = errors.New("A callout can't run here: only a flow run on its own through REST, a screen step or a queued path can call out.")
	// ErrCalloutUncommittedWork: the segment has written (S11).
	// CALLOUT_UNCOMMITTED_WORK.
	ErrCalloutUncommittedWork = errors.New("A callout can't follow uncommitted work in the same transaction: call out before the flow creates, updates or deletes records or sends email.")
	// ErrCalloutsOff: the process has no callout runtime. CALLOUT_FAILED.
	ErrCalloutsOff = errors.New("Callouts aren't available in this process.")
	// ErrCatalogChanged: what the graph uses changed during the callout, whose
	// result is lost. Segments.Callout returns the reload's error, which wraps
	// it. CALLOUT_CATALOG_CHANGED.
	ErrCatalogChanged = errors.New("The setup this flow uses changed during the callout, so its result was discarded.")
)

// errCalloutPrincipal refuses a call naming another tenant or user than
// the automation's: a mistake of the caller, never a flow's fault.
var errCalloutPrincipal = errors.New("records: a callout runs as the automation's tenant and user")

type calloutsKey struct{}

// WithCallouts supplies the callout runtime that Automation.Callout uses.
func WithCallouts(ctx context.Context, r *callout.Runtime) context.Context {
	return context.WithValue(ctx, calloutsKey{}, r)
}

func calloutsFrom(ctx context.Context) *callout.Runtime {
	r, _ := ctx.Value(calloutsKey{}).(*callout.Runtime)
	return r
}

// CalloutPrincipal returns the tenant and user a callout of the automation
// runs as; Callout refuses a Call that names others. A nil automation has
// neither.
func (a *Automation) CalloutPrincipal() (tenant, user string) {
	if a == nil {
		return "", ""
	}
	return a.principal.Tenant, a.principal.User
}

// Callout sends call between two segments of the driver the automation is
// bound to: the segment commits, the call runs with no transaction, lock or
// records connection held, and the next segment begins and reloads. The
// caller releases the response once it has read it. On an error the response
// is nil and its slot is released.
func (a *Automation) Callout(ctx context.Context, call callout.Call) (*callout.Response, error) {
	// depth > 0: inside a save, whose automation is a save unit's.
	if a == nil || a.segments == nil || a.db != a.segments.handle || a.unit == nil || a.unit.depth > 0 {
		return nil, ErrCalloutNotAvailableHere
	}
	// The call runs for the automation's tenant and user, never another's.
	if call.Tenant != a.principal.Tenant || call.User != a.principal.User {
		return nil, errCalloutPrincipal
	}
	r := calloutsFrom(ctx)
	if r == nil {
		return nil, ErrCalloutsOff
	}
	if a.Written() { // a unit begun inside the segment
		return nil, ErrCalloutUncommittedWork
	}
	var resp *callout.Response
	err := a.segments.Callout(ctx, call.Timeout, func(ctx context.Context) error {
		var err error
		resp, err = r.Do(ctx, call)
		return err
	})
	if err != nil {
		resp.Release()
		return nil, err
	}
	return resp, nil
}
