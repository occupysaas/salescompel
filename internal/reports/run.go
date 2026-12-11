package reports

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/contract"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/soql"
)

type Column struct {
	Path  string `json:"path"`
	Label string `json:"label"`
	Type  string `json:"type"`
}
type Totals struct {
	Count    int64     `json:"count"`
	Measures []*string `json:"measures"`
}
type Group struct {
	Key   []string `json:"key"`
	Label []string `json:"label"`
	Totals
	Groups []Group `json:"groups"`
	Rows   [][]any `json:"rows"`
}
type Result struct {
	Columns       []Column   `json:"columns"`
	HiddenColumns []string   `json:"hiddenColumns"`
	Groupings     []Grouping `json:"groupings"`
	Groups        []Group    `json:"groups"`
	Total         Totals     `json:"total"`
	Rows          [][]any    `json:"rows"`
	Truncated     bool       `json:"truncated"`
	// CurrencyIsoCode is the currency of the currency totals in a
	// multi-currency tenant: the running user's (Plan 54).
	CurrencyIsoCode string `json:"currencyIsoCode,omitempty"`
}
type RunOptions struct {
	DetailLimit int
	// TotalsOnly skips all detail queries, leaving rows empty and Truncated false.
	TotalsOnly bool
}

// Run loads both query results as the viewer inside the caller's transaction.
// spec: rpt-03, rpt-04, rpt-06, rpt-07
func Run(ctx context.Context, tx pgx.Tx, exec policy.ExecutionContext, snap metadata.Snapshot, d Definition, opt RunOptions) (result Result, err error) {
	// Groupings are copied because catalog validation normalizes defaults in place.
	d.Groupings = append([]Grouping{}, d.Groupings...)
	visible, columns, hidden, e := checkAccess(snap, d, exec.Principal.Perms)
	if e != nil {
		return Result{}, e
	}
	if _, e = Validate(snap, d); e != nil {
		return Result{}, e
	}
	visible.Groupings = d.Groupings
	// Lookup labels are data dependencies and require the same access as explicit paths.
	for _, g := range d.Groupings {
		for _, expr := range groupExpressions(snap, d, g) {
			if len(expr) > 0 && expr[len(expr)-1] != ')' {
				p := resolved(snap, d, expr)
				if !readable(p, exec.Principal.Perms) {
					return Result{}, accessError(pathLabel(p))
				}
			}
		}
	}
	// These bounded interactive queries spend more time compiling the sharing
	// predicates with PostgreSQL JIT than executing them. Restore the caller's
	// setting before returning; access policy and SQL still belong to RunAST.
	var previousJIT string
	if e = tx.QueryRow(ctx, "SELECT current_setting('jit')").Scan(&previousJIT); e != nil {
		return Result{}, reportStorageError()
	}
	if _, e = tx.Exec(ctx, "SET LOCAL jit=off"); e != nil {
		return Result{}, reportStorageError()
	}
	defer func() {
		if _, restoreErr := tx.Exec(ctx, "SELECT set_config('jit',$1,true)", previousJIT); restoreErr != nil && err == nil {
			result = Result{}
			err = reportStorageError()
		}
	}()
	query := func(text string) (soql.Result, error) {
		q, e := soql.Parse(text)
		if e != nil {
			return soql.Result{}, safeQueryError(e)
		}
		result, e := soql.RunAST(ctx, tx, exec, snap, q, soql.Options{BatchSize: 2000})
		return result, safeQueryError(e)
	}
	text, e := totalsSOQL(snap, visible, exec.Principal.User)
	if e != nil {
		return Result{}, e
	}
	aggregate, e := query(text)
	if e != nil {
		return Result{}, e
	}
	out, e := rollup(snap, visible, aggregate.Records)
	if e != nil {
		return Result{}, e
	}
	convertTotals(snap, visible, exec.Principal, &out)
	out.Columns = columns
	out.HiddenColumns = hidden
	if opt.TotalsOnly || (d.Format == "Summary" && !d.ShowDetails) {
		return out, nil
	}
	limit := opt.DetailLimit
	if limit <= 0 || limit > 2000 {
		limit = 2000
	}
	text, e = detailSOQL(snap, visible, exec.Principal.User, limit)
	if e != nil {
		return Result{}, e
	}
	// OFFSET 0 selects the engine's bounded, locator-free execution path.
	detail, e := query(text + " OFFSET 0")
	if e != nil {
		return Result{}, e
	}
	// The engine caps a page at 2,000, while totals cover all matching rows.
	// Truncation uses the exact aggregate count, including a 2,001st match.
	out.Truncated = int64(limit) < out.Total.Count
	rows := detail.Records
	if len(rows) > limit {
		rows = rows[:limit]
	}
	attachDetails(&out, snap, visible, rows)
	return out, nil
}

func reportStorageError() error {
	return contract.Problem(500, "SERVER_UNAVAILABLE", "Storage operation failed")
}

// Keep engine messages and field diagnostics (which may include literals) out
// of report and dashboard responses while preserving the engine error code.
// spec: rpt-03, dsh-02
func safeQueryError(e error) error {
	if e == nil {
		return nil
	}
	var api *contract.APIError
	if errors.As(e, &api) {
		message := "Invalid report query"
		if api.Code == "QUERY_TOO_COMPLICATED" && api.Message == "aggregate query exceeds the group limit; narrow the query" {
			message = "This report has more than 2,000 groups. Add filters or change the groupings."
		}
		return contract.Problem(api.Status, api.Code, message)
	}
	return reportStorageError()
}
