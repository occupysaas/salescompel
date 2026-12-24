// Package outbox sends the email that flows queued in sc_flow.email_outbox.
// A row exists only once its flow's transaction committed, so no mail leaves
// for work that rolled back.
package outbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"runtime/debug"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/flow/runlog"
	"salescompel/internal/mail"
	"salescompel/internal/mail/bounce"
	"salescompel/internal/mail/gate"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
)

// MaxAttempts is how many sends a message gets before it fails for good.
const MaxAttempts = 5

// retryDelays is the wait after the first four failed attempts.
var retryDelays = [MaxAttempts - 1]time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 40 * time.Minute}

const (
	sentKeep   = 24 * time.Hour      // flow outcomes need the row until their flush ran
	failedKeep = 30 * 24 * time.Hour // failed rows stay for diagnosis
	listKeep   = 90 * 24 * time.Hour // list emails, once nobody waits for delivery (D80-20)
	// Failures that have no transport category.
	categoryInvalid = "invalid message"
	categoryExpired = "send interrupted"
)

// Worker sends due rows under tenant-scoped leases.
type Worker struct {
	Pool        *pgxpool.Pool
	Sender      mail.Sender
	Name        string
	Lease, Poll time.Duration
	Now         func() time.Time
	TenantScope string      // Scans the tenants whose id starts with it; empty scans all.
	Bounces     bounce.Base // Gives list mail a return address; unset, nothing is tracked.
	Prepare     Preparer    // Prepares list mail, one person per tenant turn; nil prepares none.
	// Undelivered marks the logged EmailMessage of a single email that will
	// not be sent; nil marks nothing.
	Undelivered func(ctx context.Context, tenant, message, category string, now time.Time) error
	pruned      map[string]time.Time
	last        string
}

func (w *Worker) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

func (w *Worker) leaseDuration() time.Duration {
	if w.Lease > 0 {
		return w.Lease
	}
	return 2 * time.Minute
}

// leaseFor is the lease of a row of kind. Half of it bounds the send, and a
// single email in the queue is a large one.
func (w *Worker) leaseFor(kind string) time.Duration {
	if kind == "single" {
		return 6 * w.leaseDuration()
	}
	return w.leaseDuration()
}

// once says whether a message of kind must never go out twice, so that an
// unknown outcome ends it. Other kinds are tried again.
func once(kind string) bool { return kind == "list" || kind == "single" }

// Run sends rows until ctx ends.
func (w *Worker) Run(ctx context.Context) error {
	poll := w.Poll
	if poll <= 0 {
		poll = time.Second
	}
	for {
		did, e := w.runOnceGuarded(ctx)
		if e != nil && ctx.Err() == nil {
			log.Printf("mail worker %s: %v", w.Name, e)
		}
		if did && e == nil {
			continue
		}
		timer := time.NewTimer(poll)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// runOnceGuarded keeps the worker alive after a panic. The claimed row keeps
// its lease and is reclaimed.
func (w *Worker) runOnceGuarded(ctx context.Context) (did bool, err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("mail worker %s: panic of type %T\n%s", w.Name, r, debug.Stack())
			did, err = false, fmt.Errorf("panic of type %T", r)
		}
	}()
	return w.RunOnce(ctx)
}

func (w *Worker) scoped(ctx context.Context, tenant string, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, w.Pool, func(tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); e != nil {
			return e
		}
		return fn(tx)
	})
}

// RunOnce sends at most one due row, starting with the tenant after the one
// it last served, and first prepares at most one list email person there. It
// reports whether it handled a row or a person.
func (w *Worker) RunOnce(ctx context.Context) (bool, error) {
	rows, e := w.Pool.Query(ctx, "SELECT id FROM public.tenants WHERE starts_with(id,$1) AND NOT rehearsal ORDER BY id COLLATE \"C\"", w.TenantScope)
	if e != nil {
		return false, e
	}
	tenants, e := pgx.CollectRows(rows, pgx.RowTo[string])
	if e != nil {
		return false, e
	}
	id, e := recordid.New("0EW")
	if e != nil {
		return false, e
	}
	token := w.Name + ":" + id
	start := sort.Search(len(tenants), func(i int) bool { return tenants[i] > w.last })
	var errs error
	for i := range tenants {
		tenant := tenants[(start+i)%len(tenants)]
		now := w.now()
		if last, ok := w.pruned[tenant]; !ok || !now.Before(last.Add(time.Hour)) {
			if w.pruned == nil {
				w.pruned = map[string]time.Time{}
			}
			w.pruned[tenant] = now
			if err := w.scoped(ctx, tenant, func(tx pgx.Tx) error { return prune(ctx, tx, tenant, now) }); err != nil {
				errs = errors.Join(errs, fmt.Errorf("prune outbox for tenant %s: %w", tenant, err))
			}
		}
		prepared, e := w.prepare(ctx, tenant, now)
		if e != nil {
			// The next round starts after this tenant, so it can't block the others.
			w.last = tenant
			errs = errors.Join(errs, fmt.Errorf("prepare list email for tenant %s: %w", tenant, e))
		}
		c, did, e := w.claim(ctx, tenant, token)
		if e != nil {
			// One failing tenant must not starve the tenants after it.
			w.last = tenant
			errs = errors.Join(errs, fmt.Errorf("tenant %s: %w", tenant, e))
			continue
		}
		if !did && !prepared {
			continue
		}
		w.last = tenant
		if c != nil {
			errs = errors.Join(errs, w.deliver(ctx, tenant, token, c))
		}
		return true, errs
	}
	return false, errs
}

// prune deletes the tenant's finished outbox rows and its list emails older
// than listKeep. A list stays while a person is pending or queued, or an
// outbox row still names it; its people go with it (ON DELETE CASCADE).
// After that, a repeat of the list's requestId stores a new list (D80-20).
func prune(ctx context.Context, tx pgx.Tx, tenant string, now time.Time) error {
	_, err := tx.Exec(ctx, `DELETE FROM sc_flow.email_outbox WHERE tenant_id=$1 AND
 ((state='sent' AND updated_at<$2) OR (state='failed' AND updated_at<$3))`, tenant, now.Add(-sentKeep), now.Add(-failedKeep))
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `DELETE FROM sc_flow.list_emails l WHERE l.tenant_id=$1 AND l.created_at<$2
 AND NOT EXISTS(SELECT FROM sc_flow.list_email_recipients r WHERE r.tenant_id=l.tenant_id AND r.list_email_id=l.id AND r.status IN ('pending','queued'))
 AND NOT EXISTS(SELECT FROM sc_flow.email_outbox o WHERE o.tenant_id=l.tenant_id AND o.list_email_id=l.id)`, tenant, now.Add(-listKeep))
	return err
}

// claimed is a row this worker leased and is about to send.
type claimed struct {
	id, kind string
	attempts int // finished attempts, counting a reclaimed one
	leaseEnd time.Time
	message  []byte
	origin   records.FlowFailure

	// A list row's list, person and logged EmailMessage, and the return
	// address minted at its handover.
	list, person, logged, envelope string
}

const rowColumns = `o.id,o.kind,o.attempts,o.message,coalesce(o.definition_id,''),coalesce(o.version_id,''),coalesce(o.version_number,0),coalesce(o.flow_name,''),
 coalesce(o.element,''),coalesce(o.element_kind,''),coalesce(o.record_id,''),coalesce(o.run_as,''),coalesce(o.interview_guid,''),
 coalesce(o.list_email_id,''),coalesce(o.person_id,''),coalesce(o.email_message_id,'')`

// claim leases the oldest due row: single emails after the mail of flows, list
// rows after all others. A row whose lease expired counts that attempt, and
// fails for good when it was the last; a list row or single email that was
// handed over ends as unknown instead (expireHanded). It
// returns did with a nil row when it only ended one.
func (w *Worker) claim(ctx context.Context, tenant, token string) (*claimed, bool, error) {
	var c claimed
	var found bool
	var failedNow bool
	err := w.scoped(ctx, tenant, func(tx pgx.Tx) error {
		now := w.now()
		if expired, e := w.expireHanded(ctx, tx, tenant, now); e != nil || expired {
			found, failedNow = expired, expired
			return e
		}
		rows, e := tx.Query(ctx, `WITH due AS (SELECT id,state FROM sc_flow.email_outbox WHERE tenant_id=$1 AND
 ((state='pending' AND due_at<=$2) OR (state='sending' AND lease_until<=$2 AND (kind NOT IN ('list','single') OR handed_at IS NULL)))
 ORDER BY CASE kind WHEN 'list' THEN 2 WHEN 'single' THEN 1 ELSE 0 END,due_at,id LIMIT 1 FOR UPDATE SKIP LOCKED)
 UPDATE sc_flow.email_outbox o SET attempts=o.attempts+(d.state='sending')::int,
 state=CASE WHEN d.state='sending' AND o.attempts+1>=$5 THEN 'failed' ELSE 'sending' END,
 message=CASE WHEN d.state='sending' AND o.attempts+1>=$5 THEN NULL ELSE o.message END,
 last_error=CASE WHEN d.state='sending' AND o.attempts+1>=$5 THEN $6 ELSE o.last_error END,
 lease_owner=CASE WHEN d.state='sending' AND o.attempts+1>=$5 THEN NULL ELSE $3 END,
 lease_until=CASE WHEN d.state='sending' AND o.attempts+1>=$5 THEN NULL WHEN o.kind='single' THEN $7::timestamptz ELSE $4::timestamptz END,
 handed_at=CASE WHEN d.state='sending' AND o.attempts+1>=$5 THEN o.handed_at END,updated_at=$2
 FROM due d WHERE o.tenant_id=$1 AND o.id=d.id RETURNING `+rowColumns+`,o.state`,
			tenant, now, token, now.Add(w.leaseDuration()), MaxAttempts, categoryExpired, now.Add(w.leaseFor("single")))
		if e != nil {
			return e
		}
		defer rows.Close()
		var state string
		for rows.Next() {
			found = true
			var cols = []any{&c.id, &c.kind, &c.attempts, &c.message, &c.origin.DefinitionID, &c.origin.VersionID, &c.origin.Version, &c.origin.FlowName,
				&c.origin.Element, &c.origin.ElementKind, &c.origin.RecordID, &c.origin.RunAs, &c.origin.InterviewGUID, &c.list, &c.person, &c.logged, &state}
			if e := rows.Scan(cols...); e != nil {
				return e
			}
		}
		if e := rows.Err(); e != nil {
			return e
		}
		rows.Close()
		c.leaseEnd = now.Add(w.leaseFor(c.kind))
		if found && state == "failed" {
			failedNow = true
			return w.logFailure(ctx, tx, tenant, &c, categoryExpired, now)
		}
		return nil
	})
	if err != nil || !found {
		return nil, false, err
	}
	if failedNow {
		if c.kind == "single" {
			w.undelivered(ctx, tenant, &c, categoryExpired)
		}
		return nil, true, nil
	}
	return &c, true, nil
}

// logFailure records a message that will not be sent: an action's failure
// goes to the flow run log, an error mail or single email to the server log, a list
// message to its person's row and the server log.
func (w *Worker) logFailure(ctx context.Context, tx pgx.Tx, tenant string, c *claimed, category string, now time.Time) error {
	if c.kind == "list" {
		return w.listResult(ctx, tx, tenant, c, category)
	}
	if c.kind == "single" {
		log.Printf("mail worker %s: email %s for tenant %s failed: %s", w.Name, c.id, tenant, category)
		return nil
	}
	if c.kind != "action" {
		log.Printf("mail worker %s: flow error email %s for tenant %s failed: %s", w.Name, c.id, tenant, category)
		return nil
	}
	f := c.origin
	f.Code, f.Source, f.At = "UNKNOWN_EXCEPTION", "email-delivery", now
	f.Message = "The email could not be sent: " + category
	return runlog.Insert(ctx, tx, tenant, []records.FlowFailure{f}, nil)
}

// classes is the access class of each kind of queued mail. A kind that isn't
// here has the zero class, which the gate refuses.
var classes = map[string]gate.Class{"action": gate.User, "list": gate.User, "single": gate.User, "error": gate.System}

// errLeaseLost means that the row is no longer this worker's to send.
var errLeaseLost = errors.New("lease lost before the handover")

// authorize checks the tenant's access level and marks the row as handed over,
// in one transaction that commits before the send. Nothing may be sent when it
// fails, also when only its commit did. A list row is checked again and gets
// its return address in it too (listHandover).
func (w *Worker) authorize(ctx context.Context, tenant, token string, c *claimed) (*gate.Permit, error) {
	ctx, cancel := context.WithTimeout(ctx, markLimit)
	defer cancel()
	var permit *gate.Permit
	skipped := false
	err := w.scoped(ctx, tenant, func(tx pgx.Tx) error {
		var err error
		if permit, err = gate.New(w.Sender).Authorize(ctx, tx, tenant, classes[c.kind]); err != nil {
			return err
		}
		if c.kind == "list" {
			if skipped, err = w.listHandover(ctx, tx, tenant, token, c); err != nil || skipped {
				return err
			}
		}
		if c.kind == "single" {
			if err = w.singleHandover(ctx, tx, tenant, c); err != nil {
				return err
			}
		}
		t, err := tx.Exec(ctx, `UPDATE sc_flow.email_outbox SET handed_at=$4
 WHERE tenant_id=$1 AND id=$2 AND state='sending' AND lease_owner=$3 AND lease_until>$4`, tenant, c.id, token, w.now())
		if err == nil && t.RowsAffected() == 0 {
			err = errLeaseLost
		}
		return err
	})
	if err == nil && skipped {
		err = errListSkipped
	}
	if err != nil {
		return nil, err
	}
	return permit, nil
}

// deliver sends a leased row and records the outcome.
func (w *Worker) deliver(ctx context.Context, tenant, token string, c *claimed) error {
	var m mail.Message
	if err := json.Unmarshal(c.message, &m); err != nil || m.Validate() != nil || !listShape(c, m) {
		return w.finish(ctx, tenant, token, c, categoryInvalid, true)
	}
	permit, err := w.authorize(ctx, tenant, token, c)
	switch {
	case errors.Is(err, gate.ErrBlocked):
		// Final: raising the level later must not release old mail.
		return w.finish(ctx, tenant, token, c, gate.ErrBlocked.Error(), true)
	case errors.Is(err, errLeaseLost):
		log.Printf("mail worker %s: lost the lease of email %s for tenant %s before sending it", w.Name, c.id, tenant)
		return nil
	case errors.Is(err, errListSkipped):
		return nil // Recorded in the handover transaction; nothing is sent.
	case err != nil:
		// Not a refusal: the row keeps its lease and is reclaimed.
		return fmt.Errorf("authorize email %s for tenant %s: %w", c.id, tenant, err)
	}
	m.EnvelopeFrom = c.envelope
	sendCtx, cancel := context.WithTimeout(ctx, w.leaseFor(c.kind)/2)
	err = w.send(sendCtx, permit, m)
	cancel()
	if err == nil {
		return w.finish(ctx, tenant, token, c, "", false)
	}
	if once(c.kind) {
		// Recorded also on shutdown, so the message is never sent twice.
		category, final := onceFailure(err)
		return w.finish(ctx, tenant, token, c, category, final)
	}
	if ctx.Err() != nil {
		return ctx.Err() // Shutdown: the row keeps its lease and is reclaimed.
	}
	return w.finish(ctx, tenant, token, c, mail.Category(err), false)
}

func (w *Worker) send(ctx context.Context, permit *gate.Permit, m mail.Message) (err error) {
	defer func() {
		if r := recover(); r != nil {
			// The panic value could hold message data, so log only its type.
			log.Printf("mail worker %s: panic of type %T while sending\n%s", w.Name, r, debug.Stack())
			err = errors.New("send panicked")
		}
	}()
	return permit.Deliver(ctx, m)
}

// markPause is the wait between tries to record an outcome.
var markPause = time.Second

// markLimit bounds one try to record an outcome.
var markLimit = 10 * time.Second

// shutdownMark bounds how long an outcome is recorded after shutdown began.
var shutdownMark = 10 * time.Second

// finish records the outcome. A transaction that fails is tried again until
// the lease runs out or, once shutdown began, until shutdownMark after that,
// because an unrecorded success would be sent a second time.
func (w *Worker) finish(ctx context.Context, tenant, token string, c *claimed, category string, final bool) error {
	// Outlives ctx by shutdownMark, cancelling a try in progress then.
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
	shutdown := ctx.Done()
	for {
		err := w.mark(marks, tenant, token, c, category, final)
		if err == nil {
			return nil
		}
		if w.now().Before(c.leaseEnd) && marks.Err() == nil {
			select {
			case <-time.After(markPause):
			case <-shutdown:
				shutdown = nil // Wakes one pause only.
			case <-marks.Done():
			}
			if marks.Err() == nil {
				continue
			}
		}
		log.Printf("mail worker %s: could not record the outcome of email %s for tenant %s, which may be sent again: %v", w.Name, c.id, tenant, err)
		return err
	}
}

// mark records the outcome in one transaction while this worker still holds
// the lease, within markLimit. An empty category is a success. A final
// failure skips the retries.
func (w *Worker) mark(ctx context.Context, tenant, token string, c *claimed, category string, final bool) error {
	cleanup, cancel := context.WithTimeout(ctx, markLimit)
	defer cancel()
	failed := false
	err := w.scoped(cleanup, tenant, func(tx pgx.Tx) error {
		now := w.now()
		attempts := c.attempts + 1
		var tag int64
		switch {
		case category == "":
			t, e := tx.Exec(cleanup, `UPDATE sc_flow.email_outbox SET state='sent',message=NULL,attempts=$4,last_error=NULL,lease_owner=NULL,lease_until=NULL,updated_at=$5
 WHERE tenant_id=$1 AND id=$2 AND state='sending' AND lease_owner=$3`, tenant, c.id, token, attempts, now)
			if e != nil {
				return e
			}
			if tag = t.RowsAffected(); tag > 0 && c.kind == "list" {
				return w.listResult(cleanup, tx, tenant, c, "")
			}
		case final || attempts >= MaxAttempts:
			t, e := tx.Exec(cleanup, `UPDATE sc_flow.email_outbox SET state='failed',message=NULL,attempts=$4,last_error=$5,lease_owner=NULL,lease_until=NULL,updated_at=$6
 WHERE tenant_id=$1 AND id=$2 AND state='sending' AND lease_owner=$3`, tenant, c.id, token, attempts, category, now)
			if e != nil {
				return e
			}
			if tag = t.RowsAffected(); tag > 0 {
				failed = true
				return w.logFailure(cleanup, tx, tenant, c, category, now)
			}
		default:
			// The mark of this handover doesn't hold for the next try.
			t, e := tx.Exec(cleanup, `UPDATE sc_flow.email_outbox SET state='pending',attempts=$4,last_error=$5,due_at=$6,lease_owner=NULL,lease_until=NULL,handed_at=NULL,updated_at=$7
 WHERE tenant_id=$1 AND id=$2 AND state='sending' AND lease_owner=$3`, tenant, c.id, token, attempts, category, now.Add(retryDelays[attempts-1]), now)
			if e != nil {
				return e
			}
			tag = t.RowsAffected()
		}
		if tag == 0 {
			log.Printf("mail worker %s: lost the lease of email %s for tenant %s", w.Name, c.id, tenant)
		}
		return nil
	})
	if err == nil && failed && c.kind == "single" {
		w.undelivered(cleanup, tenant, c, category)
	}
	return err
}
