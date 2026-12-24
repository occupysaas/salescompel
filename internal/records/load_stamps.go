package records

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

// A load records, per mapped record, when it last wrote it, so a later
// SystemModstamp means a SalesCompel edit (Plan 84, "Conflicts"). Hooks,
// cascades, restores and roll-ups also move the stamps of rows the load did
// not name. A load-mode Tx notes those rows with their stamp from before the
// write, so the load can follow its own writes without hiding an edit that
// came before them.

// Stamped is a row a load-mode write restamped besides the record it was
// given, with its SystemModstamp before this Tx first restamped it.
type Stamped struct {
	ID     string
	Before time.Time
}

type stampKey struct{}

type stampSet struct {
	before map[string]time.Time
	order  []string
}

func (s *stampSet) add(id string, at time.Time) {
	if s.before == nil {
		s.before = map[string]time.Time{}
	}
	if _, seen := s.before[id]; seen {
		return
	}
	s.before[id] = at
	s.order = append(s.order, id)
}

// TakeStamped returns the rows noted since the last call, each once, and
// forgets them. A row whose write rolled back may be listed; its stamp is
// unchanged, so following it hides nothing.
func (t *Tx) TakeStamped() []Stamped {
	if t.stamps == nil || len(t.stamps.order) == 0 {
		return nil
	}
	out := make([]Stamped, 0, len(t.stamps.order))
	for _, id := range t.stamps.order {
		out = append(out, Stamped{id, t.stamps.before[id]})
	}
	t.stamps = &stampSet{}
	return out
}

// withStamps gives a load-mode Tx's writes its stamp collector.
func (t *Tx) withStamps(ctx context.Context) context.Context {
	if !t.principal.Load {
		return ctx
	}
	if t.stamps == nil {
		t.stamps = &stampSet{}
	}
	return context.WithValue(ctx, stampKey{}, t.stamps)
}

func stampsOf(ctx context.Context, p Principal) *stampSet {
	s, ok := ctx.Value(stampKey{}).(*stampSet)
	if !p.Load || !ok {
		return nil
	}
	return s
}

// noteStamps reads the stamps of table's rows that match where (with $1 the
// tenant) before a write moves them. It does nothing outside a load.
func noteStamps(ctx context.Context, db database, p Principal, table, where string, args ...any) error {
	s := stampsOf(ctx, p)
	if s == nil {
		return nil
	}
	rows, err := db.Query(ctx, "SELECT id,system_modstamp FROM "+table+" WHERE tenant_id=$1 AND ("+where+")", append([]any{p.Tenant}, args...)...)
	if err != nil {
		return dbError(err)
	}
	type stamp struct {
		ID string
		At time.Time
	}
	found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[stamp])
	if err != nil {
		return dbError(err)
	}
	for _, r := range found {
		s.add(r.ID, r.At)
	}
	return nil
}

// noteRows notes the rows of a set of objects, live or (bin) in the recycle bin.
func noteRows(ctx context.Context, db database, p Principal, set binSet, bin bool) error {
	if stampsOf(ctx, p) == nil {
		return nil
	}
	for _, name := range set.objects() {
		o, err := p.Catalog.Object(name)
		if err != nil {
			return err
		}
		table := o.TableSQL()
		if bin {
			table = metadata.BinTableSQL(o)
		}
		if err := noteStamps(ctx, db, p, table, "id=ANY($2)", slices.Clone(set[name])); err != nil {
			return err
		}
	}
	return nil
}

// noteLinks notes the live rows whose lookups a delete clears or a restore
// sets back.
func noteLinks(ctx context.Context, db database, p Principal, links []Link) error {
	if stampsOf(ctx, p) == nil || len(links) == 0 {
		return nil
	}
	set := binSet{}
	for _, l := range links {
		set[l.Object] = append(set[l.Object], l.ID)
	}
	return noteRows(ctx, db, p, set, false)
}
