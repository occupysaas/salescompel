package dashboards

import (
	"context"
	"errors"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/contract"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/reports"
)

func failed(status, code, message string) ComponentResult {
	return ComponentResult{Status: status, Error: &contract.APIError{Code: code, Message: message}, Rows: []ComponentRow{}}
}
func componentError(e error) ComponentResult {
	var api *contract.APIError
	if errors.As(e, &api) {
		return failed("error", api.Code, api.Message)
	}
	return failed("error", "SERVER_UNAVAILABLE", "Storage operation failed")
}
func value(t reports.Totals, measure int) *string {
	if measure == -1 {
		s := strconv.FormatInt(t.Count, 10)
		return &s
	}
	if measure < 0 || measure >= len(t.Measures) {
		return nil
	}
	return t.Measures[measure]
}

// Numeric measures compare exactly; text and ISO date measures compare lexically.
func compare(a, b *string, numeric bool) int {
	ar, aok := new(big.Rat).SetString(*a)
	br, bok := new(big.Rat).SetString(*b)
	if numeric && aok && bok {
		return ar.Cmp(br)
	}
	return strings.Compare(*a, *b)
}

// spec: dsh-01
func render(c Component, r reports.Result, numeric bool) ComponentResult {
	if c.Measure < -1 || c.Measure >= len(r.Total.Measures) {
		return componentError(integrity("measure"))
	}
	out := ComponentResult{Status: "ok", Rows: []ComponentRow{}}
	if c.Type == "Metric" {
		out.Value = value(r.Total, c.Measure)
		return out
	}
	for _, g := range r.Groups {
		out.Rows = append(out.Rows, ComponentRow{Label: g.Label[0], Value: value(g.Totals, c.Measure)})
	}
	sort.SliceStable(out.Rows, func(i, j int) bool {
		a, b := out.Rows[i].Value, out.Rows[j].Value
		if a == nil {
			return false
		}
		if b == nil {
			return true
		}
		n := compare(a, b, numeric)
		if c.SortDir == "ASC" {
			return n < 0
		}
		return n > 0
	})
	limit := 10
	if c.Type == "BarChart" {
		limit = 20
	}
	if len(out.Rows) > limit {
		out.More = len(out.Rows) - limit
		out.Rows = out.Rows[:limit]
	}
	return out
}

type sourceResult struct {
	report  reports.Report
	result  reports.Result
	failure *ComponentResult
}

// Run executes each distinct source once as the viewer. Savepoints isolate SQL
// failures too, so an aborted query cannot poison the other components.
// spec: dsh-01, dsh-02, fld-02
func Run(ctx context.Context, tx pgx.Tx, exec policy.ExecutionContext, snap metadata.Snapshot, p policy.Principal, id string) (RunResult, error) {
	d, e := load(ctx, tx, p, id, false)
	if e != nil {
		return RunResult{}, e
	}
	// The same principal authorizes the dashboard and every source query.
	exec.Principal = p
	out := RunResult{RanAt: time.Now().UTC(), Components: make([]ComponentResult, 0, len(d.Components))}
	sources := map[string]sourceResult{}
	for _, c := range d.Components {
		src, ok := sources[c.ReportID]
		if !ok {
			r, loadErr := reports.LoadForRun(ctx, tx, p, c.ReportID)
			src.report = r
			if loadErr != nil {
				var api *contract.APIError
				if errors.As(loadErr, &api) && api.Code == "NOT_FOUND" {
					var exists bool
					if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM sc_ui.reports WHERE tenant_id=$1 AND id=$2)`, p.Tenant, c.ReportID).Scan(&exists); e != nil {
						return RunResult{}, e
					}
					f := failed("deleted", "NOT_FOUND", "This report was deleted")
					if exists {
						f = failed("noAccess", "INSUFFICIENT_ACCESS", "You don't have access to this report's data")
					}
					src.failure = &f
				} else {
					f := componentError(loadErr)
					src.failure = &f
				}
			} else {
				sub, e := tx.Begin(ctx)
				if e != nil {
					return RunResult{}, e
				}
				src.result, e = reports.Run(ctx, sub, exec, snap, r.Definition, reports.RunOptions{TotalsOnly: true})
				if e != nil {
					f := componentError(e)
					src.failure = &f
					if rollbackErr := sub.Rollback(ctx); rollbackErr != nil {
						return RunResult{}, rollbackErr
					}
				} else if e = sub.Commit(ctx); e != nil {
					return RunResult{}, e
				}
			}
			sources[c.ReportID] = src
		}
		if src.failure != nil {
			out.Components = append(out.Components, *src.failure)
			continue
		}
		if e = validateComponent(c, src.report.Definition); e != nil {
			out.Components = append(out.Components, componentError(e))
			continue
		}
		numeric := c.Measure == -1
		if c.Measure >= 0 {
			base, _ := snap.Object(src.report.Definition.Object)
			path, _ := reports.ResolvePath(snap, base, src.report.Definition.Measures[c.Measure].Path)
			numeric = path.Field.Kind().Numeric()
		}
		out.Components = append(out.Components, render(c, src.result, numeric))
	}
	// All report queries precede writes: DeleteField locks revision/table/report
	// rows in that order. Sorting also gives concurrent dashboard runs one order.
	ids := []string{}
	for id, src := range sources {
		if src.failure == nil {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		if e = reports.MarkRun(ctx, tx, p, id); e != nil {
			// spec: dsh-02 — a source may disappear after its query completes.
			var api *contract.APIError
			if errors.As(e, &api) && api.Code == "NOT_FOUND" {
				continue
			}
			return RunResult{}, e
		}
	}
	return out, nil
}
