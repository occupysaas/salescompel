package platform

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/oidc"
)

// AuthProvider is an OpenID Connect provider that signs people in to one
// organization (Plan 124). Its client secret is not stored: see
// SecretVariable.
type AuthProvider struct {
	Name, Tenant, Label, Issuer, ClientID string
	Match                                 string // "sub" or "email"
	Active                                bool
}

// AuthCallbackPath, with a provider's name after it, is where the provider
// sends people back to.
const AuthCallbackPath = "/services/authcallback/"

var authProviderName = regexp.MustCompile(`\A[a-z][a-z0-9-]{0,39}\z`)

// Validate checks everything but whether the organization exists.
func (p AuthProvider) Validate() error {
	switch {
	case !authProviderName.MatchString(p.Name):
		return errors.New("the name must be 1 to 40 lowercase letters, digits and -, starting with a letter")
	case p.Tenant == "":
		return errors.New("the organization is required")
	case strings.TrimSpace(p.Label) == "" || !utf8.ValidString(p.Label) || utf8.RuneCountInString(p.Label) > 80 || strings.ContainsFunc(p.Label, unicode.IsControl):
		return errors.New("the label must be 1 to 80 characters on one line")
	case p.ClientID == "" || len(p.ClientID) > 255 || strings.ContainsFunc(p.ClientID, unicode.IsControl):
		return errors.New("the client ID must be 1 to 255 characters")
	case p.Match != "sub" && p.Match != "email":
		return errors.New("match must be sub or email")
	}
	return oidc.CheckIssuer(p.Issuer)
}

// SecretVariable is the environment variable that serve reads the client
// secret of the named provider from.
func SecretVariable(name string) string {
	return "SALESCOMPEL_AUTH_SECRET_" + strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
}

// SetAuthProvider adds a provider, or changes the organization's own. A new
// one is active; a change keeps it as it was.
func (s *Store) SetAuthProvider(ctx context.Context, p AuthProvider) error {
	if e := p.Validate(); e != nil {
		return e
	}
	tag, e := s.authPool().Exec(ctx, `INSERT INTO auth_providers AS a (name,tenant_id,label,issuer,client_id,match) VALUES($1,$2,$3,$4,$5,$6)
		ON CONFLICT(name) DO UPDATE SET label=excluded.label,issuer=excluded.issuer,client_id=excluded.client_id,match=excluded.match
		WHERE a.tenant_id=excluded.tenant_id`, p.Name, p.Tenant, p.Label, p.Issuer, p.ClientID, p.Match)
	var pe *pgconn.PgError
	if errors.As(e, &pe) && pe.Code == "23503" {
		return errors.New("no such organization")
	}
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return errors.New("another organization uses this name; names are unique on the server")
	}
	return nil
}

const authProviderColumns = "SELECT name,tenant_id,label,issuer,client_id,match,active FROM auth_providers"

func (s *Store) authProviders(ctx context.Context, query string, args ...any) ([]AuthProvider, error) {
	rows, e := s.authPool().Query(ctx, query, args...)
	if e != nil {
		return nil, e
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (p AuthProvider, e error) {
		return p, row.Scan(&p.Name, &p.Tenant, &p.Label, &p.Issuer, &p.ClientID, &p.Match, &p.Active)
	})
}

// ListAuthProviders returns the organization's providers by name.
func (s *Store) ListAuthProviders(ctx context.Context, tenant string) ([]AuthProvider, error) {
	return s.authProviders(ctx, authProviderColumns+" WHERE tenant_id=$1 ORDER BY name", tenant)
}

// ActiveAuthProviders returns every organization's active providers by name.
func (s *Store) ActiveAuthProviders(ctx context.Context) ([]AuthProvider, error) {
	return s.authProviders(ctx, authProviderColumns+" WHERE active ORDER BY name")
}

func (s *Store) changeAuthProvider(ctx context.Context, statement string, args ...any) error {
	tag, e := s.authPool().Exec(ctx, statement, args...)
	if e == nil && tag.RowsAffected() != 1 {
		e = errors.New("the organization has no such provider")
	}
	return e
}

// EnableAuthProvider turns a provider on or off.
func (s *Store) EnableAuthProvider(ctx context.Context, tenant, name string, on bool) error {
	return s.changeAuthProvider(ctx, "UPDATE auth_providers SET active=$3 WHERE tenant_id=$1 AND name=$2", tenant, name, on)
}

// RemoveAuthProvider deletes a provider. Users keep their Federation IDs.
func (s *Store) RemoveAuthProvider(ctx context.Context, tenant, name string) error {
	return s.changeAuthProvider(ctx, "DELETE FROM auth_providers WHERE tenant_id=$1 AND name=$2", tenant, name)
}
