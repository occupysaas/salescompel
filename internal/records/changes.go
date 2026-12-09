package records

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/soql"
)

// DeletedRecord is one entry of getDeleted: a record in the bin and when it
// was deleted.
type DeletedRecord struct {
	ID          string
	DeletedDate time.Time
}

// replicationWindow is how far back start may reach (D30-18).
const replicationWindow = 30 * 24 * time.Hour

// maxTransactionLag bounds how long a write can be in flight: every request
// runs under a 15-second context (platform.timeBound) and its rollback under
// 5 more, so a transaction that began at t is visible by t+20s or never.
// Audit stamps are the transaction's start time, but a row is visible only at
// commit, so latestDateCovered stays this far behind now: a change committed
// later cannot carry a stamp before it (D30-19). A design choice.
const maxTransactionLag = 30 * time.Second

func replicationDate(msg string) error {
	return invalid("INVALID_REPLICATION_DATE", msg)
}

// changeRange validates a getUpdated/getDeleted range for object (D30-18,
// D30-19) and returns the object, the earliestDateAvailable, the
// latestDateCovered, and whether the range can hold rows. Comparisons run on
// whole seconds (D30-08).
func (t *Tx) changeRange(ctx context.Context, object string, start, end time.Time, deleted bool) (o Object, earliest, latest time.Time, rows bool, err error) {
	p := t.principal
	o, err = p.Catalog.Object(object)
	if err != nil || !Readable(p, o.Name) {
		return o, earliest, latest, false, problem(404, "NOT_FOUND", "Object not found")
	}
	var now time.Time
	var created *time.Time
	if err = t.db.QueryRow(ctx, "SELECT now()").Scan(&now); err != nil {
		return o, earliest, latest, false, dbError(err)
	}
	err = t.db.QueryRow(ctx, "SELECT created_at FROM sc_catalog.settings WHERE tenant_id=$1", p.Tenant).Scan(&created)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return o, earliest, latest, false, dbError(err)
	}
	earliest = now.Add(-replicationWindow).UTC().Truncate(time.Minute)
	if created != nil {
		earliest = created.UTC().Truncate(time.Minute)
	}
	if deleted {
		// Rows the bin has physically removed cannot be listed: start must
		// lie after the latest of them. One second past the mark cut to the
		// second is above the mark itself (comparisons are whole seconds), so
		// a start at the reported value misses no removed row; the value
		// lies at most a second ahead of now.
		var through *time.Time
		err = t.db.QueryRow(ctx, "SELECT max(purged_through) FROM sc_setup.bin_purged WHERE tenant_id=$1 AND object_name=$2", p.Tenant, o.Name).Scan(&through)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return o, earliest, latest, false, dbError(err)
		}
		if through != nil {
			if after := through.UTC().Truncate(time.Second).Add(time.Second); after.After(earliest) {
				earliest = after
			}
		}
	}
	start, end = start.Truncate(time.Second), end.Truncate(time.Second)
	switch {
	case start.Before(now.Truncate(time.Second).Add(-replicationWindow)):
		return o, earliest, latest, false, replicationDate("startDate cannot be more than 30 days ago")
	case start.Before(earliest):
		return o, earliest, latest, false, replicationDate("startDate before org replication enabled date")
	}
	latest = end
	if settled := now.Add(-maxTransactionLag); settled.Before(end) {
		latest = settled
	}
	latest = latest.UTC().Truncate(time.Minute)
	return o, earliest.UTC(), latest, o.Replicateable && start.Before(end), nil
}

// readSQL is the caller's read predicate on row alias r of o, as queries
// apply it, or TRUE.
func readSQL(p Principal, o Object, add func(any) int) string {
	if c := soql.SharingClause(&p, "r", o, soql.LevelRead, add); c != "" {
		return "COALESCE(" + c + ",FALSE)"
	}
	return "TRUE"
}

// rangeSQL restricts column to [start, end] on whole seconds.
func rangeSQL(column string, start, end time.Time, add func(any) int) string {
	lo, hi := start.Truncate(time.Second), end.Truncate(time.Second).Add(time.Second)
	return "r." + column + ">=$" + strconv.Itoa(add(lo)) + " AND r." + column + "<$" + strconv.Itoa(add(hi))
}

// Updated lists the ids of live rows of object whose SystemModstamp is in
// [start, end] and that the caller can read, ascending (D30-16), with the
// latestDateCovered.
func (t *Tx) Updated(ctx context.Context, object string, start, end time.Time) ([]string, time.Time, error) {
	o, _, latest, rows, err := t.changeRange(ctx, object, start, end, false)
	if err != nil || !rows {
		return []string{}, latest, err
	}
	args := []any{t.principal.Tenant}
	add := func(v any) int { args = append(args, v); return len(args) }
	r, err := t.db.Query(ctx, "SELECT r.id FROM "+o.TableSQL()+" r WHERE r.tenant_id=$1 AND "+rangeSQL("system_modstamp", start, end, add)+
		" AND "+readSQL(t.principal, o, add)+" ORDER BY r.id COLLATE \"C\"", args...)
	if err != nil {
		return nil, latest, dbError(err)
	}
	ids := []string{}
	var id string
	if _, err = pgx.ForEachRow(r, []any{&id}, func() error { ids = append(ids, id); return nil }); err != nil {
		return nil, latest, dbError(err)
	}
	return ids, latest, nil
}

// Deleted lists the bin rows of object, roots and cascaded rows alike, that
// the caller can read and whose deleted_date is in [start, end] and within the
// retention (D30-17), ascending by id, with the earliestDateAvailable and the
// latestDateCovered.
func (t *Tx) Deleted(ctx context.Context, object string, start, end time.Time) ([]DeletedRecord, time.Time, time.Time, error) {
	o, earliest, latest, rows, err := t.changeRange(ctx, object, start, end, true)
	if err != nil || !rows {
		return []DeletedRecord{}, earliest, latest, err
	}
	args := []any{t.principal.Tenant}
	add := func(v any) int { args = append(args, v); return len(args) }
	r, err := t.db.Query(ctx, "SELECT r.id,r.deleted_date FROM "+metadata.BinTableSQL(o)+" r WHERE r.tenant_id=$1 AND r.deleted_date>=now()-interval '"+binRetention+"' AND "+
		rangeSQL("deleted_date", start, end, add)+" AND "+readSQL(t.principal, o, add)+" ORDER BY r.id COLLATE \"C\"", args...)
	if err != nil {
		return nil, earliest, latest, dbError(err)
	}
	out := []DeletedRecord{}
	var d DeletedRecord
	if _, err = pgx.ForEachRow(r, []any{&d.ID, &d.DeletedDate}, func() error { out = append(out, d); return nil }); err != nil {
		return nil, earliest, latest, dbError(err)
	}
	return out, earliest, latest, nil
}
