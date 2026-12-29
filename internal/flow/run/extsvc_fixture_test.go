package run

// The fixture of the External Service action tests: a committed tenant (a
// segment driver commits), a TLS listener on 127.0.0.1, a callout runtime
// whose client may reach only that listener, and a fake credential source.
// The registrations Pets (Custom) and Inferred (SchemaInferred) live in the
// fixture's snapshot only; flows that call them are stored and made active
// without the stored catalog's check.

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/callout"
	"salescompel/internal/extsvc"
	"salescompel/internal/flow"
	"salescompel/internal/metadata"
	"salescompel/internal/migration"
	"salescompel/internal/policy"
	"salescompel/internal/policy/policytest"
	"salescompel/internal/records"
)

// seenCall is one request the listener received.
type seenCall struct {
	path, query string
	header      http.Header
	body        []byte
}

// calloutSource hands out the Named Credential Svc, which points at url, and
// keeps how often it was read and the time left of the last read's deadline.
type calloutSource struct {
	mu    sync.Mutex
	url   string
	loads int
	left  time.Duration
}

func (s *calloutSource) Load(ctx context.Context, _, _, credential string) (*callout.Loaded, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loads++
	if d, ok := ctx.Deadline(); ok {
		s.left = time.Until(d)
	}
	if credential != "Svc" {
		return nil, nil
	}
	return &callout.Loaded{
		Named: callout.NamedCredential{ID: "0XA000000000105AAA", Name: "Svc", Kind: "SecuredEndpoint",
			CalloutStatus: "Enabled", URL: s.url, Revision: 1},
		External:  &callout.ExternalCredential{ID: "0pt000000000105AAA", Name: "SvcExt", Protocol: "NoAuthentication", Revision: 1},
		Principal: &callout.Principal{ID: "0pu000000000105AAA", Name: "P"},
	}, nil
}

func (s *calloutSource) setURL(url string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.url = url
}

func (s *calloutSource) state() (loads int, left time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loads, s.left
}

type calloutFixture struct {
	ctx    context.Context
	pool   *pgxpool.Pool
	p      policy.Principal
	ex     policy.ExecutionContext
	snap   metadata.Snapshot
	client *callout.Client
	rt     *callout.Runtime
	src    *calloutSource
	live   string // the listener's URL
	closed string // a listener that closes every connection at once

	mu      sync.Mutex
	hits    []seenCall
	reloads int
	changed bool // reload reports a changed catalog

	reloadErr error // reload returns it, when set
}

func newCalloutFixture(t *testing.T) *calloutFixture {
	t.Helper()
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL"))
	check(t, err)
	t.Cleanup(pool.Close)
	check(t, migration.Up(ctx, pool))
	stamp := time.Now().UnixNano()
	tenant := fmt.Sprintf("flow-callout-%d", stamp)
	// users.id is unique across tenants: one user per fixture.
	user := fmt.Sprintf("005%012dAAA", stamp%1_000_000_000_000)
	db, err := pool.Begin(ctx)
	check(t, err)
	// Without the rollback a failed step would leave pool.Close waiting.
	defer db.Rollback(context.Background())
	_, err = db.Exec(ctx, "INSERT INTO tenants(id) VALUES($1)", tenant)
	check(t, err)
	_, err = metadata.SeedTenant(ctx, db, tenant)
	check(t, err)
	_, err = db.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant)
	check(t, err)
	_, err = db.Exec(ctx, "INSERT INTO public.users(id,tenant_id,username,username_canonical,password_hash,role) VALUES($1,$2,$3,$3,'','restricted')", user, tenant, tenant+"@example.invalid")
	check(t, err)
	_, err = db.Exec(ctx, `INSERT INTO sc_setup.users(id,tenant_id,username,username_canonical,last_name,alias,email,profile_id,time_zone_sid_key,locale_sid_key,language_locale_key,email_encoding_key)
 SELECT $1,$2,$3,$3,'User','std',$3,id,'America/Los_Angeles','en_US','en_US','UTF-8' FROM sc_setup.profiles WHERE tenant_id=$2 AND name='System Administrator'`, user, tenant, tenant+"@example.invalid")
	check(t, err)
	snap, err := metadata.Load(ctx, db, tenant)
	check(t, err)
	check(t, db.Commit(ctx))
	snap.ExternalServices = calloutServices()
	p := policy.Principal{Tenant: tenant, User: user, Perms: policytest.Admin()}
	ex, err := policy.ForAPI(p, "65.0")
	check(t, err)

	f := &calloutFixture{ctx: ctx, pool: pool, p: p, ex: ex, snap: snap}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(f.serve))
	srv.StartTLS()
	t.Cleanup(srv.Close)
	// A listener kept open that closes every connection at once: the TLS
	// handshake fails each time, and its port is never handed to another.
	gone, err := net.Listen("tcp", "127.0.0.1:0")
	check(t, err)
	t.Cleanup(func() { gone.Close() })
	go func() {
		for {
			c, err := gone.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	f.live, f.closed = srv.URL, "https://"+gone.Addr().String()
	allow, err := callout.ParseAllow("127.0.0.1/32")
	check(t, err)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	limits := callout.DefaultLimits()
	limits.InFlight = 1 // so a slot that is never released blocks the next callout
	f.client = &callout.Client{Policy: allow, Dialer: &net.Dialer{}, Now: time.Now, Roots: roots, Limits: limits, After: firedTimer}
	f.src = &calloutSource{url: f.live}
	f.rt = &callout.Runtime{Client: f.client, Source: f.src}
	return f
}

// firedTimer ends every wait for an in-flight slot at once.
func firedTimer(time.Duration) <-chan time.Time {
	c := make(chan time.Time, 1)
	c <- time.Now()
	return c
}

// calloutServices returns Pets (getPet, postNote) and Inferred (getPet with
// a default output), both through the Named Credential Svc. Pet has an Owner
// field: no flow below declares an Owner, so only the compiler's reach from
// the operation's types (Graph.Apex) lets the run read one.
func calloutServices() map[string]metadata.ExternalService {
	str := extsvc.DataType{Kind: extsvc.KindString}
	code := extsvc.DataType{Kind: extsvc.KindNumber}
	pet := extsvc.DataType{Kind: extsvc.KindObject, Object: "Pet"}
	owner := extsvc.DataType{Kind: extsvc.KindObject, Object: "Owner"}
	types := map[string]*extsvc.Type{}
	types["Pet"] = &extsvc.Type{Name: "Pet", Fields: []extsvc.Field{{Name: "name", FlowName: "name", Type: str}, {Name: "owner", FlowName: "owner", Type: owner}}}
	types["Owner"] = &extsvc.Type{Name: "Owner", Fields: []extsvc.Field{{Name: "name", FlowName: "name", Type: str}}}
	// Visit only holds a Pet, for an output bound to a field path.
	types["Visit"] = &extsvc.Type{Name: "Visit", Fields: []extsvc.Field{{Name: "pet", FlowName: "pet", Type: pet}}}
	media := []string{"application/json"}

	getPet := extsvc.Operation{Name: "getPet", Method: http.MethodGet, Path: "/pets/{id}", Active: true}
	getPet.Inputs = []extsvc.Param{{Name: "id", FlowName: "id", In: "path", Type: str, Required: true}}
	getPet.Outputs = []extsvc.Output{{Name: "responseCode", Type: code}, {Name: "2XX", Type: pet}}
	getPet.ResponseMedia, getPet.ResponseMediaSource = media, media

	postNote := extsvc.Operation{Name: "postNote", Method: http.MethodPost, Path: "/notes/{mode}", Active: true}
	postNote.Inputs = []extsvc.Param{
		{Name: "mode", FlowName: "mode", In: "path", Type: str, Required: true},
		{Name: "q", FlowName: "q", In: "query", Type: str},
		{Name: "X-Note", FlowName: "X_Note", In: "header", Type: str},
		{Name: "body", FlowName: "body", In: "body", Type: str},
	}
	postNote.Outputs = []extsvc.Output{{Name: "responseCode", Type: code}, {Name: "200", Type: str}}

	inferredOp := getPet
	inferredOp.Outputs = append(slices.Clone(getPet.Outputs), extsvc.Output{Name: "default", Type: pet})

	pets := &extsvc.Model{Types: types, Operations: []extsvc.Operation{getPet, postNote}, ProviderType: extsvc.ProviderCustom}
	inferred := &extsvc.Model{Types: types, Operations: []extsvc.Operation{inferredOp}, ProviderType: extsvc.ProviderSchemaInferred}
	services := map[string]metadata.ExternalService{}
	services[extsvc.FoldName("Pets")] = metadata.ExternalService{ID: "es1", Name: "Pets", NamedCredential: "Svc", Status: extsvc.StatusComplete, ProviderType: extsvc.ProviderCustom, Revision: 1, Model: pets}
	services[extsvc.FoldName("Inferred")] = metadata.ExternalService{ID: "es2", Name: "Inferred", NamedCredential: "Svc", Status: extsvc.StatusComplete, ProviderType: extsvc.ProviderSchemaInferred, Revision: 1, Model: inferred}
	return services
}

// serve answers by path: a pet, a pet whose name is a number, a redirect, a
// note, or 418 for anything else.
func (f *calloutFixture) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.hits = append(f.hits, seenCall{path: r.URL.EscapedPath(), query: r.URL.RawQuery, header: r.Header.Clone(), body: body})
	f.mu.Unlock()
	switch r.URL.Path {
	case "/pets/ok":
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"name":"Rex","owner":{"name":"Ann"},"extra":1}`)
	case "/pets/bad":
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"name":5}`)
	case "/pets/moved":
		w.Header().Set("Location", "/pets/ok")
		w.WriteHeader(http.StatusFound)
	case "/notes/ok":
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, "noted")
	default:
		w.WriteHeader(http.StatusTeapot)
	}
}

// requests returns what the listener has received so far.
func (f *calloutFixture) requests() []seenCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.hits)
}

func (f *calloutFixture) reloadCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reloads
}

func (f *calloutFixture) setReloadErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reloadErr = err
}

func (f *calloutFixture) setChanged(changed bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.changed = changed
}

// reload stands in for the driver's reload after a callout.
func (f *calloutFixture) reload(context.Context, pgx.Tx) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reloads++
	if f.reloadErr != nil {
		return f.reloadErr
	}
	if f.changed {
		return fmt.Errorf("flow under test: %w", records.ErrCatalogChanged)
	}
	return nil
}

// inSegment runs work in a segment driver on the driver's handle, as a
// driver runs a callout graph, with the callout runtime in its context.
func (f *calloutFixture) inSegment(t *testing.T, work func(context.Context, *records.Tx, *records.Automation) error) {
	t.Helper()
	check(t, f.segment(f.ctx, work))
}

// segment is inSegment under ctx, returning the driver's error.
func (f *calloutFixture) segment(ctx context.Context, work func(context.Context, *records.Tx, *records.Automation) error) error {
	segs := records.NewSegments(f.pool, f.ex, f.reload, records.SegmentOptions{})
	return segs.Run(records.WithCallouts(ctx, f.rt), func(ctx context.Context, db pgx.Tx) error {
		tx := records.Bind(db, f.ex, f.snap)
		ctx, a := tx.Automation(ctx)
		if err := work(ctx, tx, a); err != nil {
			return err
		}
		return tx.EndUnit(ctx)
	}, nil)
}

// run runs one interview of g in a segment driver, with no retry savepoint
// in between, sharing budget (a fresh one when nil). RunInterview does this
// in production, one interview per driver.
func (f *calloutFixture) run(t *testing.T, g *flow.Graph, in input, budget *callout.Budget) Result {
	t.Helper()
	out, err := f.runAll(f.ctx, g, []input{in}, budget)
	check(t, err)
	return out[0]
}

// runAll runs one runner over the interviews ins, in one segment driver
// under ctx, and returns their results and the driver's error.
func (f *calloutFixture) runAll(ctx context.Context, g *flow.Graph, ins []input, budget *callout.Budget) ([]Result, error) {
	if budget == nil {
		budget = callout.NewBudget()
	}
	out := make([]Result, len(ins))
	err := f.segment(ctx, func(ctx context.Context, tx *records.Tx, a *records.Automation) error {
		r := runner{ctx: ctx, q: tx.FormulaQuerier(), g: g, now: time.Now(), auto: a, mode: runMode(g, records.ModeUser), callouts: budget}
		r.attempt(ins, make([]string, len(ins)), nil, out)
		return r.err
	})
	return out, err
}

// compile compiles a flow against the fixture's snapshot.
func (f *calloutFixture) compile(t *testing.T, src string) *flow.Graph {
	t.Helper()
	g, report := flow.Compile(&f.snap, []byte(src))
	if !report.Supported {
		t.Fatal(report)
	}
	return g
}

// store saves a flow version and makes it the active one. Activate would
// check it against the stored catalog, which has no registration.
func (f *calloutFixture) store(t *testing.T, name, src string) {
	t.Helper()
	db, err := f.pool.Begin(f.ctx)
	check(t, err)
	defer db.Rollback(context.Background())
	_, err = db.Exec(f.ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", f.p.Tenant)
	check(t, err)
	n, _, err := flow.AddVersion(f.ctx, db, name, []byte(src), f.p.User)
	check(t, err)
	_, err = db.Exec(f.ctx, "UPDATE sc_catalog.flow_definitions SET active_version=$3 WHERE tenant_id=$1 AND api_name=$2", f.p.Tenant, name, n)
	check(t, err)
	check(t, db.Commit(f.ctx))
}

// slotFree reports whether the client's one in-flight slot is free. The probe
// goes to an address the client's policy refuses at the dial, after a slot is
// taken; with no slot free it is refused at once with the limit error.
func (f *calloutFixture) slotFree(t *testing.T) bool {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, "https://127.0.0.2:9/", nil)
	check(t, err)
	resp, err := f.client.Exchange(f.ctx, callout.Outbound{Tenant: "probe", Credential: "Probe", Request: req, Timeout: 5 * time.Second})
	resp.Release()
	var ce *callout.Error
	if !errors.As(err, &ce) {
		t.Fatalf("the slot probe was not refused: %v", err)
	}
	return ce.Kind != callout.KindLimit
}

// spend charges n callouts of timeout each to b without a request: a client
// of its own sends each to an address its policy refuses, and its clock
// moves by step at every reading, so each callout uses up to its timeout.
func spend(t *testing.T, b *callout.Budget, n int, timeout, step time.Duration) {
	t.Helper()
	allow, err := callout.ParseAllow("127.0.0.1/32")
	check(t, err)
	var mu sync.Mutex
	clock := time.Unix(1_700_000_000, 0)
	c := &callout.Client{Policy: allow, Dialer: &net.Dialer{}, Limits: callout.DefaultLimits(), Now: func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		clock = clock.Add(step)
		return clock
	}}
	for range n {
		req, err := http.NewRequest(http.MethodGet, "https://127.0.0.2:9/", nil)
		check(t, err)
		resp, err := c.Exchange(t.Context(), callout.Outbound{Tenant: "spender", Credential: "Spend", Request: req, Timeout: timeout, Budget: b})
		resp.Release()
		var ce *callout.Error
		if !errors.As(err, &ce) || ce.Kind == callout.KindLimit {
			t.Fatalf("spending the budget: %v", err)
		}
	}
}

// Flow sources.

const svcHead = "<Flow><processType>AutoLaunchedFlow</processType><start><connector><targetReference>Call</targetReference></connector></start>"

func svcAction(action, body string) string {
	return "<actionCalls><name>Call</name><actionName>" + action + "</actionName><actionType>externalService</actionType>" + body + "</actionCalls>"
}
func svcIn(name, value string) string {
	return "<inputParameters><name>" + name + "</name><value>" + value + "</value></inputParameters>"
}
func svcOut(name, target string) string {
	return "<outputParameters><name>" + name + "</name><assignToReference>" + target + "</assignToReference></outputParameters>"
}

// svcCaught keeps the fault message in outFault.
var svcCaught = apexOutput("outFault", "String") + apexAssign("Caught", "", apexItem("outFault", "Assign", apexRef("$Flow.FaultMessage")))

// faultFlow calls action with the input id, taking the fault connector to
// Caught when fault is set.
func faultFlow(action, id, fault string) string {
	return svcHead + svcCaught + svcAction(action, svcIn("id", apexText(id))+apexNext("faultConnector", fault)) + "</Flow>"
}

// noteFlow posts a note whose mode is literal and whose query, header and
// body come from the inputs q, h and b.
func noteFlow(mode string) string {
	in := func(name string) string {
		return "<variables><name>" + name + "</name><dataType>String</dataType><isInput>true</isInput></variables>"
	}
	return svcHead + in("q") + in("h") + in("b") + apexOutput("note", "String") +
		svcAction("Pets.postNote", svcIn("mode", apexText(mode))+svcIn("q", apexRef("q"))+svcIn("X_Note", apexRef("h"))+
			svcIn("body", apexRef("b"))+svcOut("200", "note")) + "</Flow>"
}

// hasCode reports whether r failed with code.
func hasCode(r Result, code string) bool {
	return !r.OK && len(r.Errors) > 0 && r.Errors[0].StatusCode == code
}

// containsAny reports whether s holds any of parts.
func containsAny(s string, parts ...string) bool {
	for _, p := range parts {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}
