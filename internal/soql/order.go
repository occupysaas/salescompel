package soql

import "github.com/jackc/pgx/v5"

// sortExpr renders an ORDER BY key. Plain fields sort on the stored value so
// numeric, temporal and boolean ordering is semantic rather than textual;
// functions and aggregates sort on their computed expression.
//
// Text sorts the way the reference org does (observed 2026-12-12, #64): ASCII
// letters ignore case, everything else compares by code point, so accented
// and non-Latin values follow "z" and "É" does not fold to "é". lower() under
// "C" folds ASCII only, and the outer "C" compares bytes, which is code point
// order in UTF-8. Both are pinned, so the order is the same whatever the
// database's default collation is.
func (c *compiler) sortExpr(owner string, v BoundValue) string {
	if v.Agg != "" || v.Func != "" {
		return c.fieldExpr(owner, v)
	}
	col := owner + "." + pgx.Identifier{v.Field.Column}.Sanitize()
	if caseInsensitiveKind(v.Field.Kind()) {
		return `lower(` + col + ` COLLATE "C") COLLATE "C"`
	}
	return col
}
