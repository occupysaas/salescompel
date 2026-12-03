package search

import (
	"context"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/contract"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/soql"
	"sort"
	"time"
)

type ObjectSearch struct{ Query *soql.Query }
type Request struct {
	Terms             Terms
	In                FieldClass     // empty means all field classes
	Objects           []ObjectSearch // empty means every searchable readable object
	Limit             int
	LimitSet          bool // distinguishes explicit LIMIT 0 from the default
	RankAcrossObjects bool // parameterizedSearch ranks across explicit objects too
}

func storageError() error {
	return contract.Problem(500, "SERVER_UNAVAILABLE", "Storage operation failed")
}

// Execute considers every index match, then delegates filtering and record
// shaping to SOQL. Limits and offsets count only rows SOQL makes visible.
func Execute(ctx context.Context, tx pgx.Tx, exec policy.ExecutionContext, snap metadata.Snapshot, req Request) ([]map[string]any, error) {
	if e := exec.Validate(); e != nil {
		return nil, e
	}
	if req.In != "" && req.In != ClassName && req.In != ClassEmail && req.In != ClassPhone && req.In != ClassOther {
		return nil, malformedTerms()
	}
	overall := req.Limit
	if overall < 0 || (overall == 0 && !req.LimitSet) || overall > 2000 {
		overall = 2000
	}
	objects := req.Objects
	if len(objects) == 0 {
		for _, o := range snap.Objects {
			if o.Searchable && exec.Principal.Perms.Object(o.Name).Read {
				objects = append(objects, ObjectSearch{Query: &soql.Query{From: soql.Name(o.Name)}})
			}
		}
	}
	out := []map[string]any{}
	ranks := map[string]rankedMatch{}
	for _, object := range objects {
		if object.Query == nil {
			return nil, malformedTerms()
		}
		q := *object.Query
		if len(q.GroupBy) > 0 || q.Having != nil {
			return nil, malformedTerms()
		}
		for _, item := range q.Select {
			if _, ok := item.(*soql.Aggregate); ok {
				return nil, malformedTerms()
			}
		}
		for _, item := range q.OrderBy {
			if _, ok := item.Value.(*soql.Aggregate); ok {
				return nil, malformedTerms()
			}
		}
		o, e := snap.Object(string(q.From))
		if e != nil {
			return nil, e
		}
		if !o.Searchable || !exec.Principal.Perms.Object(o.Name).Read {
			if len(req.Objects) > 0 {
				return nil, contract.Invalid("INVALID_TYPE", "Unsupported object")
			}
			continue
		}
		q.Select = append([]soql.SelectItem(nil), q.Select...)
		hasID := false
		for _, item := range q.Select {
			if f, ok := item.(*soql.FieldRef); ok && len(f.Path) == 1 && equalID(f.Path[0]) {
				hasID = true
			}
		}
		omitID := len(q.Select) > 0 && !hasID
		if !hasID {
			q.Select = append(q.Select, &soql.FieldRef{Path: []string{"Id"}})
		}
		// Validate projections and predicates even when no index rows match.
		if _, e = soql.Bind(&q, snap, exec.Principal, time.Now); e != nil {
			return nil, e
		}
		ranked := needsRanking(&q, req)
		found, e := matches(ctx, tx, exec.Principal, o, req, ranked)
		if e != nil {
			return nil, e
		}
		limit := 200
		if q.Limit != nil {
			limit = *q.Limit
		}
		if limit > overall {
			limit = overall
		}
		if limit == 0 {
			continue
		}
		var records []map[string]any
		if len(q.OrderBy) > 0 {
			ids := make([]string, len(found))
			for i, m := range found {
				ids[i] = m.id
			}
			q.Limit = &limit
			if q.Offset == nil {
				zero := 0
				q.Offset = &zero
			}
			result, e := soql.RunAST(ctx, tx, exec, snap, &q, soql.Options{RestrictIDs: ids, BatchSize: 2000})
			if e != nil {
				return nil, e
			}
			records = result.Records
		} else {
			records, e = loadRanked(ctx, tx, exec, snap, q, found, limit)
			if e != nil {
				return nil, e
			}
		}
		if ranked {
			for _, m := range found {
				ranks[m.id] = m
			}
		}
		if omitID {
			for _, record := range records {
				delete(record, "Id")
			}
		}
		out = append(out, records...)
	}
	if len(req.Objects) == 0 || req.RankAcrossObjects {
		sort.SliceStable(out, func(i, j int) bool { return higher(ranks[out[i]["Id"].(string)], ranks[out[j]["Id"].(string)]) })
	}
	if len(out) > overall {
		out = out[:overall]
	}
	return out, nil
}

// Explicit object ordering does not use relevance, except when the caller
// explicitly requests relevance ordering across objects (parameterized search).
func needsRanking(q *soql.Query, req Request) bool {
	return len(q.OrderBy) == 0 || req.RankAcrossObjects
}

func equalID(s string) bool {
	return len(s) == 2 && (s[0] == 'I' || s[0] == 'i') && (s[1] == 'D' || s[1] == 'd')
}

func loadRanked(ctx context.Context, tx pgx.Tx, exec policy.ExecutionContext, snap metadata.Snapshot, q soql.Query, found []rankedMatch, limit int) ([]map[string]any, error) {
	skip := 0
	if q.Offset != nil {
		skip = *q.Offset
	}
	zero, batch := 0, 500
	q.Offset = &zero
	q.Limit = &batch
	out := []map[string]any{}
	for start := 0; start < len(found) && len(out) < limit; start += batch {
		end := start + batch
		if end > len(found) {
			end = len(found)
		}
		ids := make([]string, end-start)
		for i, m := range found[start:end] {
			ids[i] = m.id
		}
		result, e := soql.RunAST(ctx, tx, exec, snap, &q, soql.Options{RestrictIDs: ids, BatchSize: 500})
		if e != nil {
			return nil, e
		}
		byID := map[string]map[string]any{}
		for _, r := range result.Records {
			byID[r["Id"].(string)] = r
		}
		for _, id := range ids {
			if r, ok := byID[id]; ok {
				if skip > 0 {
					skip--
					continue
				}
				out = append(out, r)
				if len(out) == limit {
					break
				}
			}
		}
	}
	return out, nil
}
