package soql

import (
	"strings"
	"time"

	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

// Clock reports the query's evaluation instant. Tests inject a fixed clock.
type Clock func() time.Time

// Param is a typed literal carried as a SQL parameter, never as query text.
// Value is a string, bool or UTC time.Time; a nil Value is null. Cast names
// the SQL type the compiler should use (text, numeric, bool, date, timestamptz).
// spec: soql-01
type Param struct {
	Value any
	Cast  string
}

// PathStep is one parent-relationship hop: the object reached and the
// reference field taken from the previous level to reach it.
type PathStep struct {
	Object metadata.Object
	Via    metadata.Field
}

// key returns a stable map key for a path prefix.
func (p PathStep) key() string { return p.Object.Name + "/" + p.Via.Name }

// pathKeyOf returns the map key for a path slice, matching the compiler's pathKey.
func pathKeyOf(path []PathStep) string {
	if len(path) == 0 {
		return ""
	}
	parts := make([]string, len(path))
	for i, s := range path {
		parts[i] = s.key()
	}
	return strings.Join(parts, "|")
}

// BoundValue is a typed scalar: a field path, an aggregate or a function
// call. Key is the result key (select key, alias) when set.
type BoundValue struct {
	Path  []PathStep
	Field metadata.Field
	Agg   string // COUNT, COUNT_DISTINCT, SUM, AVG, MIN, MAX
	Func  string // toLabel or a documented date function
	Label bool   // Func is toLabel
	Key   string
	// To is convertCurrency's target currency (the running user's). Corporate
	// marks a currency value compared or aggregated in the corporate currency:
	// a prefixed literal's left side, or SUM/AVG/MIN/MAX in a multi-currency
	// tenant (docs/compat D54-19, D54-20).
	To        string
	Corporate bool
}

// BoundColumn is one SELECT item with its result key.
type BoundColumn struct {
	Key       string
	Path      []PathStep
	Field     metadata.Field
	Agg       string
	Label     bool
	Func      string
	To        string
	Corporate bool
}

// BoundOrder is one ORDER BY key.
type BoundOrder struct {
	Value BoundValue
	Desc  bool
	Nulls NullPlacement
}

// BoundChild is one child subquery. Task 6 compiles it; this task resolves
// the relationship name and binds the inner query.
type BoundChild struct {
	Key          string
	Relationship metadata.ChildRelationship
	Query        *Bound
}

// Bound is a query resolved against the catalog, carrying typed parameters
// and catalog entries only — no user text.
type Bound struct {
	ForView     bool
	RestrictSQL *Statement // trusted server-built membership SELECT; never populated from SOQL or API input
	RestrictIDs []string   // server-side top-level membership restriction
	Object      metadata.Object
	Columns     []BoundColumn
	Children    []BoundChild
	Where       BoundExpr
	GroupBy     []BoundValue
	Having      BoundExpr
	Order       []BoundOrder
	Limit       *int
	Offset      *int
	Aggregate   bool
	CountOnly   bool
	// Source is the canonical re-serialized query text stored with a locator
	// and re-parsed per page. Revision is the catalog revision at bind time.
	Source   string
	Revision int64
	// PageIDs restricts execution to one stored locator page, in stored order.
	// It is a server-side constraint, never derived from user text.
	PageIDs []string
	// IncludeDeleted makes the base object read live and recycle-bin rows
	// (queryAll). It is set by the caller, never by SOQL text.
	IncludeDeleted bool
	// Access is the running principal; the compiler adds its sharing
	// predicate to every table the query reads (Plan 34, shr-10).
	Access *policy.Principal
	// Formulas is what the object's formula fields are calculated with
	// (Plan 61). The binder sets it; it is never derived from user text.
	Formulas *FormulaEnv
}

// BoundExpr is the typed boolean tree of a WHERE or HAVING clause.
type BoundExpr interface{ boundExpr() }

type BoundAnd struct{ Items []BoundExpr }
type BoundOr struct{ Items []BoundExpr }
type BoundNot struct{ Expr BoundExpr }

// BoundCmp compares a typed left operand with a typed parameter. A nil
// Param.Value is the null test: "=" means IS NULL and "!=" means IS NOT NULL.
// Date-literal comparisons are rewritten into these at bind time.
type BoundCmp struct {
	Left  BoundValue
	Op    string // =, !=, <, <=, >, >=, LIKE
	Right Param
}

// BoundIn is IN/NOT IN over a typed list, or a semi-/anti-join subquery.
type BoundIn struct {
	Left   BoundValue
	Not    bool
	Values []Param
	Semi   *Bound // set instead of Values for a semi-/anti-join
}

// BoundIncludes is INCLUDES/EXCLUDES on a multi-select picklist. Values are
// raw semicolon elements; the compiler splits and case-folds them.
type BoundIncludes struct {
	Left    BoundValue
	Exclude bool
	Values  []Param
}

func (*BoundAnd) boundExpr()      {}
func (*BoundOr) boundExpr()       {}
func (*BoundNot) boundExpr()      {}
func (*BoundCmp) boundExpr()      {}
func (*BoundIn) boundExpr()       {}
func (*BoundIncludes) boundExpr() {}
