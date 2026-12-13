package platform

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/formula"
	"salescompel/internal/metadata"
	soqlpkg "salescompel/internal/soql"
)

type ruleRecord struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type ruleCounts struct {
	Total   int          `json:"total"`
	Failing int          `json:"failing"`
	Records []ruleRecord `json:"records"`
}

// Stored records are existing rows. Prior-value calls are rejected before evaluation.
type storedRuleResolver struct{ *formula.TableResolver }

func (storedRuleResolver) IsNewColumn() string { return "FALSE" }
func (storedRuleResolver) PriorColumn([]metadata.Field, metadata.Field) (string, error) {
	return "", errors.New("stored record has no prior value")
}

// ruleTestTimeout bounds each statement of a rule test; tests shorten it.
var ruleTestTimeout = "30s"

// evaluateRule counts the stored rows of c.Object that p can read and that
// fail the rule. A runtime error counts as failing, as it does on save.
func evaluateRule(ctx context.Context, tx pgx.Tx, p Principal, c *formula.Checked) (ruleCounts, error) {
	out := ruleCounts{Records: []ruleRecord{}}
	if _, err := tx.Exec(ctx, "SELECT set_config('statement_timeout', $1, true)", ruleTestTimeout); err != nil {
		return out, err
	}
	obj, err := p.Catalog.Object(c.Object)
	if err != nil {
		return out, err
	}
	resolver := storedRuleResolver{formula.NewTableResolver(p.Catalog, "r", time.Now(), p.Location, 3)}
	expr, err := c.SQL(resolver)
	if err != nil {
		return out, err
	}
	name := "r.id"
	for _, f := range obj.Fields {
		if f.NameField && f.Column != "" {
			name = "coalesce(r." + pgx.Identifier{f.Column}.Sanitize() + "::text,r.id)"
			break
		}
	}
	args := append([]any{p.Tenant, ""}, resolver.Args()...)
	filter := soqlpkg.SharingClause(&p, "r", obj, soqlpkg.LevelRead, func(v any) int { args = append(args, v); return len(args) })
	if filter != "" {
		filter = " AND (" + filter + ")"
	}
	sql := "SELECT id,name,coalesce((result).v,false) OR (result).e FROM (SELECT r.id," + name + " AS name," + expr + " AS result FROM " + obj.TableSQL() + " AS r" + resolver.Joins() + " WHERE r.tenant_id=$1 AND r.id>$2" + filter + " ORDER BY r.id LIMIT 500) page ORDER BY id"
	for {
		rows, err := tx.Query(ctx, sql, args...)
		if err != nil {
			return out, err
		}
		n := 0
		for rows.Next() {
			var rec ruleRecord
			var failed bool
			if err = rows.Scan(&rec.ID, &rec.Name, &failed); err != nil {
				rows.Close()
				return out, err
			}
			args[1] = rec.ID
			n++
			out.Total++
			if failed {
				out.Failing++
				if len(out.Records) < 20 {
					out.Records = append(out.Records, rec)
				}
			}
		}
		if err = rows.Err(); err != nil {
			return out, err
		}
		if n < 500 {
			return out, nil
		}
	}
}
