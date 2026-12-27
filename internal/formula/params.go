package formula

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

type mergeField struct {
	location
	name string
}

// mergeName is a flow merge reference. A segment after a dot may start with
// a digit, as an External Service output such as Call.200 or Call.2XX does
// (Plan 105, D105-06).
var mergeName = regexp.MustCompile(`^\$?[A-Za-z_][A-Za-z_0-9]*(\.[A-Za-z0-9_]+)*$`)

func (l *lexer) mergeToken(pos Pos) token {
	l.take() // !
	src := l.rest
	for l.rest != "" && l.peek() != '}' {
		l.take()
	}
	name := strings.TrimSpace(src[:len(src)-len(l.rest)])
	if l.rest == "" {
		return token{invalid, "Missing '}'", pos}
	}
	l.take()
	if !mergeName.MatchString(name) {
		return token{invalid, "Invalid merge reference", pos}
	}
	return token{mergeReference, name, pos}
}

type param struct {
	name string
	typ  Type
}

func (o Options) displayParam(name string) string {
	if o.DisplayParam != nil {
		return o.DisplayParam(name)
	}
	return name
}

// RewriteFlowReferences rewrites merge tokens and reports implicit prior-record reads by write functions.
func RewriteFlowReferences(src string, rewrite func(string) string) (string, bool, *Problem) {
	l := lexer{rest: src, pos: Pos{1, 1}, flow: true}
	var b strings.Builder
	remaining := src
	var usesPrior, writeName bool
	for {
		t := l.next()
		switch t.kind {
		case end:
			if b.Len() == 0 {
				return src, usesPrior, nil
			}
			b.WriteString(remaining)
			return b.String(), usesPrior, nil
		case invalid:
			p := parser{tok: t}
			p.syntax("")
			return src, false, &p.problems[0]
		case punctuation:
			if writeName && t.text == "(" {
				usesPrior = true
			}
		case mergeReference:
			ref := rewrite(t.text)
			if ref != t.text {
				consumed := remaining[:len(remaining)-len(l.rest)]
				begin := strings.LastIndex(consumed, "{!")
				b.WriteString(consumed[:begin])
				b.WriteString("{!" + ref + "}")
				remaining = l.rest
			}
		}
		writeName = t.kind == identifier && isWriteFunction(strings.ToUpper(t.text))
	}
}

// UnsupportedPath is the problem for a relationship path that Params doesn't declare.
func UnsupportedPath(ref string) string { return "Relationship path " + ref + " is unsupported" }

func (f *frame) bindParam(x *mergeField, t *typedNode) {
	name := strings.ToLower(x.name)
	if strings.HasPrefix(name, "$credential.") {
		// Never a flow resource, whatever the flow names its resources.
		f.fail(x.Pos(), CodeUnsupportedFunction, credentialOutsideHeader)
		return
	}
	typ, ok := f.opts.Params[name]
	if !ok && strings.Count(name, ".") > 1 {
		f.fail(x.Pos(), CodeUnsupportedFieldType, "%s", UnsupportedPath(f.opts.displayParam(x.name)))
		return
	}
	if !ok {
		f.fail(x.Pos(), CodeUnknownField, "Unknown flow reference %s", f.opts.displayParam(x.name))
		return
	}
	if typ < TNumber || typ > TDateTime {
		f.fail(x.Pos(), CodeUnsupportedFieldType, "Flow reference %s requires a scalar value", f.opts.displayParam(x.name))
		return
	}
	t.typ = typ
	t.paramIndex = f.paramIndex(name, typ)
}

func (f *frame) paramIndex(name string, typ Type) int {
	for i, p := range f.out.params {
		if p.name == name {
			return i
		}
	}
	f.out.params = append(f.out.params, param{name, typ})
	return len(f.out.params) - 1
}

// ParamNames lists the lower-case row keys needed by EvalParams, in first-use order.
func ParamNames(c *Checked) []string {
	names := make([]string, len(c.params))
	for i, p := range c.params {
		names[i] = p.name
	}
	return names
}

// Flow decimals retain intermediate precision until the executor formats an output.
var flowDecimal = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$`)

func paramText(typ Type, value any) (*string, bool) {
	if s, ok := value.(string); ok && typ == TNumber {
		return &s, flowDecimal.MatchString(s)
	}
	return cellText(typ, value)
}

// EvalParams evaluates every interview in one ordered query using bound column arrays.
// Rows use decimal strings for Number and Currency, strings for Text and YYYY-MM-DD dates,
// bool for Boolean, and RFC3339 strings or time.Time for DateTime. Use nil for null.
// For trigger functions, $record__prior must be non-nil on updates. Its field
// parameters use the same flattened keys as current record fields.
func EvalParams(ctx context.Context, q Querier, c *Checked, env Env, rows []map[string]any) ([]Result, error) {
	if c == nil || !c.flow {
		return nil, fmt.Errorf("expected a checked flow formula")
	}
	if len(rows) == 0 {
		return []Result{}, nil
	}
	r := NewTableResolver(&metadata.Snapshot{}, "flow_row", env.Now, env.Zone, 1)
	expr, err := c.SQL(r)
	if err != nil {
		return nil, err
	}
	// A bound row count also drives constant expressions that read no parameters.
	count := r.Arg(len(rows))
	columns := []string{"ord"}
	arrays := []string{"ARRAY(SELECT generate_series(1," + count + "::integer))"}
	for i, p := range c.params {
		values := make([]*string, len(rows))
		for j, row := range rows {
			v := row[p.name]
			switch p.name {
			case "$record__prior":
				// Write functions need only the presence of the prior record.
				v = v == nil
			case "$flow.currentdate":
				v = env.Now.In(r.zone).Format(time.DateOnly)
			case "$flow.currentdatetime":
				v = env.Now
			}
			cell, ok := paramText(p.typ, v)
			if !ok {
				return nil, fmt.Errorf("row %d parameter %s: invalid value", j, p.name)
			}
			values[j] = cell
		}
		columns = append(columns, fmt.Sprintf("p%d", i))
		arrays = append(arrays, r.Arg(values)+"::text[]::"+scalarTypes[p.typ]+"[]")
	}
	value := "(x).v"
	switch c.Type {
	case TNumber:
		value = "trim_scale(" + value + ")::text"
	case TDate:
		value = "to_char(" + value + ",'YYYY-MM-DD')"
	}
	sql := "SELECT " + value + ",(x).e FROM (SELECT ord," + expr + " AS x FROM unnest(" + strings.Join(arrays, ",") + ") AS flow_row(" + strings.Join(columns, ",") + ") OFFSET 0) q ORDER BY ord"
	data, err := q.Query(ctx, sql, append([]any{pgx.QueryExecModeExec}, r.Args()...)...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(data, func(row pgx.CollectableRow) (Result, error) {
		var out Result
		err := row.Scan(&out.Value, &out.Err)
		if dt, ok := out.Value.(time.Time); ok {
			out.Value = dt.UTC()
		}
		return out, err
	})
}
