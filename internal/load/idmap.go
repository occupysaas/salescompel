package load

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// IDMap maps the run's source org's record IDs to target IDs (spec "The ID
// map"). Rows live in sc_load.id_map, unique per source ID and per target,
// and are written in the transaction that creates the target.
//
// Some sources share a target the map can't hold twice (queues and skipped
// users owned by the --as user, profiles without a match, a user an earlier
// source org already mapped). Bind keeps those as the run's redirects, a
// jsonb object in its sc_load.steps row (phase users, object redirects);
// Lookup reads both.
//
// The cache is an optimization only; call Reset after a transaction that
// wrote through the map rolls back.
type IDMap struct {
	tenant, sourceOrg, runID string
	cache                    map[string]mapped
	redirects                map[string]mapped // nil until read
}

type mapped struct{ target, object string }

// redirectStep is the sc_load.steps object that holds a run's redirects.
const redirectStep = "redirects"

// NewIDMap is the ID map for r's tenant and source org.
func NewIDMap(r *Run) *IDMap {
	return &IDMap{tenant: r.Tenant, sourceOrg: r.SourceOrg, runID: r.ID, cache: map[string]mapped{}}
}

// Reset drops the cache.
func (m *IDMap) Reset() { m.cache, m.redirects = map[string]mapped{}, nil }

// Lookup finds sourceID (15 or 18 characters). A malformed ID is not found.
func (m *IDMap) Lookup(ctx context.Context, tx pgx.Tx, sourceID string) (target, object string, ok bool, err error) {
	id, valid := normalizeID(sourceID)
	if !valid {
		return "", "", false, nil
	}
	if v, hit := m.cache[id]; hit {
		return v.target, v.object, true, nil
	}
	err = tx.QueryRow(ctx, "SELECT target_id,object FROM sc_load.id_map WHERE tenant_id=$1 AND source_org=$2 AND source_id=$3",
		m.tenant, m.sourceOrg, id).Scan(&target, &object)
	if err == nil {
		m.cache[id] = mapped{target, object}
		return target, object, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", "", false, err
	}
	if err = m.loadRedirects(ctx, tx); err != nil {
		return "", "", false, err
	}
	if v, hit := m.redirects[id]; hit {
		return v.target, v.object, true, nil
	}
	return "", "", false, nil
}

// Put adds a row. A second target for one source, or a second source for
// one target, is a unique violation.
func (m *IDMap) Put(ctx context.Context, tx pgx.Tx, sourceID, object, targetID string) error {
	id, ok := normalizeID(sourceID)
	if !ok {
		return fmt.Errorf("load: malformed source ID %q", sourceID)
	}
	_, err := tx.Exec(ctx, "INSERT INTO sc_load.id_map(tenant_id,source_org,source_id,object,target_id,run_id) VALUES($1,$2,$3,$4,$5,$6)",
		m.tenant, m.sourceOrg, id, object, targetID, m.runID)
	if err == nil {
		m.cache[id] = mapped{targetID, object}
	}
	return err
}

// Bind maps sourceID to targetID unless it is already mapped: a Put when no
// source maps to targetID yet, else a redirect.
func (m *IDMap) Bind(ctx context.Context, tx pgx.Tx, sourceID, object, targetID string) error {
	id, ok := normalizeID(sourceID)
	if !ok {
		return fmt.Errorf("load: malformed source ID %q", sourceID)
	}
	if _, _, found, err := m.Lookup(ctx, tx, id); err != nil || found {
		return err
	}
	var used bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM sc_load.id_map WHERE tenant_id=$1 AND target_id=$2)", m.tenant, targetID).Scan(&used); err != nil {
		return err
	}
	if !used {
		return m.Put(ctx, tx, id, object, targetID)
	}
	entry, err := json.Marshal(map[string][2]string{id: {object, targetID}})
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO sc_load.steps(run_id,tenant_id,phase,object,pass,counts) VALUES($1,$2,'users',$3,0,$4)
		ON CONFLICT(run_id,phase,object,pass) DO UPDATE SET counts=sc_load.steps.counts||excluded.counts`, m.runID, m.tenant, redirectStep, entry)
	if err == nil && m.redirects != nil {
		m.redirects[id] = mapped{targetID, object}
	}
	return err
}

func (m *IDMap) loadRedirects(ctx context.Context, tx pgx.Tx) error {
	if m.redirects != nil {
		return nil
	}
	var raw []byte
	err := tx.QueryRow(ctx, "SELECT counts FROM sc_load.steps WHERE tenant_id=$1 AND run_id=$2 AND phase='users' AND object=$3 AND pass=0",
		m.tenant, m.runID, redirectStep).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		m.redirects = map[string]mapped{}
		return nil
	}
	if err != nil {
		return err
	}
	var entries map[string][2]string
	if err = json.Unmarshal(raw, &entries); err != nil {
		return err
	}
	m.redirects = make(map[string]mapped, len(entries))
	for id, e := range entries {
		m.redirects[id] = mapped{e[1], e[0]}
	}
	return nil
}
