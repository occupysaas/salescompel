# Plan 60 — Formula engine: design

Brief: [Plan 60](../../paths/plan-60-formula-engine.md), issue
[#108](https://github.com/occupysaas/salescompel/issues/108). Roadmap §5
item 1, track F. Decisions D60-xx and gaps G60-xx go in the
[compatibility record](../../compat/plan-60-formula-engine.md), written
during the plan.

## Intent

Salesforce formulas appear in formula fields, validation rules, default
values, roll-up filters, Flow and Workflow Rules. SalesCompel stores formula
text today and never evaluates it. This plan builds the one engine that all of
those use: it parses a formula, checks it against the tenant's catalog, and
evaluates it. Later plans (61 formula fields, 62 validation rules, 64
defaults and globals, 67 Flow) wire it into the product. Plan 60 itself ships
no endpoint and no UI.

The engine has to give the same answer everywhere a formula runs. An org
whose formula field says one thing and whose validation rule, using the same
expression, decides another is the silent misbehavior the roadmap's
anti-goals rule out.

## Goals

- Parse the Salesforce formula language: literals, field references,
  cross-object references through lookups and master-detail, operators,
  comments, and function calls.
- Type-check against a `metadata.Snapshot`, with Salesforce-shaped error
  messages and positions.
- Translate a checked formula to a PostgreSQL expression. **Postgres is the
  only evaluator** (maintainer decision, 2026-12-12).
- Two ways to run it:
  - **In a query**, as an expression inside SQL the caller builds (Plan 61's
    SOQL `SELECT`, `WHERE` and `ORDER BY`).
  - **Over values in memory**, for records not yet saved or Flow variables
    (Plans 62 and 67), as one `SELECT` over parameter rows inside the caller's
    transaction, batched for many records.
- The core function library listed below, with exact decimal arithmetic.
- An observed test corpus: formulas whose results were captured from the
  reference org, which the engine must reproduce.

## Non-goals

- Serving formula field values, describe changes, or deploy behavior (Plan
  61). Validation rules and `ISNEW`, `ISCHANGED`, `PRIORVALUE` (Plan 62).
- Global variables (`$User`, `$Organization`, `$Profile`, `$Setup`, `$Label`,
  `$Api`, `$System`), `VLOOKUP`, `REGEX`, `INCLUDES`, `HYPERLINK`, `IMAGE`,
  `GEOLOCATION`, `DISTANCE`, `CURRENCYRATE`, `TIMEVALUE` and the Time type
  (Plan 64).
- Flow-only resources (Plan 67).
- A Go evaluator. Constant folding for type checking is allowed; evaluating
  a formula is not.

## Constraints

- Generated SQL never contains caller or formula text. Literals become bind
  parameters; identifiers come only from the catalog (`Field.Column`, table
  names); functions come from a fixed table of templates.
- A runtime error in one formula (division by zero, square root of a
  negative, an invalid date) must not abort the query or transaction it runs
  in. Every operation that Postgres would raise on is guarded in the SQL.
- Tenant isolation: every join the engine asks for is tenant-scoped, the same
  way `internal/soql` joins are.
- Bounded input: source length, nesting depth, AST nodes, relationship depth
  and compiled size are all limited, so no formula can make the parser or
  Postgres do unbounded work.
- Postgres 17, the version CI and the local test database use.
- No source file over 500 lines. Standard library and the existing
  dependencies only.

## Approaches

**A. One parser, Postgres evaluates everything (chosen).** Go parses and
type-checks; Postgres evaluates. Formula fields become expressions in the
query, so Plan 61 gets filtering, sorting and paging without extra work.
Validation rules and Flow evaluate in-memory values with a `SELECT` in the
transaction they already hold. One evaluator means one behavior. Costs: a
database round trip per evaluation batch, and every function's edge cases
have to be expressed in SQL.

**B. Go and SQL evaluators sharing the parser.** Faster for Flow, but two
implementations of every function, kept in agreement only by differential
tests. Rejected: the drift risk is the anti-goal above.

**C. Go only.** Simplest engine. Rejected: formula fields couldn't be used in
`WHERE` or `ORDER BY` with paging, and storing computed values goes stale for
`TODAY()`, `NOW()` and parent-field references.

## Design

### Package and pipeline

New package `internal/formula`:

```
source ──lex──▶ tokens ──parse──▶ AST ──bind(snapshot, object, options)──▶ Checked
Checked ──SQL(resolver)──▶ (expr string, args) ; Checked ──Eval(ctx, tx, rows)──▶ values
```

- `Compile(snap *metadata.Snapshot, object, source string, opts Options) (*Checked, error)`.
  `Options` carries the declared return type (or "any" for Flow and
  validation rules, which must return Checkbox), scale, and
  blank handling (`BlankAsZero` or `BlankAsBlank`, Salesforce's
  `formulaTreatBlanksAs`).
- Errors are a `[]Problem` with a stable code, a message in Salesforce's
  wording (taken from Task 1 observation; until observed, the documented
  wording, and the gap recorded), and a 1-based line and column.
- `Checked` records the fields it reads (for Plan 61's field-level security
  and Plan 63's recalculation), the relationships it spans, its compiled
  size, and whether it is volatile (`TODAY`, `NOW`).

### Types

| Formula type | SQL type | From catalog kinds |
|---|---|---|
| Number, Currency, Percent | `numeric` | Number, Currency, Percent, AutoNumber is Text |
| Text | `text` | Text, TextArea, LongTextArea, Email, Phone, Url, Id, Lookup, MasterDetail, AutoNumber, PersonName |
| Checkbox | `boolean` | Checkbox |
| Date | `date` | Date |
| DateTime | `timestamptz` | DateTime |
| Picklist | `text`, usable only in `ISPICKVAL`, `CASE`, `TEXT`, `ISBLANK` | Picklist |

MultiselectPicklist, Address, Geolocation, RichTextArea, EncryptedText and
stored-only kinds are rejected with the documented "field type not
supported" problem, and the gap is recorded.

**Formulas that read other formulas.** Formula definitions are stored-only
today: the snapshot lists them in `Stored` without their source. Plan 60 does
not change the catalog. Instead `Options.Formula` is a lookup,
`func(object, field string) (Definition, bool)`, returning another formula
field's source, return type, scale and blank handling. When a reference names
a field that the lookup knows, the engine compiles that definition and
inlines its checked tree; a cycle is an error. Plan 61 supplies the lookup
from the stored definitions. Plan 60 tests inlining with synthetic
definitions. *(Call made in the builder check.)*

**Currency in a multi-currency tenant.** A formula that reads a Currency
field through a relationship (or mixes currency fields of different records)
in a tenant with `MultiCurrency` on is rejected with a "not supported yet"
problem until Task 1 observes whether Salesforce converts it, and the gap is
recorded. Same-record currency fields work as plain numbers. *(Call made in
the builder check.)*

Null rules, applied in the SQL:

- Text: empty and null are the same value. Text expressions are normalized
  with `NULLIF(x, '')`, and `&` treats a null side as empty.
- Number under `BlankAsZero`: a null field reads as 0. Under
  `BlankAsBlank`, null propagates through arithmetic.
- Text comparison with `=` is case-sensitive and uses `COLLATE pg_c_utf8`,
  as `internal/soql` already does for byte-order comparisons.

### Language

Operators: `+ - * / ^` (numeric, plus date ± number and date − date), `&`
(text), `= == != <>` and `< <= > >=`, `&& ||` and `!`, parentheses, and
`/* */` comments. Precedence follows the documentation; Task 1 confirms the
ambiguous cases (unary minus against `^`, `&` against comparison).

Core functions for this plan:

| Group | Functions |
|---|---|
| Logical | `AND OR NOT IF CASE ISBLANK ISNULL NULLVALUE BLANKVALUE ISNUMBER ISPICKVAL` |
| Math | `ABS CEILING FLOOR ROUND TRUNC MOD MAX MIN SQRT EXP LN LOG MCEILING MFLOOR` |
| Text | `BEGINS CONTAINS FIND LEFT RIGHT MID LEN LOWER UPPER LPAD RPAD TRIM SUBSTITUTE TEXT VALUE CASESAFEID BR` |
| Date | `DATE DATEVALUE DATETIMEVALUE DAY MONTH YEAR WEEKDAY DAYOFYEAR ISOWEEK ISOYEAR ADDMONTHS TODAY NOW UNIXTIMESTAMP FROMUNIXTIME` |

Anything else the documentation lists is a recognized name that fails with
"not supported yet" and a gap entry naming its plan (64, 62 or later), never
"unknown function", so an admin can tell a typo from a missing feature.

Each function is one table entry: name, argument type rules, return type
rule, and a SQL template. Templates guard their error cases: division is
`CASE WHEN d = 0 THEN <error> ELSE n / d END`, and so on.

### Runtime errors

A formula that hits a runtime error yields no value, and SalesCompel must
report that the same way Salesforce does (Task 1 observes what the API
returns for a formula field showing `#Error!`). The SQL carries a second,
boolean expression, `err`, true when any guarded operation failed. The value
is null when `err` is true. Plan 61 decides how to present `err` on the wire
and in the app; Plan 62 decides what a validation rule does with an error.
The engine only guarantees that both are available and that nothing raises.

### Cross-object references

`Account.Owner.Name` style paths bind through the catalog's relationship
names, up to the documented span depth (10) and the per-object limit on
unique relationships (Task 1 confirms both numbers). The engine does not
build joins. It asks a `Resolver`:

```go
type Resolver interface {
    // Column returns a SQL expression for field f reached through path
    // (empty for the root object), adding whatever join it needs.
    Column(path []metadata.Field, f metadata.Field) (string, error)
    Arg(v any) string // binds a parameter and returns its placeholder
}
```

`internal/soql`'s compiler implements it in Plan 61, reusing `ensureJoin`.
This plan implements it twice: a test resolver over a real tenant table, and
the in-memory resolver below. Parent fields read through a formula are not
subject to the reader's sharing or field-level security, as documented for
cross-object formulas; Task 1 confirms this, and the resolver contract says
it.

### Evaluating values in memory

`Eval(ctx, tx pgx.Tx, c *Checked, env Env, rows []map[string]any) ([]Result, error)`
binds each row's root-object field values as parameters
(`jsonb_to_recordset` with the catalog's types, or a typed `VALUES` list; the
builder picks whichever is simpler to keep exact), joins parents for
cross-object paths by the row's lookup IDs, and returns `{Value, Err}` per
row in one round trip. `Env` carries the user's `time.Location` (for
`TODAY()` and date conversions) and the evaluation time, so a whole batch
sees one `NOW()`.

### Dates and time zones

`TODAY()` is the current date in the user's time zone (`Principal.Location`),
`NOW()` is a timestamp, and `DATEVALUE(datetime)` and `DATETIMEVALUE(text)`
follow the documented zone rules. Task 1 observes each before it is fixed in
tests, since this is where implementations most often differ.

### Numbers

`numeric` throughout; never floating point, as in `internal/fieldtype`.
`ROUND` is half away from zero. Division keeps the scale Task 1 observes,
and the final result is rounded to the declared scale by the caller (Plan 61)
with `fieldtype` rules.

### Limits

Two separate kinds of limit, each with a test at the boundary and one past
it: *(Call made in the builder check.)*

- **Salesforce's limits**, with Salesforce's error messages: source at most
  3,900 characters, and compiled size at most 5,000 characters. Salesforce's
  compiled form can't be reproduced, so SalesCompel measures compiled size as
  the length of the source with every referenced formula inlined. The
  compatibility record lists this as an approximation (a gap): a formula near
  the limit may be accepted by one system and rejected by the other.
- **SalesCompel's own limits**: nesting depth, AST node count, and the length
  of the generated SQL. A formula that passes Salesforce's limits but exceeds
  these fails with its own problem code ("too complex for SalesCompel"), and
  that is a recorded gap, never a wrong value.

The generator must not grow exponentially. A guarded operation and the `err`
expression may repeat an operand only when that operand is a column or a
parameter; anything larger is evaluated once, so the generated SQL stays
linear in the size of the formula. The output is still one SQL expression,
because Plan 61 places it in `SELECT`, `WHERE` and `ORDER BY`. The builder
picks the technique and proves the growth bound with a test of nested `IF`
and division.

### Syntax check

`Check(snap, object, source, opts) []Problem` is `Compile` without the
result. Plans 61 and 62 call it from Metadata API deploy and the admin
pages. This plan adds no caller.

## Task 1: observation

Under [CLEAN_ROOM.md](../../../CLEAN_ROOM.md), on the reference trial org
(expires 2027-01-03; the maintainer logs in with an access token, as before):

1. Review formula-related release notes since API 60.0.
2. Deploy a probe object with one input field of each supported kind, a
   lookup to Account, and a batch of formula fields, each one corpus case.
   Insert records with chosen inputs (nulls, empty strings, zeros, edge
   dates, non-ASCII text) and read the formula values back through REST.
3. Deploy deliberately invalid formulas and record each error message.
4. Record: null and blank rules, `#Error!` on the wire, precedence, division
   scale, `LEN` on non-ASCII text, time zone rules for `TODAY`,
   `DATEVALUE` and `DATETIMEVALUE`, case sensitivity, span limits, size
   limits, and whether cross-object references ignore sharing.
5. Delete the probe object and records.

Results go to `internal/formula/testdata/observed/` as JSON cases: source,
options, inputs, expected value or error, `observed` or `documented`, and
capture date. Where the org can't answer (edition limits, expired session),
the case is marked `documented` and the gap recorded. Task 1 never blocks
the plan.

## Testing

- Lexer and parser unit tests and a fuzz test (as `internal/soql` has).
- Type-check tests against a synthetic snapshot: every function's argument
  rules, every problem code, positions.
- The corpus test: every `observed` and `documented` case compiled and
  evaluated through both paths (in a query against a real tenant table, and
  in memory through `Eval`) against the test database, and both must match
  the expected result. This doubles as the check that the two paths agree.
- Safety tests: a formula with quotes, semicolons and comment markers in
  literals and names produces parameters, never SQL text; every guarded
  error case returns `Err` without aborting the surrounding transaction.
- Limit tests at each boundary.
- Focused local checks only (`go test ./internal/formula/...` with the
  plan's test database, `go vet`, `gofmt -l .`, file size, DCO). Full
  acceptance runs in CI.

## Left to the builder

- `jsonb_to_recordset` against typed `VALUES` for in-memory rows.
- File layout inside `internal/formula`, and the internal AST shape.
- Internal limits for depth and node count, if the documentation gives none.
- The exact problem codes, as long as they are stable and documented in the
  compatibility record.
