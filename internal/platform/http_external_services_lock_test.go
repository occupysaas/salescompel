package platform

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/metadata"
)

// Tests of how an External Services Setup write reaches the catalog: as a
// deploy the metadata worker applies (D105-16), after a conversion that
// runs with no transaction, connection or catalog lock of the runtime.

// revisions returns the tenant's catalog and setup revisions.
func (c *svcFixture) revisions() [2]int {
	c.t.Helper()
	return [2]int{c.count("SELECT revision::int FROM sc_catalog.revisions WHERE tenant_id=$1"),
		c.count("SELECT revision::int FROM sc_setup.revisions WHERE tenant_id=$1")}
}

// TestExternalServiceSetupWithoutWorker: with no metadata worker a write
// gives up with a 503, and nothing is stored or bumped.
func TestExternalServiceSetupWithoutWorker(t *testing.T) {
	c := newSvcFixture(t, false)
	previous := ruleDeployWait
	ruleDeployWait = 300 * time.Millisecond
	t.Cleanup(func() { ruleDeployWait = previous })
	before := c.revisions()
	c.fail("POST", "externalServices", createOrders(), 503, "SERVER_UNAVAILABLE")
	if l := c.list(); len(l) != 0 {
		t.Errorf("%d registrations stored", len(l))
	}
	if after := c.revisions(); after != before {
		t.Errorf("revisions %v, want %v", after, before)
	}
}

// recordsLogin is the login of the runtime's records pool.
func recordsLogin(t *testing.T) string {
	t.Helper()
	u, err := url.Parse(limitedURLs(t)[0])
	if err != nil {
		t.Fatal(err)
	}
	return u.User.Username()
}

// TestSetupConvertsOutsideTransaction: while a write or a validate converts
// its schema, the runtime's pool lends no connection, and none of its
// backends holds the catalog lock.
func TestSetupConvertsOutsideTransaction(t *testing.T) {
	c := newSvcFixture(t, true)
	ctx := context.Background()
	login := recordsLogin(t)
	calls := 0
	externalServiceConvertHook = func() {
		calls++
		if n := c.rt.pool.Stat().AcquiredConns(); n != 0 {
			t.Errorf("%d runtime connections acquired during the conversion", n)
		}
		var pids []int32
		for _, conn := range c.rt.pool.AcquireAllIdle(ctx) {
			pids = append(pids, int32(conn.Conn().PgConn().PID()))
			conn.Release()
		}
		var held int
		if err := c.f.s.pool.QueryRow(ctx, `SELECT count(*)::int FROM pg_locks l JOIN pg_stat_activity a ON a.pid=l.pid
 WHERE l.locktype='advisory' AND l.objid=739102 AND a.usename=$1 AND l.pid=ANY($2::int[])`, login, pids).Scan(&held); err != nil {
			t.Errorf("pg_locks: %v", err)
		} else if held != 0 {
			t.Errorf("%d catalog locks held by the runtime's backends during the conversion", held)
		}
	}
	t.Cleanup(func() { externalServiceConvertHook = nil })
	c.do("POST", "externalServices", createOrders(), 201)
	if calls != 1 {
		t.Errorf("the write's conversion ran %d times, want 1", calls)
	}
	check := createOrders()
	check["name"] = "OrdersCheck"
	if got := c.do("POST", "externalServices/validate", check, 200); got["valid"] != true {
		t.Errorf("validate: valid %v errors %v", got["valid"], errorCodes(got))
	}
	if calls != 2 {
		t.Errorf("the conversions ran %d times after the validate, want 2", calls)
	}
}

// snapshotHas reports whether a catalog snapshot loaded now holds the
// registration key (extsvc.FoldName).
func (c *svcFixture) snapshotHas(key string) bool {
	c.t.Helper()
	var ok bool
	err := scopedTx(c.f.s.pool, c.f.tenant, func(tx pgx.Tx) error {
		snap, err := metadata.LoadSnapshot(context.Background(), tx, c.f.tenant)
		_, ok = snap.ExternalServices[key]
		return err
	})
	if err != nil {
		c.t.Fatal(err)
	}
	return ok
}

// TestExternalServiceSetupRevisions: a create, an update and a delete each
// raise both revisions, and the snapshot follows. An update that changes
// nothing leaves the setup revision; the deploy bumps the catalog revision
// whatever it applies (metadeploy apply), so that one is not checked.
func TestExternalServiceSetupRevisions(t *testing.T) {
	c := newSvcFixture(t, true)
	step := func(what string, fn func()) {
		t.Helper()
		before := c.revisions()
		fn()
		if after := c.revisions(); after[0] <= before[0] || after[1] <= before[1] {
			t.Errorf("%s: revisions %v, want both above %v", what, after, before)
		}
	}
	step("create", func() { c.do("POST", "externalServices", createOrders(), 201) })
	if !c.snapshotHas("orders") {
		t.Errorf("the snapshot lacks Orders after the create")
	}
	relabel := map[string]any{"label": "Orders 2"}
	step("update", func() { c.do("PATCH", "externalServices/Orders", relabel, 200) })
	before := c.revisions()
	c.do("PATCH", "externalServices/Orders", relabel, 200)
	if after := c.revisions(); after[1] != before[1] {
		t.Errorf("an unchanged update raised the setup revision: %v, want %v", after, before)
	}
	step("delete", func() { c.do("DELETE", "externalServices/Orders", "", 204) })
	if c.snapshotHas("orders") {
		t.Errorf("the snapshot holds Orders after the delete")
	}
}

const usesOrdersFlow = `<Flow><label>Uses Orders</label><processType>AutoLaunchedFlow</processType>` +
	`<start><connector><targetReference>Call1</targetReference></connector></start>` +
	`<actionCalls><name>Call1</name><actionName>Orders.getA</actionName><actionType>externalService</actionType></actionCalls></Flow>`

// TestExternalServiceSetupDeleteInUse: a registration a flow uses, and a
// Named Credential a registration names, are not deleted.
func TestExternalServiceSetupDeleteInUse(t *testing.T) {
	c := newSvcFixture(t, true)
	c.do("POST", "externalServices", createOrders(), 201)
	seedAction(t, c.f.readFixture, "UsesOrders", usesOrdersFlow, false)
	if msg := c.fail("DELETE", "externalServices/Orders", "", 400, "INVALID_FIELD"); !strings.Contains(msg, "UsesOrders") {
		t.Errorf("delete in use: %q does not name the flow", svcText(msg))
	}
	if msg := c.fail("DELETE", "namedCredentials/Svc", "", 400, "DELETE_FAILED"); !strings.Contains(msg, "Orders") {
		t.Errorf("Named Credential delete: %q does not name the registration", svcText(msg))
	}
	c.do("GET", "externalServices/Orders", "", 200)
}

// TestExternalServiceDownloads: the source comes back byte for byte in its
// own format, the document as JSON, both as attachments. These answers are
// the documents, so they are not kept for the marker check.
func TestExternalServiceDownloads(t *testing.T) {
	c := newSvcFixture(t, true)
	c.do("POST", "externalServices", map[string]any{"name": "OrdersYaml", "label": "Y", "namedCredential": "Svc", "schema": ordersYAML}, 201)
	w := bodyValidationRequest(t, c.f.h, "GET", externalServicesPath+"/ordersyaml/source", "", c.f.token)
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/yaml" ||
		w.Header().Get("Content-Disposition") != `attachment; filename="OrdersYaml.yaml"` ||
		w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Body.String() != ordersYAML {
		t.Errorf("source: %d %v", w.Code, w.Header())
	}
	w = bodyValidationRequest(t, c.f.h, "GET", externalServicesPath+"/OrdersYaml/document", "", c.f.token)
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/json" ||
		w.Header().Get("Content-Disposition") != `attachment; filename="OrdersYaml.json"` || !strings.HasPrefix(w.Body.String(), "{") {
		t.Errorf("document: %d %v", w.Code, w.Header())
	}
	c.fail("GET", "externalServices/Missing/source", "", 404, "NOT_FOUND")
}
