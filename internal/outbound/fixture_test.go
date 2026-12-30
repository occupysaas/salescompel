package outbound

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"salescompel/internal/callout"
	"salescompel/internal/metadata"
	"salescompel/internal/migration"
	"salescompel/internal/policy"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
	"salescompel/internal/workflow"
)

const (
	testOrg  = "00D000000000001AAA"
	adminID  = "005000000000001AAA"
	senderID = "005000000000002AAA"
	acked    = `<Envelope xmlns="http://schemas.xmlsoap.org/soap/envelope/"><Body><notificationsResponse xmlns="http://soap.sforce.com/2005/09/outbound"><Ack>true</Ack></notificationsResponse></Body></Envelope>`
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// fixture is a tenant with an administrator, a Standard User to send as, and a
// listener. The worker uses the records login, so row-level security applies.
type fixture struct {
	t              *testing.T
	admin, runtime *pgxpool.Pool
	tenant, url    string
	now            time.Time
	w              *Worker
	// before runs when the worker is about to read the records, after when it has
	// read them.
	before, after func()

	mu       sync.Mutex
	answer   http.HandlerFunc // The default acknowledges.
	requests []request
}

type request struct {
	path   string
	header http.Header
	body   string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := t.Context()
	open := func(name string) *pgxpool.Pool {
		pool, err := pgxpool.New(ctx, os.Getenv(name))
		must(t, err)
		t.Cleanup(pool.Close)
		return pool
	}
	f := &fixture{t: t, admin: open("TEST_DATABASE_URL"), runtime: open("TEST_RECORDS_URL"), tenant: fmt.Sprintf("outbound-%d", time.Now().UnixNano()), now: time.Date(2040, 1, 1, 0, 0, 0, 0, time.UTC)}
	must(t, migration.Up(ctx, f.admin))
	f.addTenant(f.tenant)
	server := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(server.Close)
	f.url = server.URL
	f.w = f.worker("one")
	return f
}

func (f *fixture) addTenant(tenant string) {
	f.t.Helper()
	_, err := f.admin.Exec(f.t.Context(), "INSERT INTO tenants(id) VALUES($1)", tenant)
	must(f.t, err)
	f.t.Cleanup(func() {
		_, err := f.admin.Exec(context.Background(), "DELETE FROM tenants WHERE id=$1", tenant)
		must(f.t, err)
	})
	must(f.t, pgx.BeginFunc(f.t.Context(), f.admin, func(tx pgx.Tx) error {
		if _, err := metadata.SeedTenant(f.t.Context(), tx, tenant); err != nil {
			return err
		}
		for id, u := range map[string][2]string{adminID: {"admin", "System Administrator"}, senderID: {"sender", "Standard User"}} {
			name := u[0] + "@" + tenant + ".invalid"
			if tenant != f.tenant {
				id = newID(f.t, "005") // An id is unique over all tenants.
			}
			if _, err := tx.Exec(f.t.Context(), "INSERT INTO public.users(id,tenant_id,username,username_canonical,password_hash,role) VALUES($1,$2,$3,$3,'','restricted')", id, tenant, name); err != nil {
				return err
			}
			if _, err := tx.Exec(f.t.Context(), `INSERT INTO sc_setup.users(id,tenant_id,username,username_canonical,last_name,alias,email,profile_id,time_zone_sid_key,locale_sid_key,language_locale_key,email_encoding_key)
 SELECT $1,$2,$3::text,lower($3::text),'User','usr',$3,id,'America/New_York','en_US','en_US','UTF-8' FROM sc_setup.profiles WHERE tenant_id=$2 AND name=$4`, id, tenant, name, u[1]); err != nil {
				return err
			}
			if _, err := tx.Exec(f.t.Context(), `INSERT INTO sc_setup.permission_set_assignments(id,tenant_id,assignee_id,permission_set_id)
 SELECT $1,tenant_id,$3,permission_set_id FROM sc_setup.profiles WHERE tenant_id=$2 AND name=$4`, newID(f.t, "0Pa"), tenant, id, u[1]); err != nil {
				return err
			}
		}
		return records.RebuildSharing(f.t.Context(), tx, tenant)
	}))
}

func (f *fixture) worker(name string) *Worker {
	allow, err := callout.ParseAllow("127.0.0.1")
	must(f.t, err)
	return &Worker{Pool: f.runtime, Records: f, Client: &callout.Client{Policy: allow, Limits: callout.DefaultLimits()}, OrgID: func(string) string { return testOrg },
		PublicURL: "https://crm.example.com/", Name: name, Now: func() time.Time { return f.now }, TenantScope: f.tenant}
}

// Within binds the user with the access that the database gives them.
func (f *fixture) Within(ctx context.Context, tenant, user string, fn func(*records.Tx) error) error {
	if f.before != nil {
		f.before()
	}
	err := f.within(ctx, f.runtime, tenant, user, fn)
	if f.after != nil {
		f.after()
	}
	return err
}

func (f *fixture) within(ctx context.Context, pool *pgxpool.Pool, tenant, user string, fn func(*records.Tx) error) error {
	p := policy.Principal{Tenant: tenant, User: user, Location: time.UTC}
	ex, err := policy.ForAPI(p, "65.0")
	if err != nil {
		return err
	}
	return records.WithTenantTx(ctx, pool, ex, func(tx pgx.Tx) error {
		c, err := metadata.Load(ctx, tx, tenant)
		if err != nil {
			return err
		}
		if p.Perms, _, err = policy.LoadPermissions(ctx, tx, tenant, user); err != nil {
			return err
		}
		if p.Sharing, err = policy.LoadSharing(ctx, tx, tenant); err != nil {
			return err
		}
		if ex, err = policy.ForAPI(p, "65.0"); err != nil {
			return err
		}
		return fn(records.Bind(tx, ex, p.Sharing.WithShareObjects(c)))
	})
}

func (f *fixture) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.requests = append(f.requests, request{r.URL.Path, r.Header, string(body)})
	answer := f.answer
	f.mu.Unlock()
	if answer == nil {
		io.WriteString(w, acked)
		return
	}
	answer(w, r)
}

func (f *fixture) respond(h http.HandlerFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answer = h
}

// got returns the requests since the last call.
func (f *fixture) got() []request {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.requests
	f.requests = nil
	return out
}

func (f *fixture) exec(sql string, args ...any) {
	f.t.Helper()
	_, err := f.admin.Exec(f.t.Context(), sql, append([]any{f.tenant}, args...)...)
	must(f.t, err)
}

// message stores a message of Account that is on, and returns its id.
func (f *fixture) message(tenant, name, endpoint string, fields ...string) string {
	f.t.Helper()
	return f.messageOf("Account", tenant, name, endpoint, fields...)
}

func (f *fixture) messageOf(object, tenant, name, endpoint string, fields ...string) string {
	f.t.Helper()
	ctx := f.t.Context()
	xml := "<Workflow><outboundMessages><fullName>" + name + "</fullName><apiVersion>65.0</apiVersion><endpointUrl>" + strings.ReplaceAll(endpoint, "&", "&amp;") + "</endpointUrl>"
	for _, field := range fields {
		xml += "<fields>" + field + "</fields>"
	}
	xml += "<integrationUser>Sender@" + tenant + ".INVALID</integrationUser><name>" + name + "</name></outboundMessages></Workflow>"
	set, err := workflow.Parse(object, []byte(xml))
	must(f.t, err)
	var id string
	must(f.t, metadata.OwnerTx(ctx, f.admin, tenant, func(tx pgx.Tx) error {
		if err := workflow.Merge(ctx, tx, set, adminID); err != nil {
			return err
		}
		return tx.QueryRow(ctx, "UPDATE sc_flow.outbound_messages SET sending=true,runs=true WHERE tenant_id=$1 AND name=$2 RETURNING id", tenant, name).Scan(&id)
	}))
	return id
}

// account creates an Account owned by user.
func (f *fixture) account(user string, values map[string]any) string {
	f.t.Helper()
	return f.record("Account", user, values)
}

func (f *fixture) record(object, user string, values map[string]any) string {
	f.t.Helper()
	var id string
	must(f.t, f.within(f.t.Context(), f.admin, f.tenant, user, func(tx *records.Tx) (err error) {
		id, err = tx.Create(f.t.Context(), object, values)
		return err
	}))
	return id
}

func newID(t *testing.T, prefix string) string {
	t.Helper()
	id, err := recordid.New(prefix)
	must(t, err)
	return id
}

// queue adds a delivery that has been due since the given time before now.
func (f *fixture) queue(tenant, message, record string, since time.Duration, attempts int) string {
	f.t.Helper()
	id := newID(f.t, "04l")
	_, err := f.admin.Exec(f.t.Context(), `INSERT INTO sc_flow.outbound_deliveries(tenant_id,id,message_id,record_id,due_at,expires_at,attempts,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$5,$5)`,
		tenant, id, message, record, f.now.Add(-since), f.now.Add(records.OutboundLifetime), attempts)
	must(f.t, err)
	return id
}

type row struct {
	State             string
	Attempts          int
	Error             string
	Status            int
	Due               time.Duration // From now.
	Leased            bool
	Message, RecordID string
}

// row reads a delivery, or the zero row when it is gone.
func (f *fixture) row(id string) row {
	f.t.Helper()
	var r row
	var due time.Time
	err := f.admin.QueryRow(f.t.Context(), `SELECT state,attempts,coalesce(last_error,''),coalesce(last_status,0),due_at,lease_owner IS NOT NULL,message_id,record_id FROM sc_flow.outbound_deliveries WHERE id=$1`, id).
		Scan(&r.State, &r.Attempts, &r.Error, &r.Status, &due, &r.Leased, &r.Message, &r.RecordID)
	if err == pgx.ErrNoRows {
		return row{}
	}
	must(f.t, err)
	r.Due = due.Sub(f.now)
	return r
}

// want checks what the last attempt left, without the row's references.
func (f *fixture) want(what, id string, want row) {
	f.t.Helper()
	got := f.row(id)
	got.Message, got.RecordID = "", ""
	if got != want {
		f.t.Errorf("%s: %+v, want %+v", what, got, want)
	}
}

func (f *fixture) run(want bool) {
	f.t.Helper()
	did, err := f.w.RunOnce(f.t.Context())
	if err != nil || did != want {
		f.t.Fatalf("sent %v, want %v: %v", did, want, err)
	}
}
