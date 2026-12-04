package search

import (
	"context"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/contract"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/soql"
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
func Execute(ctx context.Context, tx pgx.Tx, exec policy.ExecutionContext, snap metadata.Snapshot, req Request) (records []map[string]any, err error) {
	var cursors []*rankCursor
	defer func() {
		for _, c := range cursors {
			if e := c.close(); e != nil && err == nil {
				records = nil
				err = e
			}
		}
	}()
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
	across := len(req.Objects) == 0 || req.RankAcrossObjects
	streams := []resultStream{}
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
		if len(q.OrderBy) > 0 {
			stream, e := orderedStream(ctx, tx, exec, snap, o, q, req, limit, omitID, needsRanking(&q, req))
			if e != nil {
				return nil, e
			}
			streams = append(streams, stream)
		} else {
			streams = append(streams, newRankStream(ctx, tx, exec, snap, o, q, req, limit, omitID, &cursors))
		}
	}
	return collectStreams(streams, across, overall)
}

// Explicit object ordering does not use relevance unless the caller asks for
// relevance ordering across objects after selecting each object's ordered page.
func needsRanking(q *soql.Query, req Request) bool {
	return len(q.OrderBy) == 0 || req.RankAcrossObjects
}

func equalID(s string) bool {
	return len(s) == 2 && (s[0] == 'I' || s[0] == 'i') && (s[1] == 'D' || s[1] == 'd')
}
