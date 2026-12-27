package platform

// The fixture of the REST callout driver tests (Plan 105 Task 26): a tenant
// with a token, a runtime store on the records and identity logins with a
// callout client that may reach only a TLS listener on 127.0.0.1, the
// Named Credential Svc pointing at it through a NoAuthentication External
// Credential whose one principal the user's profile may use, and the
// registration Echo, whose operation getEcho answers GET /echo/{id} with
// text.

import (
	"context"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/callout"
	"salescompel/internal/extsvc"
	"salescompel/internal/flow"
	"salescompel/internal/flow/run"
	"salescompel/internal/metadata"
	"salescompel/internal/openapi"
	"salescompel/internal/records"
)

// Credential rows of the fixture's tenant; primary keys include the tenant.
const (
	driverExternalID  = "0pt000000000026AAA"
	driverPrincipalID = "0pu000000000026AAA"
	driverNamedID     = "0XA000000000026AAA"
)

const echoDocument = `{"openapi":"3.0.3","info":{"title":"Echo","version":"1"},"paths":{"/echo/{id}":{"get":{"operationId":"getEcho",` +
	`"parameters":[{"name":"id","in":"path","required":true,"schema":{"type":"string"}}],` +
	`"responses":{"200":{"description":"ok","content":{"text/plain":{"schema":{"type":"string"}}}}}}}}}`

type flowCalloutFixture struct {
	readFixture
	rt *Store

	mu    sync.Mutex
	hits  []string // the paths the listener received
	onHit func(n int) error
	errs  []error // what onHit returned
}

func newFlowCalloutFixture(t *testing.T) *flowCalloutFixture {
	t.Helper()
	ctx := context.Background()
	c := &flowCalloutFixture{readFixture: newReadFixture(t)}
	urls := limitedURLs(t)
	rt, err := OpenRuntime(ctx, StoreConfig{urls[0], urls[1]})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)
	rt.SetCredentialKeys(testCredentialKeys(t))
	srv := httptest.NewUnstartedServer(http.HandlerFunc(c.serve))
	srv.StartTLS()
	t.Cleanup(srv.Close)
	allow, err := callout.ParseAllow("127.0.0.1/32")
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	rt.SetCalloutClient(&callout.Client{Policy: allow, Dialer: &net.Dialer{}, Now: time.Now, Roots: roots, Limits: callout.DefaultLimits()})
	c.rt, c.h = rt, NewHandler(rt, "")
	c.seedCredential(t, srv.URL)
	c.seedEcho(t)
	return c
}

// seedCredential writes Svc, its External Credential and the principal the
// user's profile may use.
func (c *flowCalloutFixture) seedCredential(t *testing.T, url string) {
	t.Helper()
	ctx := context.Background()
	err := scopedTx(c.s.pool, c.tenant, func(tx pgx.Tx) error {
		var set string
		if err := tx.QueryRow(ctx, `SELECT p.permission_set_id FROM sc_setup.users u JOIN sc_setup.profiles p ON p.tenant_id=u.tenant_id AND p.id=u.profile_id
 WHERE u.tenant_id=$1 AND u.id=$2`, c.tenant, c.user).Scan(&set); err != nil {
			return err
		}
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{"INSERT INTO sc_setup.external_credentials(id,tenant_id,name,label,protocol) VALUES($1,$2,'EchoExt','EchoExt','NoAuthentication')", []any{driverExternalID, c.tenant}},
			{"INSERT INTO sc_setup.external_credential_principals(id,tenant_id,credential_id,name,sequence_number) VALUES($1,$2,$3,'Echo',1)", []any{driverPrincipalID, c.tenant, driverExternalID}},
			{"INSERT INTO sc_setup.external_credential_principal_access(tenant_id,principal_id,permission_set_id) VALUES($1,$2,$3)", []any{c.tenant, driverPrincipalID, set}},
			{"INSERT INTO sc_setup.named_credentials(id,tenant_id,name,label,kind,url,external_credential_id) VALUES($1,$2,'Svc','Svc','SecuredEndpoint',$3,$4)", []any{driverNamedID, c.tenant, url, driverExternalID}},
		} {
			if _, err := tx.Exec(ctx, q.sql, q.args...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// seedEcho stores the registration Echo.
func (c *flowCalloutFixture) seedEcho(t *testing.T) { c.seedService(t, "Echo") }

// seedService converts echoDocument and stores it as the registration name
// through Svc, as a deploy does, and bumps the catalog revision.
func (c *flowCalloutFixture) seedService(t *testing.T, name string) {
	t.Helper()
	ctx := context.Background()
	res, err := openapi.Convert([]byte(echoDocument), openapi.Options{})
	if err != nil || len(res.Blockers) > 0 {
		t.Fatalf("convert: %v %+v", err, res)
	}
	m, blockers, err := extsvc.Build(extsvc.Registration{Name: name, NamedCredential: "Svc", SourceVersion: res.SourceVersion, Active: map[string]bool{"getEcho": true}}, res.Document)
	if err != nil || m == nil || len(blockers) > 0 {
		t.Fatalf("build: %v %+v", err, blockers)
	}
	ops := make([]extsvc.OperationSetting, 0, len(m.Operations))
	for _, o := range m.Operations {
		ops = append(ops, extsvc.OperationSetting{Name: o.Name, Active: o.Active})
	}
	w := extsvc.Write{Tenant: c.tenant, Name: name, Label: name, NamedCredential: "Svc", Status: extsvc.StatusComplete,
		ProviderType: extsvc.ProviderCustom, SystemVersion: 9, Source: []byte(echoDocument), Document: res.Document,
		SourceVersion: res.SourceVersion, SourceFormat: res.SourceFormat, Properties: m.Properties, Operations: ops}
	err = scopedTx(c.s.pool, c.tenant, func(tx pgx.Tx) error {
		if _, err := extsvc.Store(ctx, tx, w); err != nil {
			return err
		}
		return metadata.BumpRevisionTx(ctx, tx, c.tenant)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// serve counts the request, runs onHit, then answers "pong <id>" as text.
func (c *flowCalloutFixture) serve(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	c.hits = append(c.hits, r.URL.Path)
	n, hook := len(c.hits), c.onHit
	c.mu.Unlock()
	if hook != nil {
		err := hook(n)
		c.mu.Lock()
		c.errs = append(c.errs, err)
		c.mu.Unlock()
	}
	w.Header().Set("Content-Type", "text/plain")
	io.WriteString(w, "pong "+strings.TrimPrefix(r.URL.Path, "/echo/"))
}

// setHook makes fn run in the listener at every request until it is reset.
func (c *flowCalloutFixture) setHook(fn func(n int) error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.onHit, c.errs = fn, nil
}

// requests returns how many requests the listener has received.
func (c *flowCalloutFixture) requests() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.hits)
}

// hookErr returns the first error a hook returned.
func (c *flowCalloutFixture) hookErr() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, err := range c.errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// post invokes the flow action name with body and returns the status and
// the result rows.
func (c *flowCalloutFixture) post(t *testing.T, name, body string) (int, []map[string]any) {
	t.Helper()
	code, got := c.do("POST", flowActionsPath+"/"+name, body, false)
	list, ok := got.([]any)
	if !ok {
		t.Fatalf("%s: %d %v", name, code, got)
	}
	rows := make([]map[string]any, len(list))
	for i := range list {
		rows[i], _ = list[i].(map[string]any)
	}
	return code, rows
}

// rowCode returns the status code of a result row's first error, or "".
func rowCode(row map[string]any) string {
	errs, _ := row["errors"].([]any)
	if len(errs) == 0 {
		return ""
	}
	e, _ := errs[0].(map[string]any)
	code, _ := e["statusCode"].(string)
	return code
}

// rowMessage returns the message of a result row's first error, or "".
func rowMessage(row map[string]any) string {
	errs, _ := row["errors"].([]any)
	if len(errs) == 0 {
		return ""
	}
	e, _ := errs[0].(map[string]any)
	msg, _ := e["message"].(string)
	return msg
}

// rowOutput returns the output value name of a result row.
func rowOutput(row map[string]any, name string) any {
	out, _ := row["outputValues"].(map[string]any)
	return out[name]
}

// lookup compiles the active flow name as the REST lookup does, and returns
// it with a principal of the fixture's user to resolve.
func (c *flowCalloutFixture) lookup(t *testing.T, name string) (*calloutFlow, Principal) {
	t.Helper()
	ctx := context.Background()
	p := Principal{Tenant: c.tenant, User: c.user}
	var cf *calloutFlow
	err := c.rt.within(ctx, p, func(st *Store, p Principal) error {
		v, found, err := flow.Active(ctx, st.tx, name)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("flow %s is not active", name)
		}
		g, report := flow.Compile(p.Catalog, v.Content)
		if !report.Supported || g == nil || !g.Callouts {
			return fmt.Errorf("flow %s is not a callout graph: %+v", name, report.Reasons)
		}
		cf = newCalloutFlow(name, v, g, run.Origin{DefinitionID: v.DefinitionID, VersionID: v.ID, FlowName: name, Version: v.Number, Source: "api"})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return cf, p
}

// ownerChange runs sql, which takes the tenant as $1, as the owner under the
// exclusive catalog lock and bumps the catalog revision, as a deploy does.
// The lock timeout is reached only by a hang: a lock held during the
// callout fails the change instead of stalling the test.
func (c *flowCalloutFixture) ownerChange(sql string) error {
	ctx := context.Background()
	return pgx.BeginFunc(ctx, c.s.pool, func(tx pgx.Tx) error {
		for _, q := range []string{"SET LOCAL ROLE salescompel_owner", "SET LOCAL lock_timeout = '20s'"} {
			if _, err := tx.Exec(ctx, q); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", records.CatalogLock); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", c.tenant); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, sql, c.tenant); err != nil {
			return err
		}
		return metadata.BumpRevisionTx(ctx, tx, c.tenant)
	})
}

// moveProfile moves the fixture's user to the profile name and bumps the
// permission revision, as moveToProfile does, returning its error: it runs
// in the listener, where a test can't stop.
func (c *flowCalloutFixture) moveProfile(name string) error {
	ctx := context.Background()
	return scopedTx(c.s.pool, c.tenant, func(tx pgx.Tx) error {
		for _, sql := range []string{
			`UPDATE sc_setup.permission_set_assignments a SET permission_set_id=np.permission_set_id
			FROM sc_setup.users u, sc_setup.profiles op, sc_setup.profiles np
			WHERE u.tenant_id=$1 AND u.id=$2 AND op.tenant_id=$1 AND op.id=u.profile_id AND np.tenant_id=$1 AND np.name=$3
			AND a.tenant_id=$1 AND a.assignee_id=u.id AND a.permission_set_id=op.permission_set_id`,
			"UPDATE sc_setup.users SET profile_id=(SELECT id FROM sc_setup.profiles WHERE tenant_id=$1 AND name=$3) WHERE tenant_id=$1 AND id=$2",
		} {
			if _, err := tx.Exec(ctx, sql, c.tenant, c.user, name); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, "UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1", c.tenant)
		return err
	})
}

// setActive activates or deactivates the fixture's user.
func (c *flowCalloutFixture) setActive(active bool) error {
	return scopedExec(c.s.pool, c.tenant, "UPDATE sc_setup.users SET is_active=$3 WHERE tenant_id=$1 AND id=$2", c.tenant, c.user, active)
}

// failures counts the logged failures of the flow name with code.
func (c *flowCalloutFixture) failures(t *testing.T, name, code string) int {
	t.Helper()
	return scopedCount(t, c.s.pool, c.tenant, "SELECT count(*) FROM sc_flow.interview_failures WHERE tenant_id=$1 AND flow_name=$2 AND code=$3", c.tenant, name, code)
}

// echoFlow is an autolaunched flow with the input id and the output out
// that calls Echo.getEcho calls times in a row, each time putting the
// answer into out. With account set it first creates an Account so named.
// With neither, it is the same flow without an element.
func echoFlow(calls int, account string) string {
	var b strings.Builder
	start := "<start><connector><targetReference>Call1</targetReference></connector></start>"
	switch {
	case account != "":
		start = "<start><connector><targetReference>Make</targetReference></connector></start>"
	case calls == 0:
		start = "<start/>"
	}
	b.WriteString("<Flow><label>Echo</label><processType>AutoLaunchedFlow</processType>" + start)
	b.WriteString("<variables><name>id</name><dataType>String</dataType><isInput>true</isInput></variables>")
	b.WriteString("<variables><name>out</name><dataType>String</dataType><isOutput>true</isOutput></variables>")
	if account != "" {
		b.WriteString("<recordCreates><name>Make</name><connector><targetReference>Call1</targetReference></connector><inputAssignments><field>Name</field>" +
			"<value><stringValue>" + account + "</stringValue></value></inputAssignments><object>Account</object></recordCreates>")
	}
	for i := 1; i <= calls; i++ {
		next := ""
		if i < calls {
			next = fmt.Sprintf("<connector><targetReference>Call%d</targetReference></connector>", i+1)
		}
		fmt.Fprintf(&b, "<actionCalls><name>Call%d</name><actionName>Echo.getEcho</actionName><actionType>externalService</actionType>%s"+
			"<inputParameters><name>id</name><value><elementReference>id</elementReference></value></inputParameters>"+
			"<outputParameters><name>200</name><assignToReference>out</assignToReference></outputParameters></actionCalls>", i, next)
	}
	b.WriteString("</Flow>")
	return b.String()
}
