# Plan 61 — Formula fields calculated: design

Brief: [plan-61-formula-fields.md](../../paths/plan-61-formula-fields.md).
Decisions and gaps: [compatibility record](../../compat/plan-61-formula-fields.md).

## Intent

A formula field's definition is stored today and never served, and the dry
run blocks on it. This plan calculates the value on every read, with the
Plan 60 engine.

## Approaches

1. **Calculate in the query's source (chosen).** A query reads an object
   with formula fields from a subquery that adds one column per field. The
   rest of the SOQL compiler, and everything built on it, needs no change.
   Values are never stale. Cost: a formula is evaluated per row read, and a
   filter on one can't use an index.
2. **Store the value in a column and recalculate on write.** Fast reads and
   indexable, but a cross-object formula needs every child recalculated when
   a parent changes, `TODAY()` changes a value with no write at all, and a
   user's time zone changes the result per reader. Rejected.
3. **Calculate after the query, in Go.** Can't serve WHERE or ORDER BY.
   Rejected.

## Design

- **Catalog.** A formula field stays a stored definition
  (`sc_catalog.artifacts`, kind `Formula`): no column, no migration.
  `metadata.Load` calls a hook the formula package registers
  (`metadata.LiveFormulas`). The hook parses each definition, compiles it
  against the catalog, and adds the accepted ones to their objects as
  read-only fields with `Calculated`, `CalculatedFormula`, a `Formula` spec
  and a source column name derived from the field name. A rejected one keeps
  its place in `Snapshot.Stored` with a `Reason`. Because one formula can
  read another, the pass repeats until nothing changes.
- **Engine.** When a formula names a field that carries a `Formula` spec,
  the engine reads that formula in place (the inlining Plan 60 built for
  `Options.Formula`). Validation rules get this for free.
- **SOQL.** `compiler.sourceFor` wraps the object's source with
  `formulaSource`: `SELECT sc_f.*, <value> AS <column>… FROM <base> sc_f`
  plus the left joins the formulas' parent paths need. A resolver binds
  literals, the instant and the zone to the query's parameters. The value
  expression turns the engine's (value, error) pair into what a column of
  the field's type would hold. The database drops the columns and joins a
  query doesn't use.
- **Writes.** Nothing new: the field is not createable or updateable.
- **Deploy and retrieve.** The stored-field path checks a formula with the
  engine, adds an accepted one to the deploy's working catalog, and orders
  formula fields after what they read. Retrieve returns the stored XML.
- **Delete guard.** `validation.GuardFieldDelete` also refuses when a
  calculated formula field reads the field.
- **Dry run.** A calculated formula is an applied component.
- **Setup.** `candidate/formulaFields` and a page per object, built like the
  validation rules page.

## Out of scope

Default-value formulas and the remaining functions (Plan 64), grouping
reports by a formula field, a stored or indexed copy of the value.

## Testing

Go tests through the HTTP handler for each read path and for the Setup
endpoints, deploy tests, dry-run fixtures, web unit tests, one acceptance
step in CI.
