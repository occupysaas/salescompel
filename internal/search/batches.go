package search

import (
	"context"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/soql"
	"sort"
)

const rankBatchSize = 500

type rankedRecord struct {
	row    map[string]any
	match  rankedMatch
	omitID bool
}
type resultStream interface{ next() (*rankedRecord, error) }

// Only one SQL rank batch and its security-filtered records stay in memory.
// SQL OFFSET advances through *matches*, while skip/left count visible rows.
// There is no total candidate cap: an entirely hidden batch still advances.
type rankStream struct {
	fetch                  func(int) ([]rankedMatch, error)
	load                   func([]rankedMatch) (map[string]map[string]any, error)
	skip, left, offset, at int
	exhausted, omitID      bool
	batch                  []rankedMatch
	rows                   map[string]map[string]any
}

func (s *rankStream) next() (*rankedRecord, error) {
	if s.left <= 0 {
		return nil, nil
	}
	for {
		for s.at < len(s.batch) {
			m := s.batch[s.at]
			s.at++
			row, ok := s.rows[m.id]
			if !ok {
				continue
			}
			if s.skip > 0 {
				s.skip--
				continue
			}
			s.left--
			return &rankedRecord{row: row, match: m, omitID: s.omitID}, nil
		}
		if s.exhausted {
			return nil, nil
		}
		batch, e := s.fetch(s.offset)
		if e != nil {
			return nil, e
		}
		s.offset += len(batch)
		s.exhausted = len(batch) < rankBatchSize
		s.batch = batch
		s.at = 0
		if len(batch) == 0 {
			return nil, nil
		}
		s.rows, e = s.load(batch)
		if e != nil {
			return nil, e
		}
	}
}

func newRankStream(ctx context.Context, tx pgx.Tx, exec policy.ExecutionContext, snap metadata.Snapshot, o metadata.Object, q soql.Query, req Request, limit int, omitID bool) *rankStream {
	skip := 0
	if q.Offset != nil {
		skip = *q.Offset
	}
	zero, batch := 0, rankBatchSize
	q.Offset = &zero
	q.Limit = &batch
	return &rankStream{skip: skip, left: limit, omitID: omitID,
		fetch: func(offset int) ([]rankedMatch, error) { return matches(ctx, tx, exec.Principal, o, req, true, offset) },
		load: func(found []rankedMatch) (map[string]map[string]any, error) {
			ids := make([]string, len(found))
			for i, m := range found {
				ids[i] = m.id
			}
			result, e := soql.RunAST(ctx, tx, exec, snap, &q, soql.Options{RestrictIDs: ids, BatchSize: rankBatchSize})
			if e != nil {
				return nil, e
			}
			rows := map[string]map[string]any{}
			for _, r := range result.Records {
				rows[r["Id"].(string)] = r
			}
			return rows, nil
		},
	}
}

type sliceStream struct {
	rows []rankedRecord
	at   int
}

func (s *sliceStream) next() (*rankedRecord, error) {
	if s.at == len(s.rows) {
		return nil, nil
	}
	r := &s.rows[s.at]
	s.at++
	return r, nil
}

// ORDER BY selects the page through SOQL over membership only. The uncommon
// internal combination of explicit ORDER BY and cross-object relevance still
// ranks that selected page, preserving its existing selection semantics.
func orderedStream(ctx context.Context, tx pgx.Tx, exec policy.ExecutionContext, snap metadata.Snapshot, o metadata.Object, q soql.Query, req Request, limit int, omitID, across bool) (resultStream, error) {
	found, e := matches(ctx, tx, exec.Principal, o, req, false, 0)
	if e != nil {
		return nil, e
	}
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
	rows := make([]rankedRecord, len(result.Records))
	wanted := map[string]int{}
	for i, r := range result.Records {
		id := r["Id"].(string)
		rows[i] = rankedRecord{row: r, match: rankedMatch{id: id}, omitID: omitID}
		wanted[id] = i
	}
	if across {
		for offset := 0; len(wanted) > 0; {
			batch, e := matches(ctx, tx, exec.Principal, o, req, true, offset)
			if e != nil {
				return nil, e
			}
			for _, m := range batch {
				if i, ok := wanted[m.id]; ok {
					rows[i].match = m
					delete(wanted, m.id)
				}
			}
			if len(batch) < rankBatchSize {
				break
			}
			offset += len(batch)
		}
		sort.SliceStable(rows, func(i, j int) bool { return higher(rows[i].match, rows[j].match) })
	}
	return &sliceStream{rows: rows}, nil
}

// Merge sorted per-object streams. Only the winning stream advances, so its
// next SQL batch is fetched when needed rather than truncating a candidate set.
func collectStreams(streams []resultStream, across bool, limit int) ([]map[string]any, error) {
	out := []map[string]any{}
	emit := func(r *rankedRecord) {
		if r.omitID {
			delete(r.row, "Id")
		}
		out = append(out, r.row)
	}
	if !across {
		for _, s := range streams {
			for len(out) < limit {
				r, e := s.next()
				if e != nil {
					return nil, e
				}
				if r == nil {
					break
				}
				emit(r)
			}
		}
		return out, nil
	}
	if limit == 0 {
		return out, nil
	}
	heads := make([]*rankedRecord, len(streams))
	for i, s := range streams {
		r, e := s.next()
		if e != nil {
			return nil, e
		}
		heads[i] = r
	}
	for len(out) < limit {
		best := -1
		for i, r := range heads {
			if r != nil && (best < 0 || higher(r.match, heads[best].match)) {
				best = i
			}
		}
		if best < 0 {
			break
		}
		emit(heads[best])
		if len(out) == limit {
			break
		}
		r, e := streams[best].next()
		if e != nil {
			return nil, e
		}
		heads[best] = r
	}
	return out, nil
}
