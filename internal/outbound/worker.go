package outbound

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"runtime/debug"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"salescompel/internal/callout"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
)

const (
	defaultLease = 3 * time.Minute
	sendTimeout  = time.Minute     // Documented (S7).
	limitWait    = 5 * time.Second // After a refusal by our own callout limits.
	errorWait    = time.Minute     // After an error of ours before the renewed lease.
)

// Records opens a transaction bound to a tenant's user.
type Records interface {
	Within(ctx context.Context, tenant, user string, fn func(*records.Tx) error) error
}

// Worker sends queued deliveries under tenant-scoped leases. No transaction is
// open while it waits for an endpoint.
type Worker struct {
	Pool        *pgxpool.Pool
	Records     Records
	Client      *callout.Client // The process's one client, whose address rule and limits apply (D98-01).
	OrgID       func(tenant string) string
	PublicURL   string // The server's own URL, for EnterpriseUrl and PartnerUrl.
	Name        string
	Lease, Poll time.Duration
	Now         func() time.Time
	TenantScope string // Scans the tenants whose id starts with it; empty scans all.

	timeout  time.Duration // Of one call; zero means sendTimeout.
	envelope int           // The most bytes of an envelope; zero means maxEnvelopeBytes.
	pruned   map[string]time.Time
	last     string
}

func (w *Worker) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

func orDefault[T int | time.Duration](v, otherwise T) T {
	if v > 0 {
		return v
	}
	return otherwise
}

// Run sends deliveries until ctx ends.
func (w *Worker) Run(ctx context.Context) error {
	for {
		did, err := w.runOnceGuarded(ctx)
		if err != nil && ctx.Err() == nil {
			log.Printf("outbound worker %s: %v", w.Name, err)
		}
		if did && err == nil {
			continue
		}
		timer := time.NewTimer(orDefault(w.Poll, time.Second))
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// runOnceGuarded keeps the worker alive after a panic. The claimed rows keep
// their lease and are tried again when it runs out. The panic's value could
// hold a field value, so only its type is logged.
func (w *Worker) runOnceGuarded(ctx context.Context) (did bool, err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("outbound worker %s: panic of type %T\n%s", w.Name, r, debug.Stack())
			did, err = false, fmt.Errorf("panic of type %T", r)
		}
	}()
	return w.RunOnce(ctx)
}

func (w *Worker) scoped(ctx context.Context, tenant string, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, w.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
			return err
		}
		return fn(tx)
	})
}

// safeText describes an error without the text of a database or a record error,
// which can quote a value.
func safeText(err error) string {
	var pg *pgconn.PgError
	var api *records.APIError
	switch {
	case errors.As(err, &pg):
		return "SQLSTATE " + pg.Code
	case errors.As(err, &api):
		return "the records service answered " + api.Code
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "interrupted"
	}
	return fmt.Sprintf("an error of type %T", err)
}

// RunOnce settles every tenant's old rows until it finds a batch, starting with
// the tenant after the one it last served, and sends that batch. It reports
// whether it had one.
func (w *Worker) RunOnce(ctx context.Context) (bool, error) {
	type tenant struct {
		ID        string
		Rehearsal bool
	}
	rows, err := w.Pool.Query(ctx, `SELECT id,rehearsal FROM public.tenants WHERE starts_with(id,$1) ORDER BY id COLLATE "C"`, w.TenantScope)
	if err != nil {
		return false, errors.New("list the tenants: " + safeText(err))
	}
	tenants, err := pgx.CollectRows(rows, pgx.RowToStructByPos[tenant])
	if err != nil {
		return false, errors.New("list the tenants: " + safeText(err))
	}
	id, err := recordid.New("0EW")
	if err != nil {
		return false, err
	}
	token := w.Name + ":" + id
	start := sort.Search(len(tenants), func(i int) bool { return tenants[i].ID > w.last })
	var errs error
	for i := range tenants {
		t := tenants[(start+i)%len(tenants)]
		b, err := w.round(ctx, t.ID, token, t.Rehearsal)
		if err == nil && b == nil {
			continue
		}
		// The next round starts after this tenant, so it can't block the others.
		w.last = t.ID
		if err == nil {
			err = w.deliver(ctx, t.ID, token, b)
		}
		if err != nil {
			errs = errors.Join(errs, fmt.Errorf("tenant %s: %s", t.ID, safeText(err)))
		}
		if b != nil {
			return true, errs
		}
	}
	return false, errs
}

// round settles a tenant's old rows and claims a batch. Nothing is sent for a
// rehearsal, but its saves queue, so its rows expire like all others.
func (w *Worker) round(ctx context.Context, tenant, token string, rehearsal bool) (b *batch, err error) {
	now := w.now()
	last, seen := w.pruned[tenant]
	due := !seen || !now.Before(last.Add(time.Hour))
	if due {
		if w.pruned == nil {
			w.pruned = map[string]time.Time{}
		}
		w.pruned[tenant] = now
	}
	err = w.scoped(ctx, tenant, func(tx pgx.Tx) error {
		if err := expire(ctx, tx, tenant, now); err != nil {
			return err
		}
		if due {
			if err := prune(ctx, tx, tenant, now); err != nil {
				return err
			}
		}
		if rehearsal {
			return nil
		}
		b, err = claim(ctx, tx, tenant, token, now, orDefault(w.Lease, defaultLease))
		return err
	})
	if err != nil {
		return nil, err
	}
	return b, nil
}

// deliver sends a leased batch and records the outcome. An error before the
// renewed lease, a shutdown included, puts the rows back without an attempt,
// because nothing left; the wait keeps a lasting error from repeating at once.
// After a panic, or when the send was cut off or its outcome can't be recorded,
// the rows keep their lease, and the next round after it counts an attempt. From
// the renewed lease on, a shutdown counts too unless the message was
// acknowledged, also when nothing left yet, such as during the wait for a callout
// slot.
func (w *Worker) deliver(ctx context.Context, tenant, token string, b *batch) error {
	endpoint, p, err := w.prepare(ctx, tenant, token, b)
	if err != nil {
		if back := w.finish(ctx, tenant, token, b, b.deliveries, outcome{wait: errorWait}); back != nil {
			return errors.Join(err, back)
		}
		return err
	}
	if len(p.sent) == 0 {
		return nil
	}
	o := w.send(ctx, tenant, endpoint, p.body)
	if ctx.Err() != nil && !o.delivered {
		return ctx.Err() // A shutdown, not an answer.
	}
	return w.finish(ctx, tenant, token, b, p.sent, o)
}

// prepare does everything up to the send. It settles the rows that this call
// doesn't send, which can be all of them, and renews the lease of the others.
func (w *Worker) prepare(ctx context.Context, tenant, token string, b *batch) (endpoint string, p parts, err error) {
	t, err := w.target(ctx, tenant, b)
	switch {
	case err != nil:
		return "", parts{}, err
	case t.off:
		return "", parts{}, w.finish(ctx, tenant, token, b, b.deliveries, outcome{})
	case t.failure != "":
		return "", parts{}, w.finish(ctx, tenant, token, b, b.deliveries, outcome{failure: t.failure})
	}
	values, current, err := w.values(ctx, tenant, t, b)
	if err != nil {
		return "", parts{}, err
	}
	if !current {
		return "", parts{}, w.finish(ctx, tenant, token, b, b.deliveries, outcome{})
	}
	p = build(w.header(tenant, t, b), b.deliveries, values, orDefault(w.envelope, maxEnvelopeBytes))
	if err := w.finish(ctx, tenant, token, b, p.bad, outcome{failure: ErrorMessage}); err != nil {
		return "", parts{}, err
	}
	if err := w.finish(ctx, tenant, token, b, p.rest, outcome{}); err != nil {
		return "", parts{}, err
	}
	if len(p.sent) == 0 {
		return "", parts{}, nil
	}
	var until time.Time
	try, done := context.WithTimeout(ctx, markLimit)
	err = w.scoped(try, tenant, func(tx pgx.Tx) error {
		until, err = renew(try, tx, tenant, token, b.message, t.revision, ids(p.sent), w.now, orDefault(w.Lease, defaultLease))
		return err
	})
	done()
	if err != nil {
		return "", parts{}, err
	}
	if until.IsZero() {
		// The lease ran out, a row was deleted, or the message was turned off or
		// deployed again.
		return "", parts{}, w.finish(ctx, tenant, token, b, p.sent, outcome{})
	}
	b.leaseEnd = until
	return t.endpoint, p, nil
}

// send makes one call and says what became of it. Only the kind of a failure
// and the status leave this function.
func (w *Worker) send(ctx context.Context, tenant, endpoint string, body []byte) outcome {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return outcome{failure: ErrorMessage}
	}
	req.Header = http.Header{"Content-Type": {ContentType}, "SOAPAction": {SOAPAction}}
	resp, err := w.Client.Exchange(ctx, callout.Outbound{Tenant: tenant, Request: req, Timeout: orDefault(w.timeout, sendTimeout), MaxResponseBytes: MaxAckBytes})
	if err != nil {
		return failed(err)
	}
	defer resp.Release()
	switch {
	case resp.Status != http.StatusOK:
		return outcome{failure: ErrorStatus, status: resp.Status}
	case !ReadAck(resp.Body):
		return outcome{failure: ErrorAck, status: resp.Status}
	}
	return outcome{delivered: true}
}

func failed(err error) outcome {
	var e *callout.Error
	if !errors.As(err, &e) {
		return outcome{failure: ErrorTransport}
	}
	o := outcome{failure: ErrorTransport, status: e.Status}
	switch e.Kind {
	case callout.KindLimit:
		return outcome{wait: limitWait} // Nothing was sent, so it's no attempt.
	case callout.KindAddress:
		o.failure = ErrorAddress
	case callout.KindTimeout:
		o.failure = ErrorTimeout
	case callout.KindSize:
		o.failure = ErrorSize
	case callout.KindConfig:
		o.failure = ErrorMessage
	}
	return o
}

var (
	markPause    = time.Second      // Between two tries to record an outcome.
	markLimit    = 10 * time.Second // For one try.
	shutdownMark = 10 * time.Second // For all tries of one finish once the shutdown began.
)

// finish records the outcome of rows. It tries again until the lease runs out,
// because an unrecorded success is sent a second time.
func (w *Worker) finish(ctx context.Context, tenant, token string, b *batch, rows []delivery, o outcome) error {
	if len(rows) == 0 {
		return nil
	}
	marks, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	limit := shutdownMark // Read here: the callback can outlast this call.
	defer context.AfterFunc(ctx, func() {
		select {
		case <-time.After(limit):
			cancel()
		case <-marks.Done():
		}
	})()
	for {
		try, done := context.WithTimeout(marks, markLimit)
		err := w.scoped(try, tenant, func(tx pgx.Tx) error { return record(try, tx, tenant, token, b, ids(rows), o, w.now()) })
		done()
		if err == nil || marks.Err() != nil || !w.now().Before(b.leaseEnd) {
			return err
		}
		select {
		case <-time.After(markPause):
		case <-marks.Done():
		}
	}
}
