package platform

import (
	"context"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/files"
	"salescompel/internal/metadata"
	"salescompel/internal/migration"
	"salescompel/internal/policy"
	"salescompel/internal/records"
	"time"
	_ "time/tzdata" // user zones load on hosts without a zone database
)

type StoreConfig struct{ RecordsURL, IdentityURL string }

func checkedPool(ctx context.Context, url, group string) (*pgxpool.Pool, error) {
	return checkedPoolSized(ctx, url, group, 0)
}

// checkedPoolSized is checkedPool with the pool raised to at least minConns
// connections.
func checkedPoolSized(ctx context.Context, url, group string, minConns int32) (*pgxpool.Pool, error) {
	if url == "" {
		return nil, errors.New("separate DATABASE_URL and AUTH_DATABASE_URL required")
	}
	cfg, e := pgxpool.ParseConfig(url)
	if e != nil {
		return nil, errors.New("invalid runtime database configuration")
	}
	if cfg.MaxConns < minConns {
		cfg.MaxConns = minConns
	}
	p, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		return nil, errors.New("invalid runtime database configuration")
	}
	if e = migration.CheckHead(ctx, p); e != nil {
		p.Close()
		return nil, e
	}
	fail := func() (*pgxpool.Pool, error) { p.Close(); return nil, errors.New("unsafe runtime database privileges") }
	var safe bool
	e = p.QueryRow(ctx, `SELECT current_user=session_user AND session_user=$2 AND pg_has_role(current_user,$1,'MEMBER') AND NOT EXISTS(SELECT FROM pg_roles r WHERE pg_has_role(current_user,r.oid,'MEMBER') AND (r.rolsuper OR r.rolbypassrls OR r.rolcreaterole OR r.rolcreatedb OR r.rolreplication OR r.rolname='salescompel_owner' OR left(r.rolname,3)='pg_')) AND NOT EXISTS(SELECT FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname IN ('public','sc_catalog','sc_records','sc_query','sc_control','sc_setup','sc_flow') AND pg_has_role(current_user,c.relowner,'MEMBER')) AND NOT has_schema_privilege(current_user,'public','CREATE') AND NOT has_schema_privilege(current_user,'sc_catalog','CREATE') AND NOT has_schema_privilege(current_user,'sc_records','CREATE') AND NOT has_schema_privilege(current_user,'sc_query','CREATE') AND NOT has_schema_privilege(current_user,'sc_setup','CREATE') AND NOT has_schema_privilege(current_user,'sc_flow','CREATE')`, group, p.Config().ConnConfig.User).Scan(&safe)
	if e != nil || !safe {
		return fail()
	}
	other := "salescompel_identity"
	if group == "salescompel_identity" {
		other = "salescompel_records"
	}
	var cross bool
	if e = p.QueryRow(ctx, "SELECT pg_has_role(current_user,$1,'MEMBER')", other).Scan(&cross); e != nil || cross {
		return fail()
	}
	if group == "salescompel_records" {
		if e = p.QueryRow(ctx, "SELECT has_table_privilege(current_user,'public.users','SELECT') OR has_table_privilege(current_user,'public.accounts','TRUNCATE') OR has_table_privilege(current_user,'sc_catalog.objects','INSERT,UPDATE,DELETE')").Scan(&cross); e != nil || cross {
			return fail()
		}
	} else {
		if e = p.QueryRow(ctx, "SELECT has_table_privilege(current_user,'public.accounts','SELECT,INSERT,UPDATE,DELETE') OR EXISTS(SELECT FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='sc_catalog' AND c.relname='objects' AND has_table_privilege(current_user,c.oid,'SELECT'))").Scan(&cross); e != nil || cross {
			return fail()
		}
	}
	if e = migration.CheckHead(ctx, p); e != nil {
		p.Close()
		return nil, e
	}
	if safe, e = runtimeTablesSafe(ctx, p, group); e != nil || !safe {
		return fail()
	}
	return p, nil
}
func OpenRuntime(ctx context.Context, c StoreConfig) (*Store, error) {
	r, e := checkedPool(ctx, c.RecordsURL, "salescompel_records")
	if e != nil {
		return nil, e
	}
	a, e := checkedPool(ctx, c.IdentityURL, "salescompel_identity")
	if e != nil {
		r.Close()
		return nil, e
	}
	var ru, au string
	r.QueryRow(ctx, "SELECT session_user").Scan(&ru)
	a.QueryRow(ctx, "SELECT session_user").Scan(&au)
	if ru == au {
		r.Close()
		a.Close()
		return nil, errors.New("record and identity logins must differ")
	}
	records.SetBlobStore(files.NewPostgres(r)) // file bodies, for requests and the bulk worker
	return &Store{sidePool: new(sidePool), pool: r, auth: a, passwordWork: make(chan struct{}, 4), perms: &policy.Cache{}, gqlSchemas: newGQLSchemaCache()}, nil
}
func (s *Store) authPool() *pgxpool.Pool {
	if s.auth != nil {
		return s.auth
	}
	return s.pool
}
func (s *Store) begin(ctx context.Context) (pgx.Tx, error) {
	if s.tx != nil {
		return s.tx.Begin(ctx)
	}
	return s.pool.Begin(ctx)
}
func (s *Store) within(ctx context.Context, p Principal, fn func(*Store, Principal) error) error {
	return s.withinTx(ctx, p, pgx.TxOptions{}, fn)
}

// withinTx is within with the request transaction begun as opts.
func (s *Store) withinTx(ctx context.Context, p Principal, opts pgx.TxOptions, fn func(*Store, Principal) error) error {
	if s.tx != nil {
		return fn(s, p)
	}
	execution, e := policy.ForAPI(p, "65.0")
	if e != nil {
		return e
	}
	o := new(records.Outcomes)
	e = records.WithTenantTx(records.WithFlowEmailer(records.WithOutcomes(ctx, o), s), s.pool, execution, func(tx pgx.Tx) error { return s.scoped(ctx, tx, p, metadata.Load, fn) }, opts)
	s.flushOutcomes(ctx, p.Tenant, o, e)
	return e
}

// withinSnapshot is withinTx for a long read: the catalog lock is held only
// until fn calls release (records.WithTenantSnapshot).
func (s *Store) withinSnapshot(ctx context.Context, p Principal, opts pgx.TxOptions, fn func(*Store, Principal, func() error) error) error {
	if s.tx != nil {
		return fn(s, p, func() error { return nil })
	}
	execution, e := policy.ForAPI(p, "65.0")
	if e != nil {
		return e
	}
	return records.WithTenantSnapshot(ctx, s.pool, execution, opts, func(tx pgx.Tx, release func() error) error {
		// The catalog is read under the session-level lock already held.
		return s.scoped(ctx, tx, p, metadata.LoadSnapshot, func(s *Store, p Principal) error { return fn(s, p, release) })
	})
}

// scoped loads p's access, catalog (through load) and sharing in the request
// transaction tx and runs fn on a Store bound to it.
func (s *Store) scoped(ctx context.Context, tx pgx.Tx, p Principal, load func(context.Context, pgx.Tx, string) (metadata.Snapshot, error), fn func(*Store, Principal) error) error {
	// Principals built without a token check (operator code, tests) are
	// resolved here, in the request's tenant transaction.
	if p.Location == nil {
		if e := s.resolveAccess(ctx, tx, &p); e != nil {
			return e
		}
	}
	catalog, e := load(ctx, tx, p.Tenant)
	if e != nil {
		return e
	}
	p.Catalog = &catalog
	if p.Sharing, e = policy.LoadSharing(ctx, tx, p.Tenant); e != nil {
		return e
	}
	catalog = p.Sharing.WithShareObjects(catalog)
	clone := *s
	clone.tx = tx
	if err := fn(&clone, p); err != nil {
		return firstUnitFailure(err)
	}
	err := clone.recordTx(p).EndUnit(ctx)
	return firstUnitFailure(err)
}
func (s *Store) Describe(ctx context.Context, p Principal, object string) (Object, error) {
	var out Object
	e := s.within(ctx, p, func(store *Store, p Principal) error {
		var e error
		out, e = records.Describe(p, object)
		if e == nil {
			out.RecordTypeInfos, e = records.RecordTypeInfos(ctx, store.tx, p, out.Name)
		}
		return e
	})
	return out, e
}
func (s *Store) Catalog(ctx context.Context, p Principal) (metadata.Snapshot, error) {
	var out metadata.Snapshot
	e := s.within(ctx, p, func(_ *Store, p Principal) error { out = *p.Catalog; return nil })
	return out, e
}

func (s *Store) recordTx(p Principal) *records.Tx {
	e, polErr := policy.ForAPI(p, "65.0")
	if polErr != nil {
		panic("policy.ForAPI failed for default API version: " + polErr.Error())
	}
	return records.Bind(s.tx, e, *p.Catalog)
}

// authorize loads p's effective permissions, profile and location after its
// token resolved, in a transaction scoped to p's tenant: sc_setup rows have
// forced row-level security, so the tenant must be set before reading them.
func (s *Store) authorize(ctx context.Context, p *Principal) error {
	tx, e := s.begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", p.Tenant); e != nil {
		return e
	}
	if e = s.resolveAccess(ctx, tx, p); e != nil {
		return e
	}
	return tx.Commit(ctx)
}

// errInactiveUser is resolveAccess's answer for a deactivated user. It is
// pgx.ErrNoRows to the token check (INVALID_SESSION_ID) and lets the bulk
// runtime tell a deactivated job creator from any other missing row.
var errInactiveUser = fmt.Errorf("platform: the user is inactive: %w", pgx.ErrNoRows)

// resolveAccess fills p.Perms, p.ProfileID and p.Location from the setup
// tables, consulting the cache at the tenant's current permission revision.
// A provisioned token (Role set) gets its role's seeded profile and the org
// default time zone. A user with no setup row gets no permissions.
func (s *Store) resolveAccess(ctx context.Context, q policy.Querier, p *Principal) error {
	rev, e := policy.Revision(ctx, q, p.Tenant)
	if e != nil {
		return e
	}
	key := p.User
	var zone string
	if p.Role != "" {
		key = "role:" + p.Role
		e = q.QueryRow(ctx, "SELECT time_zone_sid_key FROM sc_catalog.settings WHERE tenant_id=$1", p.Tenant).Scan(&zone)
	} else {
		active := true
		e = q.QueryRow(ctx, `SELECT u.profile_id,u.time_zone_sid_key,u.is_active,coalesce(u.default_currency_iso_code,'') FROM sc_setup.users u WHERE u.tenant_id=$1 AND u.id=$2
			UNION ALL SELECT '',s.time_zone_sid_key,true,'' FROM sc_catalog.settings s WHERE s.tenant_id=$1 AND NOT EXISTS(SELECT FROM sc_setup.users WHERE tenant_id=$1 AND id=$2)`, p.Tenant, p.User).Scan(&p.ProfileID, &zone, &active, &p.Currency)
		if e == nil && !active {
			// A user deactivated over REST loses every token at once (D33-20);
			// the token check maps this to INVALID_SESSION_ID.
			e = errInactiveUser
		}
	}
	if e != nil {
		return e
	}
	if p.Location, e = time.LoadLocation(zone); e != nil {
		return errBadZone
	}
	perms, ok := s.permsCache().Get(p.Tenant, key, rev)
	if !ok {
		if p.Role != "" {
			perms, rev, e = policy.RoleProfilePermissions(ctx, q, p.Tenant, p.Role)
		} else {
			perms, rev, e = policy.LoadPermissions(ctx, q, p.Tenant, p.User)
		}
		if e != nil {
			return e
		}
		s.permsCache().Put(p.Tenant, key, rev, perms)
	}
	p.Perms = perms
	return nil
}

var errBadZone = errors.New("time zone does not load")

func (s *Store) permsCache() *policy.Cache {
	if s.perms == nil { // a Store built without a constructor (tests)
		return &policy.Cache{}
	}
	return s.perms
}
