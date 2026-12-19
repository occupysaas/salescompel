package schedule

import (
	"context"
	"strings"
	"testing"
	"time"

	"salescompel/internal/records"
)

func workflowProbe(t *testing.T, more ...string) *fixture {
	f := probe(t, timed, taskStep)
	f.seed(append([]string{"yes"}, more...)...)
	f.sql(`INSERT INTO sc_setup.workflow_rules VALUES($1,'01Q000000000001AAA','Account','Later',0,true,true,'onCreateOrTriggeringUpdate','','Name = "yes"','[]',$2,'')`, f.user)
	f.sql(`INSERT INTO sc_setup.workflow_time_triggers VALUES($1,'01Q000000000001AAA','0WT000000000001AAA',0,1,'Days','')`)
	f.sql(`INSERT INTO sc_setup.workflow_actions VALUES($1,'Account','Task','Call','{"Subject":"workflow","AssignedToType":"owner"}','')`)
	f.sql(`INSERT INTO sc_setup.workflow_action_refs VALUES($1,'01Q000000000001AAA','0WT000000000001AAA',0,'Task','Call')`)
	f.sql(`UPDATE sc_flow.scheduled_items SET kind='workflow',definition_id='01Q000000000001AAA',path_name='0WT000000000001AAA',version_id='' WHERE tenant_id=$1`)
	return f
}

func TestWorkflowItemRuns(t *testing.T) {
	f := workflowProbe(t)
	f.sql("UPDATE sc_flow.scheduled_items SET run_as='' WHERE tenant_id=$1")
	f.turn(true)
	f.tasks(1, "workflow")
	f.count("", 0)
}
func TestWorkflowItemDeactivatedRuleRuns(t *testing.T) {
	f := workflowProbe(t)
	f.sql("UPDATE sc_setup.workflow_rules SET active=false WHERE tenant_id=$1")
	f.turn(true)
	f.tasks(1, "workflow")
}
func TestWorkflowItemGone(t *testing.T) {
	for _, q := range []string{"DELETE FROM sc_setup.workflow_rules", "DELETE FROM sc_setup.workflow_time_triggers", "UPDATE sc_flow.scheduled_items SET record_id='001000000000000AAA'"} {
		t.Run(q, func(t *testing.T) {
			f := workflowProbe(t)
			f.sql(q + " WHERE tenant_id=$1")
			f.turn(true)
			f.tasks(0, "")
			f.count("", 0)
		})
	}
}
func TestWorkflowItemRecheckedAtRun(t *testing.T) {
	t.Run("record edit after claim", func(t *testing.T) {
		f := workflowProbe(t)
		groups, _, err := f.w.claim(t.Context(), f.tenant, "claimed")
		must(t, err)
		g := groups[0]
		f.use(func(tx *records.Tx) error {
			return tx.Update(t.Context(), "Account", g.items[0].record, map[string]any{"Name": "no"})
		})
		must(t, f.w.runWorkflowGuarded(t.Context(), f.tenant, "claimed", g.key, g.items[0]))
		f.tasks(0, "")
		f.count("", 0)
	})
	t.Run("criteria", func(t *testing.T) {
		f := workflowProbe(t)
		f.sql(`UPDATE sc_setup.workflow_rules SET formula='Name = "no"' WHERE tenant_id=$1`)
		f.turn(true)
		f.tasks(0, "")
		f.count("", 0)
	})
	t.Run("date", func(t *testing.T) {
		f := workflowProbe(t)
		f.now = time.Unix(0, 0)
		f.sql("UPDATE sc_setup.workflow_time_triggers SET field='CreatedDate' WHERE tenant_id=$1")
		f.sql("UPDATE sc_flow.scheduled_items SET attempts=2,due_at=$2 WHERE tenant_id=$1", f.now)
		f.turn(true)
		f.tasks(0, "")
		var due time.Time
		must(t, f.pool.QueryRow(t.Context(), "SELECT due_at FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND attempts=0 AND state='pending' AND lease_owner IS NULL", f.tenant).Scan(&due))
		if !due.After(f.now) {
			t.Fatal(due)
		}
	})
}
func TestWorkflowItemUserGone(t *testing.T) {
	f := workflowProbe(t)
	f.sql("UPDATE sc_setup.users SET is_active=false WHERE tenant_id=$1")
	for i := 0; i < 5; i++ {
		f.turn(true)
		f.count("pending", 1)
		var due time.Time
		must(t, f.pool.QueryRow(t.Context(), "SELECT due_at FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND attempts=$2", f.tenant, i+1).Scan(&due))
		f.now = f.now.Add((15 * time.Minute) << i)
		if !due.Equal(f.now) {
			t.Fatalf("retry %d due %s, want %s", i+1, due, f.now)
		}
	}
	f.turn(true)
	if msg := f.lastError("state='failed'"); msg != "WORKFLOW_ERROR: Neither the queued user nor the workflow rule deployer is available" {
		t.Fatal(msg)
	}
	f.count("failed", 1)
}
func TestWorkflowItemRetriesThenFails(t *testing.T) {
	f := workflowProbe(t)
	f.sql(`INSERT INTO sc_setup.workflow_action_refs VALUES($1,'01Q000000000001AAA','0WT000000000001AAA',1,'Task','Bad')`)
	f.sql(`INSERT INTO sc_setup.workflow_actions SELECT tenant_id,sobject_type,kind,'Bad',payload,source FROM sc_setup.workflow_actions WHERE tenant_id=$1`)
	f.sql(`UPDATE sc_setup.workflow_actions SET payload='{"Subject":"workflow","AssignedToType":"user","AssignedTo":"missing"}' WHERE tenant_id=$1 AND name='Bad'`)
	for i := 0; i < 6; i++ {
		f.turn(true)
		if i < 5 {
			f.count("pending", 1)
			f.now = f.now.Add((15 * time.Minute) << i)
		}
	}
	f.count("failed", 1)
	var msg string
	must(t, f.pool.QueryRow(t.Context(), "SELECT last_error FROM sc_flow.scheduled_items WHERE tenant_id=$1", f.tenant).Scan(&msg))
	f.tasks(0, "") // The first task also rolls back on every attempt.
	if !strings.Contains(msg, "INVALID_CROSS_REFERENCE_KEY") {
		t.Fatal(msg)
	}
}
func TestWorkflowItemTwoWorkersRunOnce(t *testing.T) {
	f := workflowProbe(t)
	other := f.w
	entered, release := make(chan struct{}), make(chan struct{})
	f.w.Records = withinFunc(func(ctx context.Context, tenant, user string, fn func(*records.Tx) error) error {
		close(entered)
		<-release
		return f.Within(ctx, tenant, user, fn)
	})
	done := make(chan error, 1)
	go func() { _, err := f.w.RunOnce(t.Context()); done <- err }()
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("first worker finished before action: %v", err)
	}
	did, err := other.RunOnce(t.Context())
	close(release)
	must(t, <-done)
	must(t, err)
	if did {
		t.Fatal("second worker claimed the first worker's item")
	}
	f.tasks(1, "workflow")
	f.count("", 0)
}

func TestWorkflowItemPanicIsolated(t *testing.T) {
	f := workflowProbe(t, "yes")
	first := true
	f.w.Records = withinFunc(func(ctx context.Context, tenant, user string, fn func(*records.Tx) error) error {
		if first {
			first = false
			return f.Within(ctx, tenant, user, func(*records.Tx) error { panic("injected workflow panic") })
		}
		return f.Within(ctx, tenant, user, fn)
	})
	f.turn(true)
	f.tasks(1, "workflow")
	f.count("pending", 1)
	if msg := f.lastError("attempts=1"); !strings.Contains(msg, "injected workflow panic") {
		t.Fatal(msg)
	}
}
func TestWorkflowItemFormulaFault(t *testing.T) {
	f := workflowProbe(t)
	f.sql(`UPDATE sc_setup.workflow_rules SET formula='1 / (LEN(Name) - 3) > 0' WHERE tenant_id=$1`)
	f.turn(true)
	f.tasks(0, "")
	if msg := f.lastError("attempts=1"); !strings.Contains(msg, "formula") {
		t.Fatal(msg)
	}
}
func TestWorkflowItemReclaimedDuringRun(t *testing.T) {
	f := workflowProbe(t)
	other := f.w
	f.w.Records = withinFunc(func(ctx context.Context, tenant, user string, fn func(*records.Tx) error) error {
		f.now = f.now.Add(f.w.leaseDuration())
		did, err := other.RunOnce(ctx)
		must(t, err)
		if !did {
			t.Fatal("expired lease was not reclaimed")
		}
		return f.Within(ctx, tenant, user, fn)
	})
	f.turn(true)
	f.tasks(1, "workflow")
	f.count("", 0)
}
