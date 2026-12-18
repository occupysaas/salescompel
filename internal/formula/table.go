package formula

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

var rootIdentifier = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

// TableResolver resolves live-table columns and tenant-scoped parent joins.
// Share one resolver per query to reuse joins and allocate bind parameters. Two resolvers with the same root would generate colliding aliases.
type TableResolver struct {
	snap     *metadata.Snapshot
	prefix   string
	err      error
	rootSQL  string
	aliases  map[string]string
	joins    strings.Builder
	args     []any
	firstArg int
	now      time.Time
	zone     *time.Location
	user     string
}

// BindUser sets the running user's id that user globals read. A resolver
// with no user fails the SQL of a formula that reads one.
func (t *TableResolver) BindUser(id string) { t.user = id }

// Tenant binds the snapshot's tenant.
func (t *TableResolver) Tenant() string {
	if t.snap == nil {
		return "NULL::text" // NewTableResolver already recorded the error.
	}
	return t.Arg(t.snap.Tenant) + "::text"
}

// User binds the id given to BindUser, or records a configuration error.
func (t *TableResolver) User() string {
	if t.user == "" {
		if t.err == nil {
			t.err = fmt.Errorf("formula reads the running user, but no user is bound")
		}
		return "NULL::text"
	}
	return t.Arg(t.user) + "::text"
}

func (t *TableResolver) fault() error { return t.err }

// NewTableResolver requires a snapshot and a plain lowercase root identifier.
// Column reports configuration errors.
func NewTableResolver(snap *metadata.Snapshot, root string, now time.Time, zone *time.Location, firstArg int) *TableResolver {
	if zone == nil {
		zone = time.UTC
	}
	r := &TableResolver{snap: snap, now: now, zone: zone, firstArg: firstArg, aliases: make(map[string]string)}
	switch {
	case snap == nil:
		r.err = fmt.Errorf("table resolver requires a snapshot")
	case !rootIdentifier.MatchString(root) || len(root) > 63:
		r.err = fmt.Errorf("invalid root alias %q", root)
	default:
		r.rootSQL = pgx.Identifier{root}.Sanitize()
		r.prefix = root + "_j"
		if zone != time.UTC {
			name := zone.String()
			loaded, err := time.LoadLocation(name)
			if name == "" || name == "Local" || err != nil || !sameZone(zone, loaded) {
				r.err = fmt.Errorf("invalid IANA time zone %q", name)
			}
		}
	}
	return r
}

// zoneProbes are fixed instants spanning DST rules in both hemispheres and
// several eras; a zone agrees with its loaded IANA namesake when every probe
// has the same offset and abbreviation. Location's own fields include a cache
// that depends on when it was loaded, so the structs are never compared.
var zoneProbes = []time.Time{
	time.Date(1950, 1, 15, 12, 0, 0, 0, time.UTC), time.Date(1990, 7, 15, 12, 0, 0, 0, time.UTC),
	time.Date(2007, 3, 11, 9, 30, 0, 0, time.UTC), time.Date(2024, 1, 15, 12, 0, 0, 0, time.UTC),
	time.Date(2024, 7, 15, 12, 0, 0, 0, time.UTC), time.Date(2024, 11, 3, 8, 30, 0, 0, time.UTC),
	time.Date(2038, 1, 15, 12, 0, 0, 0, time.UTC), time.Date(2038, 7, 15, 12, 0, 0, 0, time.UTC),
}

func sameZone(a, b *time.Location) bool {
	for _, p := range zoneProbes {
		an, ao := p.In(a).Zone()
		bn, bo := p.In(b).Zone()
		if an != bn || ao != bo {
			return false
		}
	}
	return true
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
	if t.err != nil {
		return "", t.err
	}
	root := t.rootSQL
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
		obj, err := t.snap.Object(step.ReferenceTo[0])
		if err != nil {
			return "", fmt.Errorf("relationship %s: %w", step.Name, err)
		}
		alias := t.prefix + strconv.Itoa(len(t.aliases)+1)
		if len(alias) > 63 {
			return "", fmt.Errorf("join alias exceeds 63 bytes")
		}
		fmt.Fprintf(&t.joins, " LEFT JOIN %s AS %s ON %s.tenant_id = %s.tenant_id AND %s.id = %s.%s", obj.TableSQL(), alias, alias, root, alias, prev, pgx.Identifier{step.Column}.Sanitize())
		t.aliases[key] = alias
		prev = alias
	}
	return prev + "." + pgx.Identifier{f.Column}.Sanitize(), nil
}
