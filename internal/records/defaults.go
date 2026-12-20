package records

import (
	"context"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"salescompel/internal/fieldtype"
	"salescompel/internal/formula"
	"salescompel/internal/metadata"
)

// Default-value formulas on create (Plan 64). A field's default formula
// fills the field when the create does not name it; a field the request
// names, null included, keeps what was sent. An update never applies one.

// requestKey carries a request's requestScope in its context.
type requestKey struct{}

// requestScope is what the creates of one request share: the instant that
// NOW() and TODAY() read, and each object's compiled default formulas.
type requestScope struct {
	now      time.Time
	mu       sync.Mutex
	compiled map[memoKey][]compiledDefault
}

// memoKey names one object of one catalog snapshot. The memo holds the
// snapshot pointer, so it can't be reused by another snapshot meanwhile.
type memoKey struct {
	snap   *metadata.Snapshot
	object string
}

type compiledDefault struct {
	field Field
	check *formula.Checked
}

// WithRequestTime marks ctx as one request that began at t: every create in
// it evaluates its default formulas at t and compiles each object's default
// formulas once.
func WithRequestTime(ctx context.Context, t time.Time) context.Context {
	return context.WithValue(ctx, requestKey{}, &requestScope{now: t, compiled: map[memoKey][]compiledDefault{}})
}

func scopeOf(ctx context.Context) *requestScope {
	s, _ := ctx.Value(requestKey{}).(*requestScope)
	return s
}

// requestTime is the instant of ctx's request, or now outside a request.
func requestTime(ctx context.Context) time.Time {
	if s := scopeOf(ctx); s != nil {
		return s.now
	}
	return time.Now()
}

// noDefaultFormulasKey marks creates that get no default formula: those of
// a lead conversion (documented: "Lead conversion does not execute default
// values"). A save evaluates them once (saveState.createDefaults).
type noDefaultFormulasKey struct{}

func withoutDefaultFormulas(ctx context.Context) context.Context {
	return context.WithValue(ctx, noDefaultFormulasKey{}, true)
}

// acceptedDefault reports a field whose default formula create applies: the
// engine accepted it and the field can be created.
func acceptedDefault(f Field) bool {
	return f.DefaultValueFormula != nil && f.DefaultReason == "" && f.Createable
}

// formulaDefaults adds to data the default-formula values of the fields of o
// that data does not name. The data load, setup objects, system writes and
// lead conversion get none.
func formulaDefaults(ctx context.Context, db database, p Principal, o Object, data map[string]any) error {
	if p.Load {
		return nil
	}
	if metadata.IsSetupObject(o.Name) {
		return nil
	}
	if systemWrite(ctx) || ctx.Value(noDefaultFormulasKey{}) == true {
		return nil
	}
	var fields []Field
	for _, f := range o.Fields {
		if acceptedDefault(f) && !named(data, f.Name) {
			fields = append(fields, f)
		}
	}
	if len(fields) == 0 {
		return nil
	}
	values, err := evalDefaults(ctx, db, p, o, fields)
	if err != nil {
		return err
	}
	maps.Copy(data, values)
	return nil
}

// named reports whether data holds name, in any case.
func named(data map[string]any, name string) bool {
	if _, ok := data[name]; ok {
		return true
	}
	for k := range data {
		if strings.EqualFold(k, name) {
			return true
		}
	}
	return false
}

// evalDefaults evaluates the default formulas of fields, all of o, for p in
// one query, and returns each usable value by field name in the shape a
// request sends. A field whose formula fails, gives blank or gives a value
// the field refuses is not in the result.
func evalDefaults(ctx context.Context, db database, p Principal, o Object, fields []Field) (map[string]any, error) {
	wanted := make(map[string]bool, len(fields))
	for _, f := range fields {
		wanted[f.Name] = true
	}
	var use []compiledDefault
	var checks []*formula.Checked
	for _, c := range compiledDefaults(ctx, p, o) {
		if wanted[c.field.Name] {
			use = append(use, c)
			checks = append(checks, c.check)
		}
	}
	out := map[string]any{}
	if len(checks) == 0 {
		return out, nil
	}
	zone := p.Location
	if zone == nil {
		zone = time.UTC
	}
	env := formula.Env{Now: requestTime(ctx), Zone: zone, User: p.User}
	results, err := formula.EvalAll(ctx, db, p.Catalog, checks, o.Name, env, []formula.WriteRow{{New: map[string]any{}, IsNew: true}})
	if err != nil {
		return nil, dbError(err)
	}
	for i, c := range use {
		if v, ok := defaultValue(c.field, results[0][i]); ok {
			out[c.field.Name] = v
		}
	}
	return out, nil
}

// compiledDefaults gives o's accepted default formulas, compiled; within a
// request (WithRequestTime) once per snapshot and object.
func compiledDefaults(ctx context.Context, p Principal, o Object) []compiledDefault {
	s := scopeOf(ctx)
	if s == nil {
		return compileDefaults(p, o)
	}
	key := memoKey{p.Catalog, o.Name}
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.compiled[key]
	if !ok {
		c = compileDefaults(p, o)
		s.compiled[key] = c
	}
	return c
}

// compileDefaults compiles o's accepted default formulas; one that no longer
// compiles is left out, so its field stays blank.
func compileDefaults(p Principal, o Object) []compiledDefault {
	var out []compiledDefault
	for _, f := range o.Fields {
		if !acceptedDefault(f) {
			continue
		}
		check, problems := formula.CompileDefault(p.Catalog, o.Name, f)
		if len(problems) > 0 || check == nil {
			continue
		}
		out = append(out, compiledDefault{f, check})
	}
	return out
}

// formulaValue gives a formula's result in the shape a request sends, a number
// as decimal text.
func formulaValue(result any) (any, bool) {
	switch x := result.(type) {
	case nil, string, bool:
		return x, true
	case time.Time:
		return x.UTC().Format(time.RFC3339Nano), true
	case pgtype.Numeric:
		text, err := x.Value()
		s, ok := text.(string)
		return s, err == nil && ok
	}
	return nil, false
}

// defaultValue converts one formula result to the shape a request sends for
// f, or reports false when the field stays blank: an error, a blank result,
// a value coerce refuses, or a picklist value that is not active (the value
// list's default then applies, in applyDefaults). Number, Currency and
// Percent round to the field's scale in coerce; a Percent keeps the number.
func defaultValue(f Field, r formula.Result) (any, bool) {
	if r.Err || r.Value == nil {
		return nil, false
	}
	v, ok := formulaValue(r.Value)
	if !ok {
		return nil, false
	}
	if f.Kind() == fieldtype.Picklist {
		s, ok := v.(string)
		if !ok || !activeValue(f, s) {
			return nil, false
		}
	}
	if _, _, err := coerce(f, v); err != nil {
		return nil, false
	}
	return v, true
}

// DefaultValues evaluates for the transaction's principal, now, the default
// formulas of object's fields that the principal can read, as a create that
// names none of them would (the defaultValues endpoint, Plan 64). It writes
// nothing. An object the principal can't read is unknown (D33-02); one it
// can't create is refused (D33-06). Values have the shape a record read
// gives them.
func (t *Tx) DefaultValues(ctx context.Context, object string) (map[string]any, error) {
	return defaultValues(ctx, t.db, t.principal, object)
}

func defaultValues(ctx context.Context, db database, p Principal, object string) (map[string]any, error) {
	o, err := writeAccess(p, object, "create", nil)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	if metadata.IsSetupObject(o.Name) {
		// Setup objects get no default; the answer still follows the gate a
		// create there passes (setupWrite, D33-08; share objects have none).
		if !metadata.IsShareObject(o.Name) && !metadata.IsForecastAdjustment(o.Name) && !setupWriteAllowed(p) {
			return nil, errInsufficientAccess
		}
		return out, nil
	}
	if p.Load {
		return out, nil
	}
	var fields []Field
	for _, f := range o.Fields {
		if acceptedDefault(f) && p.Perms.FieldRead(o.Name, f) {
			fields = append(fields, f)
		}
	}
	if len(fields) == 0 {
		return out, nil
	}
	values, err := evalDefaults(ctx, db, p, o, fields)
	if err != nil {
		return nil, err
	}
	for _, f := range fields {
		if v, ok := values[f.Name]; ok {
			out[f.Name] = readShape(f, v)
		}
	}
	return out, nil
}

// readShape gives a value defaultValue accepted in the JSON shape a record
// read gives it: numbers rounded to the field's scale, date-times in the
// REST layout.
func readShape(f Field, v any) any {
	switch f.Kind() {
	case fieldtype.Number, fieldtype.Currency, fieldtype.Percent:
		if d, _, err := coerce(f, v); err == nil {
			if s, ok := d.(string); ok {
				return fieldtype.DecimalJSON(s)
			}
		}
	case fieldtype.DateTime:
		if d, _, err := coerce(f, v); err == nil {
			if at, ok := d.(time.Time); ok {
				return fieldtype.FormatDateTime(at)
			}
		}
	}
	return v
}
