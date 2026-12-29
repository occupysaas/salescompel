package platform

import (
	"context"

	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"

	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/callout"
	"salescompel/internal/credkeys"
	"salescompel/internal/files"
	"salescompel/internal/layout"
	"salescompel/internal/listviews"
	"salescompel/internal/mail"
	"salescompel/internal/mail/bounce"
	"salescompel/internal/metadata"
	"salescompel/internal/metadeploy"
	"salescompel/internal/migration"
	"salescompel/internal/policy"
	"salescompel/internal/records"
)

//go:embed schema.sql
var schema string

type Store struct {
	sidePool     *sidePool
	mailer       mail.Sender
	bounces      bounce.Base // the zero value tracks no bounces
	pool         *pgxpool.Pool
	auth         *pgxpool.Pool
	tx           pgx.Tx
	passwordWork chan struct{}
	perms        *policy.Cache // effective permissions by revision
	// gqlSchemas caches built GraphQL schemas by tenant, catalog revision and
	// caller access; nil builds one per request.
	gqlSchemas *gqlSchemaCache
	// uncounted is set only on the copy that the operator's export reads
	// through in-process: its requests use no daily allowance (D48-24).
	uncounted bool
	// keys are the operator's credential keys (D104-05), nil when none are
	// set. The metadata worker and import load seal a legacy password with them.
	keys *credkeys.Ring
	// callouts is the process's callout runtime (SetCalloutClient), nil when
	// the store makes no callouts.
	callouts *callout.Runtime
	// runEngine runs the metadata worker's engine; nil runs e.Run. A test
	// sets it to see that the worker converts stored credentials first.
	runEngine func(context.Context, *metadeploy.Engine) error
	// afterCredentialSecrets runs after a Setup secret write's identity
	// transaction commits and before its records transaction commits; nil
	// in production. A test sets it.
	afterCredentialSecrets func()
}

func OpenOperator(ctx context.Context, url string) (*Store, error) {
	if url == "" {
		return nil, errors.New("MIGRATION_DATABASE_URL required")
	}
	pool, e := pgxpool.New(ctx, url)
	if e != nil {
		return nil, errors.New("invalid database configuration")
	}
	var owner bool
	if e = pool.QueryRow(ctx, "SELECT pg_has_role(current_user,'salescompel_owner','MEMBER')").Scan(&owner); e != nil || !owner {
		pool.Close()
		return nil, errors.New("operator connection requires salescompel_owner membership")
	}
	if e = migration.CheckHead(ctx, pool); e != nil {
		pool.Close()
		return nil, e
	}
	records.SetBlobStore(files.NewPostgres(pool)) // file bodies, for requests and the bulk worker
	return &Store{sidePool: new(sidePool), pool: pool, passwordWork: make(chan struct{}, 4), perms: &policy.Cache{}, gqlSchemas: newGQLSchemaCache()}, nil
}
func (s *Store) Close() {
	s.pool.Close()
	if s.sidePool != nil {
		s.sidePool.close()
	}
	if s.auth != nil && s.auth != s.pool {
		s.auth.Close()
	}
}
func digest(token string) string { v := sha256.Sum256([]byte(token)); return hex.EncodeToString(v[:]) }
func (s *Store) Provision(ctx context.Context, token string, p Principal) error {
	if len(token) < 16 || p.Tenant == "" || p.User == "" || (p.Role != "admin" && p.Role != "restricted") {
		return errors.New("token must be at least 16 characters; tenant, user and valid role required")
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "INSERT INTO tenants(id) VALUES($1) ON CONFLICT DO NOTHING", p.Tenant); err != nil {
		return err
	}
	seeded, err := metadata.SeedTenant(ctx, tx, p.Tenant)
	if err != nil {
		return err
	}
	// Seed with a new catalog, even when OAuth app creation inserted the tenant.
	// Later user creation must preserve administrator layout deletions.
	if seeded {
		if err = layout.SeedDefaults(ctx, tx, p.Tenant); err != nil {
			return err
		}
		if err = listviews.EnsureTenant(ctx, tx, p.Tenant); err != nil {
			return err
		}
		if err = seedSearchCompletion(ctx, tx, p.Tenant); err != nil {
			return err
		}
	}
	// A token cannot silently be reassigned to a different principal.
	_, err = tx.Exec(ctx, "INSERT INTO principals(token_hash,tenant_id,user_id,role) VALUES($1,$2,$3,$4) ON CONFLICT(token_hash) DO NOTHING", digest(token), p.Tenant, p.User, p.Role)
	if err != nil {
		return err
	}
	var actual Principal
	err = tx.QueryRow(ctx, "SELECT tenant_id,user_id,role FROM principals WHERE token_hash=$1", digest(token)).Scan(&actual.Tenant, &actual.User, &actual.Role)
	if err != nil {
		return err
	}
	if actual.Tenant != p.Tenant || actual.User != p.User || actual.Role != p.Role {
		return errors.New("token already assigned")
	}
	return tx.Commit(ctx)
}
func (s *Store) Authenticate(ctx context.Context, token string) (Principal, error) {
	return s.AuthenticateAt(ctx, token, time.Now())
}

// SetCurrency changes a tenant's corporate currency (operator store only).
func (s *Store) SetCurrency(ctx context.Context, tenant, code string) error {
	return metadata.SetCurrency(ctx, s.pool, tenant, code)
}

// EnableMultiCurrency turns on multiple currencies for a tenant (Plan 54,
// operator store only). It can't be undone.
func (s *Store) EnableMultiCurrency(ctx context.Context, tenant string) error {
	if tenant == "" {
		return errors.New("tenant required")
	}
	return metadata.EnableMultiCurrency(ctx, s.pool, tenant)
}

// SetOrgDefaults changes a tenant's default time zone, locale and language
// (operator store only).
func (s *Store) SetOrgDefaults(ctx context.Context, tenant string, d metadata.OrgDefaults) error {
	return metadata.SetOrgDefaults(ctx, s.pool, tenant, d)
}

func (s *Store) EnablePersonAccounts(ctx context.Context, tenant string) error {
	if tenant == "" {
		return errors.New("tenant required")
	}
	return metadata.EnablePersonAccounts(ctx, s.pool, tenant)
}
