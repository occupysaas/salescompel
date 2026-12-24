// Package schedule executes due flow work under tenant-scoped leases.
package schedule

import (
	"context"
	"errors"
	"fmt"
	"log"
	"runtime/debug"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/flow/interviews"
	"salescompel/internal/flow/runlog"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
)

const MaxReclaims = 10

// Records opens a transaction bound to the given tenant and user. Returning an
// error from fn rolls back both the record writes and the item transitions.
type Records interface {
	Within(context.Context, string, string, func(*records.Tx) error) error
}
type Worker struct {
	Pool        *pgxpool.Pool
	Records     Records
	Name        string
	Lease, Poll time.Duration
	Now         func() time.Time
	TenantScope string      // Scans the tenants whose id starts with it; empty scans all.
	ErrorMail   runlog.Mail // For flows that can't start; other failures are Records' to log.
	pruned      map[string]time.Time
	last        string
}

func (w *Worker) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}
func (w *Worker) Run(ctx context.Context) error {
	poll := w.Poll
	if poll <= 0 {
		poll = time.Second
	}
	for {
		did, e := w.runOnceGuarded(ctx)
		if e != nil && ctx.Err() == nil {
			log.Printf("schedule worker %s: %v", w.Name, e)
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

// runOnceGuarded keeps the worker alive after a panic outside a group's run
// (process recovers those itself). Leases of claimed items expire and are
// reclaimed.
func (w *Worker) runOnceGuarded(ctx context.Context) (did bool, err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("schedule worker %s: panic: %v\n%s", w.Name, r, debug.Stack())
			did, err = false, fmt.Errorf("panic: %v", r)
		}
	}()
	return w.RunOnce(ctx)
}
func (w *Worker) scoped(ctx context.Context, tenant string, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, w.Pool, func(tx pgx.Tx) error {
		_, e := tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant)
		if e != nil {
			return e
		}
		return fn(tx)
	})
}

// A process item runs the version that queued it, so version is part of its key.
// Other items run the active version, whichever queued them, and leave it empty.
type pathKey struct{ definition, path, user, kind, version string }
type item struct {
	id, record, kind string
	attempts         int
}

func (w *Worker) RunOnce(ctx context.Context) (bool, error) {
	rows, e := w.Pool.Query(ctx, "SELECT id FROM public.tenants WHERE starts_with(id,$1) AND NOT rehearsal ORDER BY id COLLATE \"C\"", w.TenantScope)
	if e != nil {
		return false, e
	}
	tenants, e := pgx.CollectRows(rows, pgx.RowTo[string])
	if e != nil {
		return false, e
	}
	token, e := recordid.New("0SI")
	if e != nil {
		return false, e
	}
	token = w.Name + ":" + token
	start := sort.Search(len(tenants), func(i int) bool { return tenants[i] > w.last })
	var claimErr error
	for i := range tenants {
		tenant := tenants[(start+i)%len(tenants)]
		now := w.now()
		if last, ok := w.pruned[tenant]; !ok || !now.Before(last.Add(time.Hour)) {
			if w.pruned == nil {
				w.pruned = map[string]time.Time{}
			}
			w.pruned[tenant] = now
			if err := w.scoped(ctx, tenant, func(tx pgx.Tx) error {
				if err := runlog.Prune(ctx, tx, tenant, now); err != nil {
					return err
				}
				return interviews.Prune(ctx, tx, tenant, now)
			}); err != nil {
				claimErr = errors.Join(claimErr, fmt.Errorf("prune flow failures for tenant %s: %w", tenant, err))
			}
		}
		groups, did, e := w.claim(ctx, tenant, token)
		if e != nil {
			// One failing tenant must not starve the tenants after it.
			w.last = tenant
			claimErr = errors.Join(claimErr, fmt.Errorf("tenant %s: %w", tenant, e))
			continue
		}
		if !did {
			continue
		}
		w.last = tenant
		groupErr := claimErr
		for _, group := range groups {
			k, items := group.key, group.items
			if k.kind == "workflow" {
				e = w.runWorkflowGuarded(ctx, tenant, token, k, items[0])
			} else {
				e = w.processGuarded(ctx, tenant, token, k, items)
			}
			if e != nil {
				cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
				release := w.scoped(cleanup, tenant, func(tx pgx.Tx) error { return releaseItems(cleanup, tx, tenant, token, items, e, w.now()) })
				cancel()
				groupErr = errors.Join(groupErr, e, release)
			}
		}
		return true, groupErr
	}
	return false, claimErr
}

// releaseBackoff delays an item released after an infrastructure error, so a
// persistent error retries at most once a minute until MaxReclaims fails it.
const releaseBackoff = time.Minute

func releaseItems(ctx context.Context, tx pgx.Tx, tenant, token string, items []item, cause error, now time.Time) error {
	ids, err := ownedIDs(ctx, tx, tenant, token, items)
	if err != nil {
		return err
	}
	msg := cause.Error()
	for _, id := range ids {
		if removed, err := dropReplaced(ctx, tx, tenant, id); err != nil {
			return err
		} else if removed {
			continue
		}
		tag, err := tx.Exec(ctx, `UPDATE sc_flow.scheduled_items SET state='failed',last_error=$3,lease_owner=NULL,lease_until=NULL,updated_at=$4
 WHERE tenant_id=$1 AND id=$2 AND reclaims>=$5`, tenant, id, "Maximum lease reclaims exceeded: "+msg, now, MaxReclaims)
		if err != nil {
			return err
		}
		if tag.RowsAffected() > 0 {
			continue
		}
		if err := setPending(ctx, tx, tenant, id, "reclaims=reclaims+1,last_error=$3,due_at=$4,updated_at=$5", msg, now.Add(releaseBackoff), now); err != nil {
			return err
		}
	}
	return nil
}

type pathGroup struct {
	key   pathKey
	items []item
}

func (w *Worker) leaseDuration() time.Duration {
	if w.Lease > 0 {
		return w.Lease
	}
	return 2 * time.Minute
}

func (w *Worker) claim(ctx context.Context, tenant, token string) ([]pathGroup, bool, error) {
	var groups, workflows []pathGroup
	var exhausted []string
	did := false
	err := w.scoped(ctx, tenant, func(tx pgx.Tx) error {
		lease := w.leaseDuration()
		now := w.now()
		if err := maintainSchedules(ctx, tx, tenant, now); err != nil {
			return err
		}
		rows, e := tx.Query(ctx, `WITH workflow_due AS (
 SELECT id,reclaims+(state='running')::int AS n FROM sc_flow.scheduled_items
 WHERE tenant_id=$1 AND kind='workflow' AND ((state='pending' AND due_at<=$2) OR (state='running' AND lease_until<=$2))
 ORDER BY due_at,id LIMIT 200 FOR UPDATE SKIP LOCKED), flow_due AS (
 SELECT id,reclaims+(state='running')::int AS n FROM sc_flow.scheduled_items
 WHERE tenant_id=$1 AND kind IN ('async','path','schedule','process') AND ((state='pending' AND due_at<=$2) OR (state='running' AND lease_until<=$2))
 ORDER BY due_at,id LIMIT (2000 - (SELECT count(*) FROM workflow_due)) FOR UPDATE SKIP LOCKED),
 due AS (SELECT * FROM workflow_due UNION ALL SELECT * FROM flow_due), claimed AS (
 UPDATE sc_flow.scheduled_items s SET reclaims=c.n,state=CASE WHEN c.n>$5 THEN 'failed' ELSE 'running' END,
 last_error=CASE WHEN c.n>$5 THEN 'Maximum lease reclaims exceeded' ELSE s.last_error END,
 lease_owner=CASE WHEN c.n<=$5 THEN $3 END,lease_until=CASE WHEN c.n<=$5 THEN $4::timestamptz END,updated_at=$2
 FROM due c WHERE s.tenant_id=$1 AND s.id=c.id RETURNING s.id,coalesce(s.record_id,''),s.attempts,s.definition_id,s.path_name,s.run_as,s.kind,CASE WHEN s.kind='process' THEN s.version_id ELSE '' END AS version,s.state) SELECT * FROM claimed ORDER BY definition_id COLLATE "C",path_name COLLATE "C",run_as COLLATE "C",kind COLLATE "C",version COLLATE "C",id COLLATE "C"`, tenant, now, token, now.Add(lease), MaxReclaims)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var k pathKey
			var it item
			var state string
			if e := rows.Scan(&it.id, &it.record, &it.attempts, &k.definition, &k.path, &k.user, &k.kind, &k.version, &state); e != nil {
				return e
			}
			it.kind = k.kind
			did = true
			if state == "running" {
				if k.kind == "workflow" {
					workflows = append(workflows, pathGroup{key: k, items: []item{it}})
					continue
				}
				if len(groups) == 0 || groups[len(groups)-1].key != k {
					groups = append(groups, pathGroup{key: k})
				}
				group := &groups[len(groups)-1]
				group.items = append(group.items, it)
			} else {
				exhausted = append(exhausted, it.id)
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		for _, id := range exhausted {
			if _, err := dropReplaced(ctx, tx, tenant, id); err != nil {
				return err
			}
		}
		return nil
	})
	return mixGroups(groups, workflows), did, err
}

// flowTurn is the most flow items that run before the next workflow item.
const flowTurn = 200

// mixGroups alternates flows and workflow items, so that neither kind waits
// for all of the other. One busy path is split into turns for that.
func mixGroups(flows, workflows []pathGroup) []pathGroup {
	mixed := make([]pathGroup, 0, len(flows)+len(workflows))
	for len(flows) > 0 && len(workflows) > 0 {
		turn := flows[0]
		if len(turn.items) > flowTurn {
			turn.items = turn.items[:flowTurn]
			flows[0].items = flows[0].items[flowTurn:]
		} else {
			flows = flows[1:]
		}
		mixed = append(mixed, turn, workflows[0])
		workflows = workflows[1:]
	}
	mixed = append(mixed, flows...)
	return append(mixed, workflows...)
}
