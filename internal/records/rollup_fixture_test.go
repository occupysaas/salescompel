package records

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/policy/policytest"
)

// rollupDB is a committed test tenant for the roll-up tests, built on binDB:
// each step runs in its own transaction, as a request would.
type rollupDB struct{ *binDB }

func newRollupDB(t *testing.T) *rollupDB {
	t.Helper()
	return &rollupDB{newBinDB(t)}
}

// rollupStages are the detail's picklist values.
var rollupStages = []metadata.PicklistValue{{Value: "Open", Label: "Open", Active: true}, {Value: "Won", Label: "Won", Active: true}, {Value: "Lost", Label: "Lost", Active: true}}

// masterDetail creates a custom master object and a custom detail object
// whose Master__c is a master-detail field to it, with one field of each
// kind a roll-up summarizes or filters on, then reloads the catalog.
// Amount__c is Number(18,0), Price__c Currency(16,2), Rate__c
// Percent(5,2), Day__c Date, At__c DateTime, Note__c Text, Stage__c
// Picklist and Flag__c Checkbox.
func (r *rollupDB) masterDetail(master, detail string, extra ...metadata.FieldInput) {
	r.t.Helper()
	r.customObjects([]string{master, detail}, append(detailInputs(master, detail, false), extra...))
}

// movable is masterDetail with a reparentable Master__c.
func (r *rollupDB) movable(master, detail string, extra ...metadata.FieldInput) {
	r.t.Helper()
	r.customObjects([]string{master, detail}, append(detailInputs(master, detail, true), extra...))
}

// detailInputs are the detail fields masterDetail describes, for a master
// that may be a standard object.
func detailInputs(master, detail string, reparentable bool) []metadata.FieldInput {
	return []metadata.FieldInput{
		{Object: detail, Name: "Master__c", Label: "Master", Type: "MasterDetail", ReferenceTo: master, Reparentable: reparentable},
		{Object: detail, Name: "Amount__c", Label: "Amount", Type: "Number", Precision: 18, Scale: 0},
		{Object: detail, Name: "Price__c", Label: "Price", Type: "Currency", Precision: 16, Scale: 2},
		{Object: detail, Name: "Rate__c", Label: "Rate", Type: "Percent", Precision: 5, Scale: 2},
		{Object: detail, Name: "Day__c", Label: "Day", Type: "Date"},
		{Object: detail, Name: "At__c", Label: "At", Type: "DateTime"},
		{Object: detail, Name: "Note__c", Label: "Note", Type: "Text", Length: 40},
		{Object: detail, Name: "Stage__c", Label: "Stage", Type: "Picklist", Values: rollupStages},
		{Object: detail, Name: "Flag__c", Label: "Flag", Type: "Checkbox"},
	}
}

// rollupInput is the request for a roll-up field name on master over
// detail's Master__c.
func rollupInput(master, name, detail, op, field string, filters ...metadata.SummaryFilter) metadata.FieldInput {
	return metadata.FieldInput{Object: master, Name: name, Label: strings.TrimSuffix(name, "__c"), Type: "RollupSummary",
		Summary: &metadata.Summary{Detail: detail, ForeignKey: "Master__c", Operation: op, Field: field, Filters: filters}}
}

// rollups creates roll-up fields and reloads the catalog.
func (r *rollupDB) rollups(inputs ...metadata.FieldInput) {
	r.t.Helper()
	r.customObjects(nil, inputs)
}

// field returns a field of object from the current catalog.
func (r *rollupDB) field(object, name string) metadata.Field {
	r.t.Helper()
	f, err := r.p.Catalog.Field(object, name)
	if err != nil {
		r.t.Fatal(object, name, err)
	}
	return f
}

// fields returns several fields of object.
func (r *rollupDB) fields(object string, names ...string) []metadata.Field {
	r.t.Helper()
	out := make([]metadata.Field, 0, len(names))
	for _, name := range names {
		out = append(out, r.field(object, name))
	}
	return out
}

// detailRow creates a detail row under master with the given values.
func (r *rollupDB) detailRow(detail, master string, data map[string]any) string {
	r.t.Helper()
	if data == nil {
		data = map[string]any{}
	}
	return r.create(detail, with(data, "Name", "d", "Master__c", master))
}

// value reads object.field of id as text, nil for NULL, through the owner pool.
func (r *rollupDB) value(object, field, id string) *string {
	r.t.Helper()
	f := r.field(object, field)
	var v *string
	if err := r.pool.QueryRow(r.ctx, "SELECT "+pgx.Identifier{f.Column}.Sanitize()+"::text FROM "+r.object(object).TableSQL()+
		" WHERE tenant_id=$1 AND id=$2", r.p.Tenant, id).Scan(&v); err != nil {
		r.t.Fatal(object, field, id, err)
	}
	return v
}

// setStored writes numeric values straight into fields of id, through the
// owner pool, as a drift that only a calculation puts right.
func (r *rollupDB) setStored(object, id string, values map[string]string) {
	r.t.Helper()
	sets, args := []string{}, []any{r.p.Tenant, id}
	for name, v := range values {
		args = append(args, v)
		sets = append(sets, pgx.Identifier{r.field(object, name).Column}.Sanitize()+"=$"+strconv.Itoa(len(args))+"::numeric")
	}
	if _, err := r.pool.Exec(r.ctx, "UPDATE "+r.object(object).TableSQL()+" SET "+strings.Join(sets, ",")+" WHERE tenant_id=$1 AND id=$2", args...); err != nil {
		r.t.Fatal(object, id, err)
	}
}

// textOf reads object.field of id as text; NULL reads as "NULL".
func (r *rollupDB) textOf(object, field, id string) string {
	r.t.Helper()
	if v := r.value(object, field, id); v != nil {
		return *v
	}
	return "NULL"
}

// calculate locks the master ids and calculates the named roll-ups of
// master in one transaction as p, which commits only when both succeed.
func (r *rollupDB) calculate(p Principal, master string, names []string, ids ...string) error {
	r.t.Helper()
	rollups := r.fields(master, names...)
	return r.attempt(func(db database) error {
		if err := lockRollupMasters(r.ctx, db, p, map[string][]string{master: ids}, nil); err != nil {
			return err
		}
		return calculateRollups(r.ctx, db, p, r.object(master), rollups, ids)
	})
}

// mustCalculate is calculate that fails the test on an error.
func (r *rollupDB) mustCalculate(p Principal, master string, names []string, ids ...string) {
	r.t.Helper()
	if err := r.calculate(p, master, names, ids...); err != nil {
		r.t.Fatal("calculate", master, names, err)
	}
}

// batch runs one RollupBatch in its own committed transaction.
func (r *rollupDB) batch(master, field, after string, limit int) (string, bool) {
	r.t.Helper()
	var last string
	var done bool
	r.do(func(db database) {
		tx := Bind(db.(pgx.Tx), policy.ExecutionContext{Principal: r.p, APIVersion: "65.0", PrivilegeMode: "user", SharingMode: "tenant"}, *r.p.Catalog)
		var err error
		if last, done, err = tx.RollupBatch(r.ctx, master, field, after, limit); err != nil {
			r.t.Fatal("RollupBatch", err)
		}
	})
	return last, done
}

// The race tests wait with a deadline that only a hang reaches; no test
// measures how long anything took.
const rollupRaceDeadline = 30 * time.Second

// openTx begins a transaction in r's tenant for the test's own side of a
// race, used from the test goroutine only. Cleanup rolls it back.
func (r *rollupDB) openTx() pgx.Tx {
	r.t.Helper()
	tx, err := r.pool.Begin(r.ctx)
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	if _, err = tx.Exec(r.ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", r.p.Tenant); err != nil {
		r.t.Fatal(err)
	}
	return tx
}

// holdRow locks one row of object FOR NO KEY UPDATE, or FOR UPDATE when
// strong, in a transaction of its own, and returns that transaction.
func (r *rollupDB) holdRow(object, id string, strong bool) pgx.Tx {
	r.t.Helper()
	tx := r.openTx()
	mode := " FOR NO KEY UPDATE"
	if strong {
		mode = " FOR UPDATE"
	}
	if _, err := tx.Exec(r.ctx, "SELECT id FROM "+r.object(object).TableSQL()+" WHERE tenant_id=$1 AND id=$2"+mode, r.p.Tenant, id); err != nil {
		r.t.Fatal(err)
	}
	return tx
}

// goTx runs fn in a goroutine, in a transaction of r's tenant that commits
// when fn succeeds, and returns the transaction's backend pid and the result.
// The goroutine never fails the test itself; its context ends after twice the
// deadline, so a hung call gives its connection back.
func (r *rollupDB) goTx(fn func(ctx context.Context, db database) error) (int, <-chan error) {
	r.t.Helper()
	ctx, cancel := context.WithTimeout(r.ctx, 2*rollupRaceDeadline)
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		cancel()
		r.t.Fatal(err)
	}
	var pid int
	if _, err = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", r.p.Tenant); err == nil {
		err = tx.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&pid)
	}
	if err != nil {
		_ = tx.Rollback(ctx)
		cancel()
		r.t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		defer cancel()
		err := fn(ctx, tx)
		if err == nil {
			err = tx.Commit(ctx)
		} else {
			_ = tx.Rollback(ctx)
		}
		done <- err
	}()
	return pid, done
}

// waitBlocked returns once the backend pid waits on a lock. It fails when the
// call finishes first or the deadline passes.
func (r *rollupDB) waitBlocked(pid int, done <-chan error) {
	r.t.Helper()
	deadline := time.Now().Add(rollupRaceDeadline)
	for time.Now().Before(deadline) {
		select {
		case err := <-done:
			r.t.Fatalf("the call finished before it waited on a lock: %v", err)
		default:
		}
		var waiting bool
		if err := r.pool.QueryRow(r.ctx, "SELECT EXISTS(SELECT FROM pg_stat_activity WHERE pid=$1 AND wait_event_type='Lock')", pid).Scan(&waiting); err != nil {
			r.t.Fatal(err)
		}
		if waiting {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	r.t.Fatal("the call never waited on a lock")
}

// awaitDone returns the result of a goTx call, failing the test when the
// deadline passes first.
func (r *rollupDB) awaitDone(done <-chan error) error {
	r.t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(rollupRaceDeadline):
		r.t.Fatal("the call did not finish")
	}
	return nil
}

// rollupOtherUser is tenant B's user in TestRollupWriteTenantIsolation.
// auditTenant's user id is fixed and user ids are unique across tenants, so a
// second tenant in one test needs its own.
const rollupOtherUser = "005000000000002AAA"

// otherTenant is a second committed tenant on r's pool, set up as
// auditTenant sets up the first, with rollupOtherUser as its user. A failed
// step rolls its transaction back, so the pool still closes.
func (r *rollupDB) otherTenant() *rollupDB {
	t := r.t
	t.Helper()
	ctx, pool := r.ctx, r.pool
	tenant := fmt.Sprintf("audit-b-%d", time.Now().UnixNano())
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "INSERT INTO tenants(id) VALUES($1)", tenant); err != nil {
		t.Fatal(err)
	}
	if _, err = metadata.SeedTenant(ctx, tx, tenant); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, "INSERT INTO public.users(id,tenant_id,username,username_canonical,password_hash,role) VALUES($1,$2,$3,$3,'','restricted')", rollupOtherUser, tenant, tenant+"@example.invalid"); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO sc_setup.users(id,tenant_id,username,username_canonical,last_name,alias,email,profile_id,time_zone_sid_key,locale_sid_key,language_locale_key,email_encoding_key)
		SELECT $1,$2,$3,$3,'User','user',$3,id,'America/Los_Angeles','en_US','en_US','UTF-8' FROM sc_setup.profiles WHERE tenant_id=$2 AND name='System Administrator'`,
		rollupOtherUser, tenant, tenant+"@example.invalid"); err != nil {
		t.Fatal(err)
	}
	catalog, err := metadata.Load(ctx, tx, tenant)
	if err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM tenants WHERE id=$1", tenant) })
	p := Principal{Tenant: tenant, User: rollupOtherUser, Catalog: &catalog, Perms: policytest.Admin()}
	return &rollupDB{&binDB{t, ctx, pool, p}}
}
