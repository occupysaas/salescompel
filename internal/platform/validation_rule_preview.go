package platform

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/formula"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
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

// ruleTestTimeout bounds each statement of a rule test, and ruleTestLimit
// the whole run across its pages; tests shorten them.
var (
	ruleTestTimeout = "30s"
	ruleTestLimit   = 30 * time.Second
)

// testHookRuleTest, when set, runs once a rule test has its own deadline
// (tests end the request's 15 s bound there, or the client's request).
var testHookRuleTest func()

// ruleTestContext lets a rule test run past the request's 15 s bound and the
// server's write timeout, up to ruleTestLimit. It still ends when the client
// goes away.
func ruleTestContext(ctx context.Context, w http.ResponseWriter) (context.Context, context.CancelFunc) {
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(ruleTestLimit + 10*time.Second))
	out, cancel := longContext(ctx, ruleTestLimit)
	if testHookRuleTest != nil {
		testHookRuleTest()
	}
	return out, cancel
}

// ruleTestFault turns a run that ran out of time, by its deadline or a
// statement timeout, into 503 REQUEST_RUNNING_TOO_LONG. A client that went
// away keeps the error it caused.
func ruleTestFault(request, run context.Context, err error) error {
	if err == nil {
		return nil
	}
	if client, ok := request.Value(clientKey{}).(context.Context); ok && client.Err() != nil {
		return err
	}
	var pgErr *pgconn.PgError
	if errors.Is(run.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &pgErr) && pgErr.Code == "57014") {
		return problem(503, "REQUEST_RUNNING_TOO_LONG", "Validation rule test timed out")
	}
	return err
}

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
	if !records.Readable(p, obj.Name) {
		return out, problem(403, "INSUFFICIENT_ACCESS", "You can't read "+obj.Name+" records")
	}
	if p.Tenant != p.Catalog.Tenant {
		// Globals and VLOOKUP read the catalog's tenant for p.User.
		return out, errors.New("rule test: principal tenant differs from its catalog's")
	}
	resolver := storedRuleResolver{formula.NewTableResolver(p.Catalog, "r", time.Now(), p.Location, 3)}
	resolver.BindUser(p.User)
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
