package load

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/records"
)

// IDMap maps the run's source org's record IDs to target IDs (spec "The ID
// map"). Rows live in sc_load.id_map, unique per source ID and per target,
// and are written in the transaction that creates the target.
//
// Some sources share a target the map can't hold twice (queues and skipped
// users owned by the --as user, profiles without a match, a user another
// source already maps to). Bind keeps those in sc_load.id_alias, which is
// tenant-wide like the map but has no target uniqueness, so a source
// resolves the same way in every run. Lookup reads both.
//
// The cache is an optimization only; call Reset after a transaction that
// wrote through the map rolls back.
type IDMap struct {
	tenant, sourceOrg, runID string
	cache                    map[string]mapped
	rowNo                    int64
}

type mapped struct {
	target, object string
	alias          bool
}

// NewIDMap is the ID map for r's tenant and source org.
func NewIDMap(r *Run) *IDMap {
	return &IDMap{tenant: r.Tenant, sourceOrg: r.SourceOrg, runID: r.ID, cache: map[string]mapped{}}
}

// Reset drops the cache.
func (m *IDMap) Reset() { m.cache = map[string]mapped{} }

// Lookup finds sourceID (15 or 18 characters) in the map, then in the
// aliases. A malformed ID is not found.
func (m *IDMap) Lookup(ctx context.Context, tx pgx.Tx, sourceID string) (target, object string, ok bool, err error) {
	target, object, _, ok, err = m.LookupKind(ctx, tx, sourceID)
	return
}

// LookupKind also reports whether the target came from an alias.
func (m *IDMap) LookupKind(ctx context.Context, tx pgx.Tx, sourceID string) (target, object string, alias, ok bool, err error) {
	id, valid := normalizeID(sourceID)
	if !valid {
		return "", "", false, false, nil
	}
	if v, hit := m.cache[id]; hit {
		return v.target, v.object, v.alias, true, nil
	}
	// The map wins over an alias for the same source ID.
	err = tx.QueryRow(ctx, `SELECT target_id,object,priority=1 FROM (
		SELECT target_id,object,0 AS priority FROM sc_load.id_map WHERE tenant_id=$1 AND source_org=$2 AND source_id=$3
		UNION ALL SELECT target_id,object,1 FROM sc_load.id_alias WHERE tenant_id=$1 AND source_org=$2 AND source_id=$3) m
		ORDER BY priority LIMIT 1`,
		m.tenant, m.sourceOrg, id).Scan(&target, &object, &alias)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", false, false, nil
	}
	if err != nil {
		return "", "", false, false, err
	}
	m.cache[id] = mapped{target, object, alias}
	return target, object, alias, true, nil
}

// Put adds a row. A second target for one source, or a second source for
// one target, is a unique violation.
func (m *IDMap) Put(ctx context.Context, tx pgx.Tx, sourceID, object, targetID string) error {
	return m.insert(ctx, tx, sourceID, object, targetID, false)
}

// Bind maps sourceID to targetID unless it is already mapped: a Put when no
// source maps to targetID yet, else an alias.
func (m *IDMap) Bind(ctx context.Context, tx pgx.Tx, sourceID, object, targetID string) error {
	if _, _, found, err := m.Lookup(ctx, tx, sourceID); err != nil || found {
		return err
	}
	var used bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM sc_load.id_map WHERE tenant_id=$1 AND target_id=$2)", m.tenant, targetID).Scan(&used); err != nil {
		return err
	}
	if !used {
		return m.Put(ctx, tx, sourceID, object, targetID)
	}
	return m.insert(ctx, tx, sourceID, object, targetID, true)
}

func (m *IDMap) insert(ctx context.Context, tx pgx.Tx, sourceID, object, targetID string, alias bool) error {
	id, ok := normalizeID(sourceID)
	if !ok {
		return fmt.Errorf("load: malformed source ID %q", sourceID)
	}
	sql := "INSERT INTO sc_load.id_map(tenant_id,source_org,source_id,object,target_id,run_id,written_at) VALUES($1,$2,$3,$4,$5,$6,now())"
	if alias {
		sql = "INSERT INTO sc_load.id_alias(tenant_id,source_org,source_id,object,target_id,run_id) VALUES($1,$2,$3,$4,$5,$6)"
	}
	_, err := tx.Exec(ctx, sql, m.tenant, m.sourceOrg, id, object, targetID, m.runID)
	if err == nil {
		m.cache[id] = mapped{targetID, object, alias}
	}
	return err
}

// Touch records the transaction time used for SystemModstamp by the records layer.
func (m *IDMap) Touch(ctx context.Context, tx pgx.Tx, targetIDs ...string) error {
	if len(targetIDs) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `UPDATE sc_load.id_map SET written_at=now()
		WHERE tenant_id=$1 AND source_org=$2 AND target_id=ANY($3) AND written_at IS DISTINCT FROM now()`,
		m.tenant, m.sourceOrg, targetIDs)
	return err
}

// TouchClean follows rows a write restamped besides the record it was given
// (hook side writes, cascades, restores, roll-ups). A row whose stamp was
// already past written_at before the write held a SalesCompel edit; moving
// written_at would hide it, so that row keeps its baseline.
func (m *IDMap) TouchClean(ctx context.Context, tx pgx.Tx, stamps []records.Stamped) error {
	if len(stamps) == 0 {
		return nil
	}
	ids := make([]string, len(stamps))
	before := make([]time.Time, len(stamps))
	for i, s := range stamps {
		ids[i], before[i] = s.ID, s.Before
	}
	_, err := tx.Exec(ctx, `UPDATE sc_load.id_map m SET written_at=now()
		FROM unnest($3::text[],$4::timestamptz[]) s(id,before)
		WHERE m.tenant_id=$1 AND m.source_org=$2 AND m.target_id=s.id
		AND (m.written_at IS NULL OR s.before<=m.written_at) AND m.written_at IS DISTINCT FROM now()`,
		m.tenant, m.sourceOrg, ids, before)
	return err
}

// WrittenAt returns the last load write, if the mapping has a conflict baseline.
func (m *IDMap) WrittenAt(ctx context.Context, tx pgx.Tx, sourceID string) (time.Time, bool, error) {
	id, valid := normalizeID(sourceID)
	if !valid {
		return time.Time{}, false, nil
	}
	var stamp time.Time
	err := tx.QueryRow(ctx, `SELECT written_at FROM sc_load.id_map
		WHERE tenant_id=$1 AND source_org=$2 AND source_id=$3 AND written_at IS NOT NULL`,
		m.tenant, m.sourceOrg, id).Scan(&stamp)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	return stamp, err == nil, err
}

// LookupRun finds the target of sourceID only when this run's own pass 1,
// or that of an abandoned run it takes over (ownRunsSQL), created it as
// object: no aliases, no completed runs, no cache.
func (m *IDMap) LookupRun(ctx context.Context, tx pgx.Tx, sourceID, object string) (target string, ok bool, err error) {
	id, valid := normalizeID(sourceID)
	if !valid {
		return "", false, nil
	}
	err = tx.QueryRow(ctx, "SELECT target_id FROM sc_load.id_map WHERE tenant_id=$1 AND source_org=$2 AND source_id=$3 AND object=$5 AND run_id IN "+ownRunsSQL("$1", "$4"),
		m.tenant, m.sourceOrg, id, m.runID, object).Scan(&target)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	return target, err == nil, err
}

// atRow scopes a copy to the matching records pass row. This lets pass two
// use the (run_id, object, row_no) key instead of scanning outcomes by ID.
func (m IDMap) atRow(n int64) *IDMap {
	m.rowNo = n
	return &m
}

// LookupTouched finds a mapping this run inserted, updated or restored.
// Updates and restores leave the original run_id on the mapping; inserts
// by an abandoned run this run takes over count (ownRunsSQL).
func (m *IDMap) LookupTouched(ctx context.Context, tx pgx.Tx, sourceID, object string) (target string, ok bool, err error) {
	id, valid := normalizeID(sourceID)
	if !valid {
		return "", false, nil
	}
	query := `SELECT m.target_id FROM sc_load.id_map m
		WHERE m.tenant_id=$1 AND m.source_org=$2 AND m.source_id=$3 AND m.object=$4
		AND (m.run_id IN ` + ownRunsSQL("$1", "$5") + ` OR EXISTS (SELECT FROM sc_load.row_outcomes o
			WHERE o.tenant_id=m.tenant_id AND o.run_id=$5 AND o.object=m.object
			AND o.source_id=m.source_id AND o.outcome IN ($6,$7)`
	args := []any{m.tenant, m.sourceOrg, id, object, m.runID, kindUpdated, kindRestored}
	if m.rowNo > 0 {
		query += " AND o.row_no=$8"
		args = append(args, m.rowNo)
	}
	err = tx.QueryRow(ctx, query+"))", args...).Scan(&target)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	return target, err == nil, err
}
