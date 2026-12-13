package formula

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

// TableResolver resolves live-table columns and tenant-scoped parent joins.
// Snapshot supplies tenant-specific table names. Without it, standard objects
// can still be resolved.
type TableResolver struct {
	Snapshot *metadata.Snapshot
	root     string
	aliases  map[string]string
	joins    strings.Builder
	args     []any
	firstArg int
	now      time.Time
	zone     *time.Location
}

func NewTableResolver(root string, now time.Time, zone *time.Location, firstArg int) *TableResolver {
	if zone == nil {
		zone = time.UTC
	}
	return &TableResolver{root: root, now: now, zone: zone, firstArg: firstArg, aliases: make(map[string]string)}
}
func (t *TableResolver) Joins() string { return t.joins.String() }
func (t *TableResolver) Args() []any   { return t.args }
func (t *TableResolver) Arg(v any) string {
	n := t.firstArg + len(t.args)
	t.args = append(t.args, v)
	return "$" + strconv.Itoa(n)
}
func (t *TableResolver) Now() string  { return t.Arg(t.now) + "::timestamptz" }
func (t *TableResolver) Zone() string { return t.Arg(t.zone.String()) + "::text" }
func (t *TableResolver) Column(path []metadata.Field, f metadata.Field) (string, error) {
	root := pgx.Identifier{t.root}.Sanitize()
	prev := root
	key := ""
	for _, step := range path {
		key += "." + step.Name
		if alias, ok := t.aliases[key]; ok {
			prev = alias
			continue
		}
		if len(step.ReferenceTo) != 1 {
			return "", fmt.Errorf("ambiguous relationship %s", step.Name)
		}
		if t.Snapshot == nil {
			t.Snapshot = &metadata.Snapshot{Objects: metadata.StandardObjects()}
		}
		obj, err := t.Snapshot.Object(step.ReferenceTo[0])
		if err != nil {
			return "", fmt.Errorf("relationship %s: %w", step.Name, err)
		}
		alias := "p" + strconv.Itoa(len(t.aliases)+1)
		if alias == t.root {
			alias = "p_" + alias
		}
		fmt.Fprintf(&t.joins, " LEFT JOIN %s AS %s ON %s.tenant_id = %s.tenant_id AND %s.id = %s.%s", obj.TableSQL(), alias, alias, root, alias, prev, pgx.Identifier{step.Column}.Sanitize())
		t.aliases[key] = alias
		prev = alias
	}
	return prev + "." + pgx.Identifier{f.Column}.Sanitize(), nil
}
