package schedule

import (
	"context"
	"strings"
	"testing"
	"time"

	"salescompel/internal/records"
)

func TestSchedulerUnsupportedGroup(t *testing.T) {
	f := probe(t, timed, taskStep)
	f.activateNamed("Other", timed, taskStep)
	f.seed("both")
	f.sql("UPDATE sc_catalog.flow_versions SET content=convert_to('<Flow><unsupported/></Flow>','UTF8') WHERE tenant_id=$1 AND definition_id=(SELECT id FROM sc_catalog.flow_definitions WHERE tenant_id=$1 AND api_name='Other')")
	f.turn(true)
	f.tasks(1, "both")
	f.checkGroupFault("active flow")
	f.now = f.now.Add(15 * time.Minute)
	f.sql("UPDATE sc_flow.scheduled_items SET attempts=5 WHERE tenant_id=$1")
	f.turn(true)
	f.count("failed", 1)
	f.wantStartFailure("scheduled-path", "active flow")
}
func TestSchedulerUnavailablePrincipal(t *testing.T) {
	f := probe(t, timed, taskStep)
	f.seed("one")
	f.sql("UPDATE sc_setup.users SET is_active=false WHERE tenant_id=$1 AND id=$2", f.user)
	f.turn(true)
	f.checkGroupFault("deployer")
}
func (f *fixture) checkGroupFault(detail string) {
	f.t.Helper()
	var msg string
	var due time.Time
	must(f.t, f.pool.QueryRow(f.t.Context(), "SELECT last_error,due_at FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND state='pending' AND attempts=1 AND lease_owner IS NULL", f.tenant).Scan(&msg, &due))
	if !strings.HasPrefix(msg, "CANNOT_EXECUTE_FLOW_TRIGGER:") || !strings.Contains(msg, detail) || !due.Equal(f.now.Add(15*time.Minute)) {
		f.t.Fatal(msg, due)
	}
}
func TestSchedulerRenewsQueuedBatches(t *testing.T) {
	f := probe(t, timed+"<maxBatchSize>1</maxBatchSize>", taskStep)
	f.seed("a", "b", "c")
	second := f.w
	f.w.Records = withinFunc(func(ctx context.Context, tenant, user string, run func(*records.Tx) error) error {
		f.now = f.now.Add(70 * time.Second)
		did, err := second.RunOnce(ctx)
		if did {
			t.Fatal("another worker reclaimed waiting items")
		}
		if err != nil {
			return err
		}
		return f.Within(ctx, tenant, user, run)
	})
	f.turn(true)
	f.tasks(3, "")
}

func (f *fixture) wantStartFailure(source, reason string) {
	f.t.Helper()
	var total, matching int
	must(f.t, f.pool.QueryRow(f.t.Context(), `SELECT count(*),count(*) FILTER(WHERE source=$2 AND element='' AND element_kind='' AND strpos(message,$3)>0) FROM sc_flow.interview_failures WHERE tenant_id=$1`, f.tenant, source, reason).Scan(&total, &matching))
	if total != 1 || matching != 1 {
		f.t.Fatal(total, matching, source, reason)
	}
}

func TestSchedulerStartFailureAfterEarlierRetry(t *testing.T) {
	f := probe(t, timed, taskStep)
	f.seed("first", "second")
	f.sql("UPDATE sc_flow.scheduled_items SET attempts=1 WHERE tenant_id=$1")
	f.sql("UPDATE sc_setup.users SET is_active=false WHERE tenant_id=$1 AND id=$2", f.user)
	f.turn(true)
	f.now = f.now.Add(30 * time.Minute)
	f.turn(true)
	var total, records int
	must(t, f.pool.QueryRow(t.Context(), `SELECT count(*),count(DISTINCT record_id) FROM sc_flow.interview_failures
WHERE tenant_id=$1 AND source='scheduled-path' AND element='' AND element_kind='' AND message LIKE '%deployer%'`, f.tenant).Scan(&total, &records))
	if total != 2 || records != 2 {
		t.Fatal(total, records)
	}
}
