package metadata

import (
	"crypto/sha1"
	"encoding/hex"
	"strings"
)

// Formula fields (Plan 61). A formula field is kept as a stored definition
// (sc_catalog.artifacts) and has no table column. When the formula engine
// accepts it, the loaded catalog also carries it as a read-only calculated
// field, and queries compute its value in the object's source
// (internal/soql/source_formula.go). A formula the engine rejects stays
// stored, not enforced, with the reason.

// FormulaSpec is the definition of a live formula field.
type FormulaSpec struct {
	Source      string
	BlankAsZero bool
}

// LiveFormulas turns the accepted formula definitions of a loaded catalog
// into calculated fields. internal/formula sets it when it is linked in;
// registration avoids metadata importing the engine, which reads the catalog.
var LiveFormulas func(*Snapshot)

// FormulaColumn is the source column a formula field's value is read from.
// It exists only in a query's source, never in the object's table.
func FormulaColumn(name string) string {
	sum := sha1.Sum([]byte(strings.ToLower(name)))
	return "fx_" + hex.EncodeToString(sum[:16])
}

// Computed reports a field whose column exists only in a query's source: a
// formula field or a view date. The object's table has no such column.
func (f Field) Computed() bool { return f.Formula != nil || IsViewDateField(f.Name) }
