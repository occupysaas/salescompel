package workflow

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"sync"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/formula"
	"salescompel/internal/metadata"
)

const tenant = "nullif(current_setting('salescompel.tenant_id',true),'')"

// Read one statement snapshot for all four tables, preserving XML order.
const readSet = `WITH rules AS (
 SELECT * FROM sc_setup.workflow_rules WHERE tenant_id=` + tenant + ` AND ($1='' OR tenant_id=$1) AND lower(sobject_type)=lower($2)
), refs AS (
 SELECT a.rule_id,a.trigger_key,jsonb_agg(jsonb_build_object('Name',a.name,'Type',a.kind) ORDER BY a.position) AS actions
 FROM sc_setup.workflow_action_refs a JOIN rules r ON a.tenant_id=r.tenant_id AND a.rule_id=r.id GROUP BY a.rule_id,a.trigger_key
), timers AS (
 SELECT t.rule_id,jsonb_agg(jsonb_build_object('ID',t.id,'Offset',t.time_length,'Field',t.field,'Unit',t.unit,'Actions',a.actions) ORDER BY t.position) AS timed
 FROM sc_setup.workflow_time_triggers t JOIN rules r ON t.tenant_id=r.tenant_id AND t.rule_id=r.id
 LEFT JOIN refs a ON a.rule_id=t.rule_id AND a.trigger_key=t.id GROUP BY t.rule_id
), actions AS (
 SELECT * FROM sc_setup.workflow_actions WHERE tenant_id=` + tenant + ` AND ($1='' OR tenant_id=$1) AND lower(sobject_type)=lower($2)
)
SELECT jsonb_build_object('Object',$2::text,'Rules',(SELECT jsonb_agg(jsonb_build_object(
 'ID',r.id,'Object',r.sobject_type,'Name',r.name,'Position',r.position,'Trigger',r.trigger_type,
 'Active',r.active,'DeclaredActive',r.declared_active,'Formula',r.formula,'BooleanFilter',r.boolean_filter,
 'Criteria',nullif(r.criteria,'[]'::jsonb),'Actions',a.actions,'Timed',t.timed,'DeployedBy',r.deployed_by) ORDER BY r.position)
 FROM rules r LEFT JOIN refs a ON a.rule_id=r.id AND a.trigger_key='' LEFT JOIN timers t ON t.rule_id=r.id),
 'Updates',coalesce((SELECT jsonb_object_agg(name,payload) FROM actions WHERE kind='FieldUpdate'),'{}'),
 'Tasks',coalesce((SELECT jsonb_object_agg(name,payload) FROM actions WHERE kind='Task'),'{}'),
 'Others',coalesce((SELECT jsonb_object_agg(kind||':'||name,payload) FROM actions WHERE kind NOT IN ('Task','FieldUpdate')),'{}'),
 'MessageSources',coalesce((SELECT jsonb_object_agg(name,source) FROM actions WHERE kind='OutboundMessage'),'{}'))`

func read(ctx context.Context, q formula.Querier, object, scopedTenant string) ([]byte, error) {
	// Use the session tenant even when the caller supplied a snapshot.
	rows, err := q.Query(ctx, readSet, scopedTenant, object)
	if err != nil {
		return nil, err
	}
	return pgx.CollectExactlyOneRow(rows, pgx.RowTo[[]byte])
}

func Load(ctx context.Context, q formula.Querier, object string) (Set, error) {
	raw, err := read(ctx, q, object, "")
	if err != nil {
		return Set{}, err
	}
	return decode(raw)
}

// decode turns the row of readSet into a Set. The payload of an outbound
// message holds only its name, so its content comes from the stored element.
func decode(raw []byte) (Set, error) {
	var row struct {
		Set
		MessageSources map[string]string
	}
	if err := json.Unmarshal(raw, &row); err != nil {
		return Set{}, err
	}
	s := row.Set
	s.Messages = make(map[string]OutboundMessage, len(row.MessageSources))
	for name, source := range row.MessageSources {
		s.Messages[name] = parseOutbound(name, source)
	}
	return s, nil
}

type cacheKey struct {
	tenant, object string
	revision       int64
}

type entry struct {
	raw []byte
	s   Set
}

var cache = struct {
	sync.Mutex
	entries map[cacheKey]entry
}{entries: map[cacheKey]entry{}}

// Cached reuses decoding when the current transaction sees the same rows.
// A revision alone cannot distinguish a rolled-back write from a subsequent
// transaction that reaches the same revision. Return caller-owned slices and maps.
func Cached(ctx context.Context, q formula.Querier, snap *metadata.Snapshot, object string) (*Set, error) {
	o, err := snap.Object(object)
	if err != nil {
		return nil, err
	}
	raw, err := read(ctx, q, o.Name, snap.Tenant)
	if err != nil {
		return nil, err
	}
	k := cacheKey{snap.Tenant, o.Name, snap.Revision}
	cache.Lock()
	defer cache.Unlock()
	e, ok := cache.entries[k]
	if !ok || !bytes.Equal(e.raw, raw) {
		e = entry{raw: raw}
		if e.s, err = decode(raw); err != nil {
			return nil, err
		}
		if len(cache.entries) >= 1000 {
			clear(cache.entries)
		}
		cache.entries[k] = e
	}
	s := e.s
	s.Updates = maps.Clone(s.Updates)
	s.Tasks = maps.Clone(s.Tasks)
	s.Others = maps.Clone(s.Others)
	s.Messages = maps.Clone(s.Messages)
	for name, m := range s.Messages {
		m.Fields = slices.Clone(m.Fields)
		s.Messages[name] = m
	}
	s.Rules = slices.Clone(s.Rules)
	for i := range s.Rules {
		r := &s.Rules[i]
		r.Actions = slices.Clone(r.Actions)
		r.Criteria = slices.Clone(r.Criteria)
		r.Timed = slices.Clone(r.Timed)
		for j := range r.Timed {
			r.Timed[j].Actions = slices.Clone(r.Timed[j].Actions)
		}
	}
	return &s, nil
}
