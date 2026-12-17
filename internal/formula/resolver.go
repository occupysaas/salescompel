package formula

import (
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

// sizeResolver budgets for a fully escaped, quoted 63-byte PostgreSQL alias
// and the longest integer bind index. The bound column is known at compile time.
type sizeResolver struct{}

func (sizeResolver) Column(_ []metadata.Field, f metadata.Field) (string, error) {
	return strings.Repeat("x", 128) + "." + pgx.Identifier{f.Column}.Sanitize(), nil
}
func (sizeResolver) Arg(any) string { return "$9223372036854775807" }
func (r sizeResolver) Now() string  { return r.Arg(nil) + "::timestamptz" }
func (r sizeResolver) Zone() string { return r.Arg(nil) + "::text" }
func (r sizeResolver) User() string { return r.Arg(nil) + "::text" }
func (r sizeResolver) Tenant() string {
	return r.Arg(nil) + "::text"
}

// Resolver supplies trusted SQL identifiers and binds evaluation inputs.
// User and Tenant return the SQL of a bound text argument: the running
// user's id and the tenant id that globals read.
type Resolver interface {
	Column(path []metadata.Field, f metadata.Field) (string, error)
	Arg(v any) string
	Now() string
	Zone() string
	User() string
	Tenant() string
}
