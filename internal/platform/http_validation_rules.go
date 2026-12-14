package platform

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/formula"
	"salescompel/internal/jsonstrict"
	"salescompel/internal/metadata"
	"salescompel/internal/validation"
)

type ruleFields struct {
	Object       string `json:"object"`
	Name         string `json:"name"`
	Active       bool   `json:"active"`
	Description  string `json:"description"`
	Formula      string `json:"formula"`
	Message      string `json:"errorMessage"`
	DisplayField string `json:"errorDisplayField"`
}
type ruleView struct {
	ruleFields
	FullName   string    `json:"fullName"`
	Accepted   bool      `json:"accepted"`
	Problem    string    `json:"problem"`
	ModifiedBy string    `json:"modifiedBy"`
	ModifiedAt time.Time `json:"modifiedAt"`
}
type ruleDiagnostic struct {
	Message string `json:"message"`
	Line    int    `json:"line"`
	Col     int    `json:"col"`
}

func ruleDiagnostics(ps []formula.Problem) []ruleDiagnostic {
	out := make([]ruleDiagnostic, 0, len(ps))
	for _, p := range ps {
		out = append(out, ruleDiagnostic{p.Message, p.Pos.Line, p.Pos.Col})
	}
	return out
}
func viewRule(snap *metadata.Snapshot, r validation.Rule) ruleView {
	_, ps := validation.Check(snap, r)
	v := ruleView{ruleFields: ruleFields{r.Object, r.Name, r.Active, r.Description, r.Formula, r.Message, r.DisplayField}, FullName: r.FullName(), Accepted: len(ps) == 0, ModifiedBy: r.ModifiedBy, ModifiedAt: r.ModifiedAt}
	if len(ps) > 0 {
		v.Problem = ps[0].Message
	}
	return v
}
func checkRuleFormula(p Principal, obj, expr string) (*formula.Checked, []formula.Problem) {
	return validation.Check(p.Catalog, validation.Rule{Object: obj, Formula: expr})
}
func readRuleBody(r *http.Request, v any) error {
	raw, e := io.ReadAll(io.LimitReader(r.Body, (1<<20)+1))
	if e != nil || len(raw) > 1<<20 || jsonstrict.Decode(raw, v) != nil {
		return invalid("JSON_PARSER_ERROR", "Expected a JSON object")
	}
	return nil
}
func serveValidationRules(s *Store, p Principal, w http.ResponseWriter, r *http.Request, parts []string) {
	if !p.Perms.System().ModifyAllData {
		writeError(w, problem(403, "INSUFFICIENT_ACCESS", "Modify All Data is required"))
		return
	}
	if len(parts) > 1 {
		writeError(w, problem(404, "NOT_FOUND", "The requested resource does not exist"))
		return
	}
	name := ""
	if len(parts) == 1 {
		name = parts[0]
	}
	preview := name == "test" || name == "check"
	switch {
	case preview:
		if !method(w, r, "POST") {
			return
		}
	case name == "":
		if !method(w, r, "GET", "POST") {
			return
		}
	default:
		if !method(w, r, "GET", "PATCH", "DELETE") {
			return
		}
	}
	ctx := r.Context()
	if name == "test" {
		var cancel context.CancelFunc
		ctx, cancel = ruleTestContext(ctx, w)
		defer cancel()
	}
	var out any
	status := 200
	var err error
	if preview || r.Method == "GET" {
		err = s.withinTx(ctx, p, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(sc *Store, p Principal) error {
			if preview {
				var in struct {
					Object  string `json:"object"`
					Formula string `json:"formula"`
				}
				if e := readRuleBody(r, &in); e != nil {
					return e
				}
				checked, ps := checkRuleFormula(p, in.Object, in.Formula)
				if name == "check" {
					out = map[string]any{"ok": len(ps) == 0, "problems": ruleDiagnostics(ps)}
					return nil
				}
				if len(ps) > 0 {
					out = map[string]any{"message": ps[0].Message, "problems": ruleDiagnostics(ps)}
					status = 400
					return nil
				}
				if len(checked.Prior) > 0 {
					return invalid("INVALID_FIELD", "ISCHANGED and PRIORVALUE require a prior record")
				}
				var e error
				out, e = evaluateRule(ctx, sc.tx, p, checked)
				return e
			}
			if name != "" {
				row, e := validation.Get(ctx, sc.tx, p.Tenant, name)
				if e != nil {
					return e
				}
				out = viewRule(p.Catalog, row)
				return nil
			}
			rows, e := validation.List(ctx, sc.tx, p.Tenant, r.URL.Query().Get("object"))
			if e != nil {
				return e
			}
			views := make([]ruleView, 0, len(rows))
			for _, row := range rows {
				views = append(views, viewRule(p.Catalog, row))
			}
			out = views
			return nil
		})
	} else {
		err = metadata.OwnerTx(ctx, s.pool, p.Tenant, func(tx pgx.Tx) error {
			if r.Method == "DELETE" {
				status = 204
				return validation.Delete(ctx, tx, p.Tenant, name)
			}
			snap, e := metadata.LoadSnapshot(ctx, tx, p.Tenant)
			if e != nil {
				return e
			}
			var fields ruleFields
			if name != "" {
				old, e := validation.Get(ctx, tx, p.Tenant, name)
				if e != nil {
					return e
				}
				fields = viewRule(&snap, old).ruleFields
			}
			if e = readRuleBody(r, &fields); e != nil {
				return e
			}
			row := validation.Rule{Object: fields.Object, Name: fields.Name, Active: fields.Active, Description: fields.Description, Formula: fields.Formula, Message: fields.Message, DisplayField: fields.DisplayField}
			if e = validation.Validate(&snap, &row); e != nil {
				var api *APIError
				if errors.As(e, &api) {
					return e
				}
				return invalid("INVALID_FIELD", e.Error())
			}
			_, ps := validation.Check(&snap, row)
			for _, pr := range ps {
				if !validation.DeferredFeature(pr.Code) {
					out = map[string]any{"message": pr.Message, "problems": ruleDiagnostics(ps)}
					status = 400
					return nil
				}
			}
			if !strings.EqualFold(name, row.FullName()) {
				_, e = validation.Get(ctx, tx, p.Tenant, row.FullName())
				if e == nil {
					return invalid("DUPLICATE_VALUE", "A validation rule with this name already exists")
				}
				if !errors.Is(e, pgx.ErrNoRows) {
					return e
				}
				if name != "" {
					if e = validation.Delete(ctx, tx, p.Tenant, name); e != nil {
						return e
					}
				}
			}
			if _, e = validation.Save(ctx, tx, &snap, p.Tenant, p.User, row); e != nil {
				return e
			}
			row, e = validation.Get(ctx, tx, p.Tenant, row.FullName())
			if e != nil {
				return e
			}
			if name == "" {
				status = 201
			}
			out = viewRule(&snap, row)
			return nil
		})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		err = problem(404, "NOT_FOUND", "Validation rule not found")
	}
	if name == "test" {
		err = ruleTestFault(r.Context(), ctx, err)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	if status == 204 {
		w.WriteHeader(status)
		return
	}
	writeJSON(w, status, out)
}
