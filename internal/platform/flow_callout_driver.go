package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/callout"
	"salescompel/internal/flow"
	"salescompel/internal/flow/run"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/records"
)

// The REST entry of a callout graph (Plan 105, "Callout graphs and the
// segment driver", "Entry points", REST). Each input is one interview, run
// alone in a segment driver of its own (records.Segments), which owns the
// interview's transactions: a callout commits the segment and calls out with
// no transaction, lock or records connection held, and the next segment
// reads the caller's access, the catalog and sharing again.

var (
	// errCalloutInTx refuses a callout graph on a store bound to a
	// transaction: the driver opens its own, which would neither see the
	// outer one's work nor be undone with it.
	errCalloutInTx = errors.New("platform: a flow that calls out can't run inside a bound transaction")
	// errInterviewFailed is what the driver's work returns for an interview
	// that ended with an error, so that the segment's writes are rolled back
	// while its failure log is kept.
	errInterviewFailed = errors.New("platform: the flow interview failed")
	// errNoAccessRead refuses a callout before the interview's first segment
	// read the caller's access: there is nothing to compare the new one with.
	errNoAccessRead = errors.New("platform: no access was read before the callout")
)

// calloutFlow is the callout graph a REST call runs, as its lookup compiled
// it. Every segment checks it against the catalog that segment reads.
type calloutFlow struct {
	name        string
	versionID   string
	graph       *flow.Graph
	origin      run.Origin
	fingerprint [32]byte
}

func newCalloutFlow(name string, v flow.Version, g *flow.Graph, o run.Origin) *calloutFlow {
	return &calloutFlow{name: name, versionID: v.ID, graph: g, origin: o, fingerprint: g.Fingerprint()}
}

// current returns an error wrapping records.ErrCatalogChanged when the flow's
// active version is no longer the one compiled, or when the graph compiled
// again from catalog is no longer a callout graph with the same fingerprint
// (D105-08). The fingerprint covers no version id, so the id is compared here.
func (f *calloutFlow) current(ctx context.Context, db pgx.Tx, catalog *metadata.Snapshot) error {
	v, found, err := flow.Active(ctx, db, f.name)
	if err != nil {
		return err
	}
	if !found || v.ID != f.versionID {
		return fmt.Errorf("flow %s: its active version changed: %w", f.name, records.ErrCatalogChanged)
	}
	g, report := flow.Compile(catalog, v.Content)
	if !report.Supported || g == nil || !g.Callouts || g.Fingerprint() != f.fingerprint {
		return fmt.Errorf("flow %s: what it uses changed: %w", f.name, records.ErrCatalogChanged)
	}
	return nil
}

// calloutAccess is what the caller's access resolves to, and the External
// Service registrations of the catalog: the records transaction of an
// interview keeps those its first segment read.
type calloutAccess struct {
	set                     bool
	perms                   policy.Permissions
	profile, currency, zone string
	sharing                 *policy.Sharing
	// services is servicesOf the catalog. A subflow compiles against the
	// first segment's catalog, and its registrations are not in the parent
	// graph's fingerprint, so a change of any registration fails the
	// callout.
	services string
}

func accessOf(p Principal) calloutAccess {
	a := calloutAccess{set: true, perms: p.Perms, profile: p.ProfileID, currency: p.Currency, sharing: p.Sharing, services: servicesOf(p.Catalog)}
	if p.Location != nil {
		a.zone = p.Location.String()
	}
	return a
}

// servicesOf lists the catalog's registrations, each by its key, name, id
// and revision, sorted by key; "" without a catalog.
func servicesOf(catalog *metadata.Snapshot) string {
	if catalog == nil {
		return ""
	}
	var b strings.Builder
	for _, k := range slices.Sorted(maps.Keys(catalog.ExternalServices)) {
		r := catalog.ExternalServices[k]
		fmt.Fprintf(&b, "%q %q %q %d\n", k, r.Name, r.ID, r.Revision)
	}
	return b.String()
}

var (
	// errAccessChanged fails a callout after which the caller's access
	// differs from what the interview's records transaction holds.
	errAccessChanged = fmt.Errorf("platform: the caller's access changed during the callout: %w", records.ErrCatalogChanged)
	// errServicesChanged fails a callout during which an External Service
	// registration changed.
	errServicesChanged = fmt.Errorf("platform: a registration changed during the callout: %w", records.ErrCatalogChanged)
)

// runCalloutFlow runs the inputs of a REST call to the callout graph f one
// after another, never two at once, each as one interview in a segment
// driver of its own, with no retry. budget is the request's one callout
// budget, which every interview shares. It refuses a store bound to a
// transaction. The results are Run's for the same inputs. An error of an
// interview's driver is returned only when nothing was sent yet: the first
// interview failed before its first callout. Otherwise it is only logged and
// the results of the interviews before it are returned as they are; it fails
// with failedAfterCallout when it called out, else didNotRun, and each one
// after it with didNotRun, so that a client doesn't repeat callouts by
// retrying the call.
func (s *Store) runCalloutFlow(ctx context.Context, p Principal, f *calloutFlow, inputs []map[string]json.RawMessage, budget *callout.Budget, now time.Time) ([]run.Result, error) {
	if s.tx != nil {
		return nil, errCalloutInTx
	}
	if budget == nil {
		budget = callout.NewBudget()
	}
	out := make([]run.Result, len(inputs))
	if len(inputs) > run.MaxRequests {
		// The caller's mistake: no interview starts and none is logged.
		for i := range out {
			out[i] = run.Result{Outputs: map[string]any{"Flow__InterviewStatus": "Error"}, Errors: []run.Error{run.TooManyRequests}}
		}
		return out, nil
	}
	execution, err := policy.ForAPI(p, "65.0")
	if err != nil {
		return nil, err
	}
	for i, in := range inputs {
		sent := budget.Count()
		res, err := s.runCalloutInterview(ctx, p, execution, f, i, in, budget, now)
		if err != nil {
			calledOut := budget.Count() > sent
			if i == 0 && !calledOut {
				return nil, err
			}
			logUnexpected(err)
			out[i] = failedResult(failedAfterCallout)
			if !calledOut {
				out[i] = failedResult(didNotRun)
			}
			for j := i + 1; j < len(out); j++ {
				out[j] = failedResult(didNotRun)
			}
			return out, nil
		}
		out[i] = res
	}
	return out, nil
}

// The messages of interviews of a call whose driver failed; neither holds
// any text of the error.
const (
	// failedAfterCallout: the interview whose driver failed after it called
	// out; its work was rolled back.
	failedAfterCallout = "The interview failed after it called out; its changes were rolled back."
	// didNotRun: the interview whose driver failed before any callout, and
	// each one after it.
	didNotRun = "The interview didn't run because the request failed."
)

func failedResult(message string) run.Result {
	return run.Result{Outputs: map[string]any{"Flow__InterviewStatus": "Error"},
		Errors: []run.Error{{StatusCode: "UNKNOWN_EXCEPTION", Message: message}}}
}

// runCalloutInterview runs the input at index as one interview. Its first
// segment resolves the caller's access afresh, as scoped does for a
// principal without a location, and checks the graph against the catalog;
// every later segment does both again (reloadCallout). The interview's
// failures and email reservations are flushed once the driver has ended.
func (s *Store) runCalloutInterview(ctx context.Context, p Principal, execution policy.ExecutionContext, f *calloutFlow, index int, in map[string]json.RawMessage, budget *callout.Budget, now time.Time) (run.Result, error) {
	o := new(records.Outcomes)
	ctx = s.withCallouts(records.WithFlowEmailer(records.WithOutcomes(records.BeginUnit(ctx), o), s))
	var res run.Result
	var base calloutAccess
	reload := func(ctx context.Context, db pgx.Tx) error {
		return s.reloadCallout(ctx, db, p, f.name, f.current, base)
	}
	segs := records.NewSegments(s.pool, execution, reload, records.SegmentOptions{})
	err := segs.Run(ctx, func(ctx context.Context, db pgx.Tx) error {
		fresh := p
		fresh.Location = nil // scoped resolves the access again
		return s.scoped(ctx, db, fresh, metadata.Load, func(st *Store, p Principal) error {
			base = accessOf(p)
			tx := st.recordTx(p)
			if err := f.current(ctx, st.tx, p.Catalog); err != nil {
				if !errors.Is(err, records.ErrCatalogChanged) {
					return err
				}
				res = run.CatalogChanged(tx, f.origin, index, now)
				return errInterviewFailed
			}
			var err error
			if res, err = run.RunInterview(ctx, tx, f.graph, f.origin, index, in, budget, now); err != nil {
				return err
			}
			if !res.OK {
				return errInterviewFailed
			}
			return nil
		})
	}, nil)
	// Only the bare sentinel is a failed interview: joined with another
	// error, the driver failed too.
	if err == errInterviewFailed {
		err = nil
	}
	s.flushOutcomes(ctx, p.Tenant, o, err)
	if err != nil {
		return run.Result{}, err
	}
	return res, nil
}

// reloadCallout begins a segment after a callout: it reads the caller's
// access, the catalog and sharing again, as scoped does. The records
// transaction bound in the first segment keeps the access and catalog that
// segment read, so a changed registration fails the callout
// (errServicesChanged), as do any difference in the access
// (errAccessChanged) and a changed graph (current, such as
// calloutFlow.current). name only labels the errors. An access that no
// longer resolves returns its error.
func (s *Store) reloadCallout(ctx context.Context, db pgx.Tx, p Principal, name string, current func(context.Context, pgx.Tx, *metadata.Snapshot) error, base calloutAccess) error {
	if !base.set {
		return errNoAccessRead
	}
	p.Location = nil
	if err := s.resolveAccess(ctx, db, &p); err != nil {
		return err
	}
	catalog, err := metadata.Load(ctx, db, p.Tenant)
	if err != nil {
		return err
	}
	if p.Sharing, err = policy.LoadSharing(ctx, db, p.Tenant); err != nil {
		return err
	}
	catalog = p.Sharing.WithShareObjects(catalog)
	p.Catalog = &catalog
	now := accessOf(p)
	if now.services != base.services {
		return fmt.Errorf("flow %s: %w", name, errServicesChanged)
	}
	if !reflect.DeepEqual(now, base) {
		return fmt.Errorf("flow %s: %w", name, errAccessChanged)
	}
	return current(ctx, db, &catalog)
}
