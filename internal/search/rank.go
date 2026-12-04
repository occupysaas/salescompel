package search

import (
	"context"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/soql"
	"strings"
	"time"
)

// Name matches get a fixed boost over the best matching readable field.
const nameBoost = 1.0

type rankedMatch struct {
	id       string
	rank     float64
	modified time.Time
}

func matchArgs(p policy.Principal, o metadata.Object, req Request, ranked bool) []any {
	fields := []string{}
	for _, f := range o.Fields {
		class, ok := Classify(o, f)
		if ok && p.Perms.FieldRead(o.Name, f) && (req.In == "" || class == req.In) {
			fields = append(fields, f.ID)
		}
	}
	if len(fields) == 0 {
		return nil
	}
	args := []any{p.Tenant, o.ID, fields, req.Terms.TSQuery()}
	if ranked {
		args = append(args, nameBoost)
	}
	return args
}

// Membership stays in the record query: the semijoin avoids materializing
// every matching ID in Go and sending that array back to PostgreSQL.
func membershipRestriction(p policy.Principal, o metadata.Object, req Request) *soql.Statement {
	args := matchArgs(p, o, req, false)
	if args == nil {
		return &soql.Statement{SQL: "SELECT NULL::text WHERE FALSE"}
	}
	return &soql.Statement{SQL: matchSQL(o, false), Args: args}
}

// Score only the already selected, security-filtered ORDER BY page. Empty
// pages never turn into an unrestricted rank query.
func selectedRanks(ctx context.Context, tx pgx.Tx, p policy.Principal, o metadata.Object, req Request, ids []string) ([]rankedMatch, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	args := matchArgs(p, o, req, true)
	if args == nil {
		return nil, nil
	}
	args = append(args, ids)
	rows, e := tx.Query(ctx, selectedRankSQL(o), args...)
	if e != nil {
		return nil, storageError()
	}
	return collectMatches(rows, true)
}

func collectMatches(rows pgx.Rows, ranked bool) ([]rankedMatch, error) {
	out, e := pgx.CollectRows(rows, func(r pgx.CollectableRow) (rankedMatch, error) {
		var m rankedMatch
		var modified *time.Time
		if !ranked {
			e := r.Scan(&m.id)
			return m, e
		}
		e := r.Scan(&m.id, &m.rank, &modified)
		if modified != nil {
			m.modified = *modified
		}
		return m, e
	})
	if e != nil {
		return nil, storageError()
	}
	return out, nil
}
func higher(a, b rankedMatch) bool {
	if a.rank != b.rank {
		return a.rank > b.rank
	}
	if !a.modified.Equal(b.modified) {
		return a.modified.After(b.modified)
	}
	return a.id < b.id
}

// The same readable-field and tenant predicates govern both membership and
// relevance. Membership leaves ordering and LIMIT/OFFSET entirely to SOQL.
const matchSource = ` FROM sc_search.field_terms t
 WHERE t.tenant_id=$1 AND t.object_id=$2 AND t.field_id=ANY($3::text[]) AND t.terms @@ to_tsquery('simple',$4)`

func matchSQL(o metadata.Object, ranked bool) string {
	if ranked {
		return rankSQL(o)
	}
	// Record IDs have bytewise identity, matching ranked stream ordering. The
	// explicit collation also permits a hash semijoin instead of one record-
	// table index probe per match when match selectivity is underestimated.
	return `SELECT t.record_id COLLATE "C"` + matchSource
}

// Rank readable index fields before touching record rows. Without a catalog
// timestamp no join is needed: SOQL loads records and applies sharing before
// counting any limit/offset. With a timestamp, materialize one rank per record
// first, avoiding a join for every matching field (and bad nested-loop plans
// immediately after bulk indexing). Both relations retain tenant RLS.
func rankSQL(o metadata.Object) string         { return rankQuery(o, false) }
func selectedRankSQL(o metadata.Object) string { return rankQuery(o, true) }
func rankQuery(o metadata.Object, selected bool) string {
	rank := `SELECT t.record_id COLLATE "C" AS record_id,
 (max(ts_rank_cd(t.terms,to_tsquery('simple',$4))) + CASE WHEN bool_or(t.field_class='name') THEN $5::float8 ELSE 0 END)::float8 AS score`
	source := matchSource
	if selected {
		source += ` AND t.record_id=ANY($6::text[])`
	}
	source += ` GROUP BY t.record_id COLLATE "C"`
	for _, f := range o.Fields {
		if strings.EqualFold(f.Name, "LastModifiedDate") {
			modified := "r." + pgx.Identifier{f.Column}.Sanitize()
			return "WITH ranked AS MATERIALIZED (" + rank + source + `)
 SELECT t.record_id,t.score,` + modified + ` FROM ranked t JOIN ` + o.TableSQL() + ` r ON r.tenant_id=$1 AND r.id=t.record_id
 ORDER BY 2 DESC,` + modified + ` DESC NULLS LAST,t.record_id COLLATE "C" ASC`
		}
	}
	return rank + ",NULL::timestamptz" + source + ` ORDER BY 2 DESC,t.record_id COLLATE "C" ASC`
}
