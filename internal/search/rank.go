package search

import (
	"context"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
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

func matches(ctx context.Context, tx pgx.Tx, p policy.Principal, o metadata.Object, req Request) ([]rankedMatch, error) {
	fields := []string{}
	for _, f := range o.Fields {
		class, ok := Classify(o, f)
		if ok && p.Perms.FieldRead(o.Name, f) && (req.In == "" || class == req.In) {
			fields = append(fields, f.ID)
		}
	}
	if len(fields) == 0 {
		return nil, nil
	}
	rows, e := tx.Query(ctx, rankSQL(o), p.Tenant, o.ID, fields, req.Terms.TSQuery(), nameBoost)
	if e != nil {
		return nil, storageError()
	}
	out, e := pgx.CollectRows(rows, func(r pgx.CollectableRow) (rankedMatch, error) {
		var m rankedMatch
		var modified *time.Time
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

// Timestamp tie-breaking follows the catalog so lifecycle fields added later
// are picked up without assuming every record table already has audit columns.
func rankSQL(o metadata.Object) string {
	modified, group, order := "NULL::timestamptz", "", ""
	for _, f := range o.Fields {
		if strings.EqualFold(f.Name, "LastModifiedDate") {
			modified = "r." + pgx.Identifier{f.Column}.Sanitize()
			group = "," + modified
			order = modified + " DESC,"
			break
		}
	}
	return `SELECT t.record_id,
 (max(ts_rank_cd(t.terms,to_tsquery('simple',$4))) + CASE WHEN bool_or(t.field_class='name') THEN $5::float8 ELSE 0 END)::float8,
 ` + modified + ` FROM sc_search.field_terms t JOIN ` + o.TableSQL() + ` r ON r.tenant_id=t.tenant_id AND r.id=t.record_id
 WHERE t.tenant_id=$1 AND t.object_id=$2 AND t.field_id=ANY($3::text[]) AND t.terms @@ to_tsquery('simple',$4)
 GROUP BY t.record_id` + group + ` ORDER BY 2 DESC,` + order + `t.record_id ASC`
}
