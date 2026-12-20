package schedule

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/records"
)

func TestWorkflowClaimReplacement(t *testing.T) {
	for _, mode := range []string{"retime", "failure", "last failure"} {
		t.Run(mode, func(t *testing.T) {
			f := workflowProbe(t)
			ctx := t.Context()
			// Queue the original date through the records API, then let its day arrive.
			f.sql("DELETE FROM sc_flow.scheduled_items WHERE tenant_id=$1")
			f.sql("UPDATE sc_setup.workflow_rules SET sobject_type='Opportunity' WHERE tenant_id=$1")
			f.sql("UPDATE sc_setup.workflow_time_triggers SET field='CloseDate' WHERE tenant_id=$1")
			f.use(func(tx *records.Tx) error {
				account, err := tx.Create(ctx, "Account", map[string]any{"Name": "customer"})
				if err != nil {
					return err
				}
				_, err = tx.Create(ctx, "Opportunity", map[string]any{"Name": "yes", "CloseDate": "2039-12-30", "StageName": "Prospecting", "AccountId": account})
				return err
			})
			f.sql("DELETE FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND kind!='workflow'")
			if mode == "last failure" {
				f.sql("UPDATE sc_flow.scheduled_items SET attempts=5 WHERE tenant_id=$1")
			}
			groups, _, err := f.w.claim(ctx, f.tenant, "old")
			must(t, err)
			g := groups[0]
			// The saves leave the criteria and then enter them again.
			for _, name := range []string{"no", "yes"} {
				f.use(func(tx *records.Tx) error {
					return tx.Update(records.WithRequestTime(ctx, f.now), "Opportunity", g.items[0].record, map[string]any{"Name": name, "CloseDate": "2040-06-01"})
				})
			}
			f.count("pending", 1)
			if mode != "retime" {
				f.sql("UPDATE sc_setup.users SET is_active=false WHERE tenant_id=$1")
			}
			must(t, f.w.runWorkflowGuarded(ctx, f.tenant, "old", g.key, g.items[0]))
			var kept string
			must(t, f.pool.QueryRow(ctx, "SELECT id FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND state='pending'", f.tenant).Scan(&kept))
			if kept == g.items[0].id {
				t.Fatal("kept the old item")
			}
			f.count("", 1)
			f.count("pending", 1)
		})
	}
}

func TestWorkflowClaimRenewal(t *testing.T) {
	f := workflowProbe(t, "yes", "yes")
	calls := 0
	f.w.Records = withinFunc(func(ctx context.Context, tenant, user string, fn func(*records.Tx) error) error {
		var lease time.Time
		must(t, f.pool.QueryRow(ctx, "SELECT min(lease_until) FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND state='running'", tenant).Scan(&lease))
		if !lease.Equal(f.now.Add(f.w.leaseDuration())) {
			t.Fatalf("item %d lease %s at %s", calls, lease, f.now)
		}
		calls++
		f.now = f.now.Add(f.w.leaseDuration() / 2)
		return f.Within(ctx, tenant, user, fn)
	})
	f.turn(true)
	f.tasks(3, "workflow")
}

func TestWorkflowClaimMix(t *testing.T) {
	f := workflowProbe(t)
	f.sql(`INSERT INTO sc_flow.scheduled_items(tenant_id,id,kind,definition_id,version_id,path_name,record_id,run_as,due_at)
 SELECT tenant_id,lpad(n::text,18,'0'),kind,definition_id,version_id,path_name,lpad(n::text,18,'0'),run_as,due_at FROM sc_flow.scheduled_items CROSS JOIN generate_series(1,201)n WHERE tenant_id=$1`)
	f.seed("flow")
	f.seed("second flow")
	f.sql("UPDATE sc_flow.scheduled_items SET path_name=id WHERE tenant_id=$1 AND kind='path'")
	groups, _, err := f.w.claim(t.Context(), f.tenant, "mix")
	must(t, err)
	var workflows, flows int
	for _, g := range groups {
		if g.key.kind == "workflow" {
			workflows++
		} else {
			flows++
		}
	}
	if workflows != 200 || flows != 2 || groups[0].key.kind == groups[1].key.kind {
		t.Fatalf("workflow=%d flows=%d first two=%s,%s", workflows, flows, groups[0].key.kind, groups[1].key.kind)
	}
}

func TestWorkflowActionNoRows(t *testing.T) {
	f := workflowProbe(t)
	f.w.Records = withinFunc(func(ctx context.Context, tenant, user string, fn func(*records.Tx) error) error {
		return f.Within(ctx, tenant, user, func(tx *records.Tx) error {
			if err := fn(tx); err != nil {
				return err
			}
			return pgx.ErrNoRows
		})
	})
	_, err := f.w.RunOnce(t.Context())
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("action error = %v", err)
	}
}

func TestWorkflowItemTransactionBoundsLocks(t *testing.T) {
	f := workflowProbe(t)
	f.w.Records = withinFunc(func(ctx context.Context, tenant, user string, fn func(*records.Tx) error) error {
		return f.Within(ctx, tenant, user, func(tx *records.Tx) error {
			if err := fn(tx); err != nil {
				return err
			}
			_, a := tx.Automation(ctx)
			var setting string
			must(t, a.FlowTx().QueryRow(ctx, "SHOW lock_timeout").Scan(&setting))
			if setting != "5s" {
				t.Errorf("lock_timeout = %s", setting)
			}
			return nil
		})
	})
	f.turn(true)
}

func TestWorkflowClaimSplitsBusyPath(t *testing.T) {
	flow := func(n int) pathGroup {
		return pathGroup{key: pathKey{kind: "path"}, items: make([]item, n)}
	}
	workflow := pathGroup{key: pathKey{kind: "workflow"}, items: make([]item, 1)}
	for _, c := range []struct {
		flows, workflows []pathGroup
		want             []int // items of each turn, negative for a workflow item
	}{
		{[]pathGroup{flow(450)}, []pathGroup{workflow, workflow, workflow, workflow}, []int{200, -1, 200, -1, 50, -1, -1}},
		{[]pathGroup{flow(450), flow(3)}, []pathGroup{workflow}, []int{200, -1, 250, 3}},
		{[]pathGroup{flow(450)}, nil, []int{450}},
	} {
		var got []int
		for _, g := range mixGroups(c.flows, c.workflows) {
			n := len(g.items)
			if g.key.kind == "workflow" {
				n = -n
			}
			got = append(got, n)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("turns = %v, want %v", got, c.want)
		}
	}
}

// An item that runs out of reclaims leaves no failed row beside the item that
// replaced it.
func TestWorkflowClaimExhaustedReplaced(t *testing.T) {
	const twin = `INSERT INTO sc_flow.scheduled_items(tenant_id,id,kind,definition_id,version_id,path_name,record_id,run_as,due_at)
 SELECT tenant_id,'0SI00000000FRESHAA',kind,definition_id,version_id,path_name,record_id,run_as,$2 FROM sc_flow.scheduled_items WHERE tenant_id=$1`
	t.Run("claim", func(t *testing.T) {
		f := workflowProbe(t)
		f.sql("UPDATE sc_flow.scheduled_items SET state='running',lease_owner='gone',lease_until=$2,reclaims=$3 WHERE tenant_id=$1", f.now, MaxReclaims)
		f.sql(twin, f.now.Add(time.Hour))
		_, _, err := f.w.claim(t.Context(), f.tenant, "claim")
		must(t, err)
		f.count("", 1)
		f.count("pending", 1)
	})
	t.Run("release", func(t *testing.T) {
		f := workflowProbe(t)
		f.sql("UPDATE sc_flow.scheduled_items SET reclaims=$2 WHERE tenant_id=$1", MaxReclaims)
		groups, _, err := f.w.claim(t.Context(), f.tenant, "release")
		must(t, err)
		f.sql(twin, f.now.Add(time.Hour))
		must(t, f.w.scoped(t.Context(), f.tenant, func(tx pgx.Tx) error {
			return releaseItems(t.Context(), tx, f.tenant, "release", groups[0].items, errors.New("storage"), f.now)
		}))
		f.count("", 1)
		f.count("pending", 1)
	})
}

// A record someone else holds costs its item a retry; the next item runs.
func TestWorkflowItemLockedRecordRetries(t *testing.T) {
	f := workflowProbe(t, "yes")
	ctx := t.Context()
	var id, record string
	must(t, f.pool.QueryRow(ctx, "SELECT id,record_id FROM sc_flow.scheduled_items WHERE tenant_id=$1 ORDER BY id COLLATE \"C\" LIMIT 1", f.tenant).Scan(&id, &record))
	f.use(func(tx *records.Tx) error {
		_, a := tx.Automation(ctx)
		o, err := a.Object("Account")
		if err != nil {
			return err
		}
		if _, err = a.FlowTx().Exec(ctx, "SELECT FROM "+o.TableSQL()+" WHERE tenant_id=$1 AND id=$2 FOR UPDATE", f.tenant, record); err != nil {
			return err
		}
		f.turn(true)
		return nil
	})
	var state, msg string
	var attempts int
	must(t, f.pool.QueryRow(ctx, "SELECT state,attempts,last_error FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND id=$2", f.tenant, id).Scan(&state, &attempts, &msg))
	if state != "pending" || attempts != 1 || !strings.HasPrefix(msg, "UNABLE_TO_LOCK_ROW") {
		t.Fatal(state, attempts, msg)
	}
	f.tasks(1, "workflow")
}
