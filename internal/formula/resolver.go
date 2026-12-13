package formula

import "salescompel/internal/metadata"

// Resolver supplies trusted SQL identifiers and binds evaluation inputs.
type Resolver interface {
	Column(path []metadata.Field, f metadata.Field) (string, error)
	Arg(v any) string
	Now() string
	Zone() string
}
