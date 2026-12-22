package outbox

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/recordid"
)

// A list email is deleted with its people once it is older than listKeep and
// nobody waits for delivery (D80-20). A list with a pending or queued person,
// or one that an outbox row still names, stays; so do newer lists and another
// tenant's.
func TestListPrune(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	a, b := f.tenant("a"), f.tenant("b")
	old := f.now.Add(-listKeep - time.Minute)
	stored := func(tenant string, created time.Time, statuses ...string) string {
		t.Helper()
		list := f.list(tenant)
		_, err := f.admin.Exec(ctx, "UPDATE sc_flow.list_emails SET created_at=$3 WHERE tenant_id=$1 AND id=$2", tenant, list, created)
		must(t, err)
		for _, status := range statuses {
			person, err := recordid.New("003")
			must(t, err)
			_, err = f.admin.Exec(ctx, `INSERT INTO sc_flow.list_email_recipients(tenant_id,list_email_id,person_id,status,due_at,updated_at)
 VALUES($1,$2,$3,$4,$5,$5)`, tenant, list, person, status, created)
			must(t, err)
		}
		return list
	}
	finished := stored(a, old, "sent", "skipped", "failed", "unknown")
	empty := stored(a, old)
	pending := stored(a, old, "sent", "pending")
	queued := stored(a, old, "queued")
	named := stored(a, old, "failed")
	id, err := recordid.New("0EO")
	must(t, err)
	_, err = f.admin.Exec(ctx, `INSERT INTO sc_flow.email_outbox(tenant_id,id,kind,state,recipients,person_id,list_email_id,due_at,created_at,updated_at)
 VALUES($1,$2,'list','failed',1,'003000000000071AAA',$3,$4,$4,$5)`, a, id, named, old, f.now.Add(-time.Hour))
	must(t, err)
	fresh := stored(a, f.now.Add(-listKeep+time.Minute), "sent")
	other := stored(b, old, "sent")

	w := f.worker("w")
	must(t, w.scoped(ctx, a, func(tx pgx.Tx) error { return prune(ctx, tx, a, f.now) }))

	count := func(sql, tenant, list string) int {
		t.Helper()
		var n int
		must(t, f.admin.QueryRow(ctx, sql, tenant, list).Scan(&n))
		return n
	}
	for _, c := range []struct {
		name, tenant, list string
		kept               bool
	}{
		{"finished", a, finished, false}, {"without people", a, empty, false}, {"a pending person", a, pending, true},
		{"a queued person", a, queued, true}, {"named by an outbox row", a, named, true}, {"newer", a, fresh, true}, {"another tenant's", b, other, true},
	} {
		if n := count("SELECT count(*)::int FROM sc_flow.list_emails WHERE tenant_id=$1 AND id=$2", c.tenant, c.list); (n == 1) != c.kept {
			t.Errorf("%s list: %d left, kept %v", c.name, n, c.kept)
		}
	}
	if n := count("SELECT count(*)::int FROM sc_flow.list_email_recipients WHERE tenant_id=$1 AND list_email_id=$2", a, finished); n != 0 {
		t.Errorf("%d people of the deleted list are left", n)
	}
	if n := count("SELECT count(*)::int FROM sc_flow.list_email_recipients WHERE tenant_id=$1 AND list_email_id=$2", a, pending); n != 2 {
		t.Errorf("%d people of the kept list are left, want 2", n)
	}
}
