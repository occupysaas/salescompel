# Plan 60 — Formula engine Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A `internal/formula` package that parses and type-checks Salesforce formulas against a tenant catalog and evaluates them in PostgreSQL, both inside caller-built queries and over in-memory values.

**Architecture:** Go lexes, parses and binds a formula to a typed tree. An emitter turns the tree into one SQL expression of a small composite type `(v, e)`, the value and an error flag. Each node wraps its children in a scalar subquery, so every child appears once and the SQL grows linearly. Callers place the expression in their own SQL through a `Resolver`, or call `Eval`, which runs it over a typed `VALUES` list in the caller's transaction.

**Tech Stack:** Go 1.25, pgx v5, PostgreSQL 17. No new dependencies.

**Spec:** `docs/superpowers/specs/2026-12-12-plan-60-formula-engine-design.md`

## Global Constraints

- Postgres is the only evaluator. No Go evaluation of formulas; constant folding for type checking only.
- Generated SQL never contains caller or formula text: literals are bind parameters, identifiers come from `Field.Column` and `Object.TableSQL()` through `pgx.Identifier{...}.Sanitize()`, and functions come from a fixed template table.
- A runtime error never raises in Postgres. It sets `e` and nulls `v`.
- Every join is tenant-scoped (`alias.tenant_id = root.tenant_id`).
- Salesforce limits: source ≤ 3,900 characters; compiled size (source with referenced formulas inlined) ≤ 5,000 characters; span depth ≤ 10; unique relationships per object as Task 1 confirms (documented value until then).
- SalesCompel limits: nesting depth ≤ 64, AST nodes ≤ 4,000, generated SQL ≤ 256 KiB; exceeding any is problem code `too-complex`.
- Numbers are `numeric`, never floating point. `ROUND` is half away from zero.
- Text: empty equals null (`NULLIF(x,'')`); `=` on text is case-sensitive with `COLLATE pg_c_utf8`.
- No source file over 500 lines (`sh scripts/check-file-size.sh`). Commits signed off (`git commit -s`).
- One migration, numbered at merge (currently the next is `0025`); rename it if `main` moves.
- Local checks only: `go test ./internal/formula/...`, `go vet ./...`, `gofmt -l .`, file size, DCO. Never the acceptance script or Playwright locally.
- Local database: container `sc-p60-pg` on port 55460. Create it with the commands in the local-test-database note: `docker run … postgres:17` plus the role setup. `TEST_DATABASE_URL=postgres://postgres:local-test-only@127.0.0.1:55460/salescompel?sslmode=disable`.

## Review Focus

1. **Non-ASCII text:** `LEN`, `LEFT` and `MID` on accented and astral-plane text should match the observed Salesforce counts. Pinned in Task 6 (`TestTextNonASCII`) and the corpus.
2. **Parent missing:** a cross-object reference whose lookup is null should read as blank, never as a row from another tenant or an error. Pinned in Task 7 (`TestResolverNullLookup`, `TestResolverTenantIsolation`).
3. **Nested guarded operations:** `IF(a/b > 1, c/d, e/f)` nested 30 deep must stay linear in SQL size and not raise. Pinned in Task 4 (`TestEmitLinearGrowth`).
4. **Date arithmetic across DST and month ends:** `ADDMONTHS(DATE(2024,1,31),1)` and `DATEVALUE` of a date-time near midnight in a non-UTC user zone. Pinned in Task 6 (`TestDateEdges`).
5. **Picklist misuse:** a picklist field used outside `ISPICKVAL`, `CASE`, `TEXT` and `ISBLANK` should fail with Salesforce's message, not compare as text. Pinned in Task 3 (`TestPicklistRestricted`).

---

### Task 1: Observation and corpus (controller runs this; it needs the org session)

**Files:**
- Create: `internal/formula/testdata/corpus/*.json` (one file per group: `logic.json`, `math.json`, `text.json`, `date.json`, `null.json`, `errors.json`, `problems.json`)
- Create: `docs/compat/plan-60-formula-engine.md`
- Create: `compat/probes/plan-60/` (the probe object's metadata and the probe script)

**Interfaces:**
- Produces: corpus case JSON, read by Task 8:

```json
{"id": "text-concat-null", "source": "Text__c & 'x'", "type": "Text", "scale": 0,
 "blanks": "BlankAsZero", "tz": "America/Los_Angeles",
 "inputs": {"Text__c": null}, "parent": {"Acct_Num__c": "5"},
 "want": {"value": "x"},
 "evidence": "observed", "captured": "2026-12-13"}
```

`want` is one of `{"value": <string|bool|null>}` (numbers and dates as strings), `{"error": true}` (`#Error!`), or `{"problem": {"code": "...", "message": "..."}}` (compile failure). `evidence` is `observed` or `documented`.

- [ ] **Step 1:** Review formula release notes from API 60.0 to 65.0. Record the relevant changes in the compatibility record's "Reference review" section, with URLs and access dates.
- [ ] **Step 2:** Deploy probe object `SC_Formula_Probe__c` to `salescompel-reference-admin-fresh` with `sf project deploy start`. Inputs: `Num__c` Number(18,4), `Cur__c` Currency(16,2), `Pct__c` Percent(5,2), `Text__c` Text(255), `Date__c`, `DateTime__c`, `Check__c`, `Pick__c` Picklist (A, B, C), and `Account__c` Lookup(Account). Add `Acct_Num__c` Number(18,2) on Account. Add one formula field per corpus case, in batches the org's field limit allows. Every name is synthetic.
- [ ] **Step 3:** Insert probe records covering nulls, empty strings, zero, negatives, 1/3, month ends, leap days, DST boundaries and non-ASCII text (`é`, `日本`, `😀`). Read them back with `sf api request rest`. Write each result as a corpus case with `"evidence": "observed"`.
- [ ] **Step 4:** Deploy invalid formulas: unknown field, wrong argument type, wrong argument count, unknown function, picklist misuse, return-type mismatch, over 3,900 characters, over 5,000 compiled, span over 10, and a cycle. Record each message and line/column as a `problem` case.
- [ ] **Step 5:** Record the open questions in the compatibility record as decisions D60-01 onward:
  - what the REST API returns for `#Error!`
  - division scale
  - operator precedence (unary minus against `^`, and `&` against comparisons)
  - the `LEN` unit
  - the time zone rules for `TODAY`, `DATEVALUE` and `DATETIMEVALUE`
  - whether cross-object references ignore sharing
  - whether parent currency values are converted
  - the unique-relationship limit

  Anything the org can't answer becomes a `documented` case and a gap (G60-01 onward).
- [ ] **Step 6:** Delete the probe object, its records and the `Acct_Num__c` field. Confirm with a describe call that both are gone, and record the cleanup in the compatibility record.
- [ ] **Step 7:** Commit (`docs(compat): observe formulas for Plan 60`). The corpus has at least 150 cases across the seven files.

### Task 2: Lexer and parser

**Files:**
- Create: `internal/formula/token.go`, `internal/formula/lexer.go`, `internal/formula/ast.go`, `internal/formula/parser.go`
- Test: `internal/formula/parser_test.go`, `internal/formula/fuzz_test.go`

**Interfaces:**
- Produces:
  - `type Pos struct{ Line, Col int }`, 1-based.
  - AST nodes, all with `Pos() Pos`: `*Number{Text string}`, `*String{Value string}`, `*Bool{Value bool}`, `*Null{}`, `*Ref{Parts []string}` (dotted path, as written), `*Call{Name string; Args []Node}`, `*Unary{Op string; X Node}`, `*Binary{Op string; L, R Node}`.
  - `func Parse(src string) (Node, []Problem)`.
  - `type Problem struct{ Code, Message string; Pos Pos }`, in `problem.go`. Task 3 adds the code constants.

- [ ] **Step 1: Write the failing tests.**
  - `TestParsePrecedence` pins the documented order: `^` > unary `-` > `* /` > `+ -` > `&` > comparisons > `&&` > `||`. Task 1's decision corrects this table if the observation differs.
  - `TestParseComments`: `/* x */ 1` parses as `1`.
  - `TestParseStrings`: single and double quotes, and escapes `\'`, `\"`, `\\`, `\n`.
  - `TestParseOperatorsAliases`: `=` and `==`; `!=` and `<>`.
  - `TestParseCaseInsensitiveNames`: `if(` and `IF(` give the same `Call.Name` (upper-cased); `TRUE`, `false` and `NULL` are literals.
  - `TestParseErrors`: an unclosed paren, a stray `,` and an unterminated string each give code `syntax` with the right `Pos`.
  - `FuzzFormulaParse` asserts that `Parse` never panics on arbitrary input under 4 KiB.
- [ ] **Step 2:** Run `go test ./internal/formula -run 'TestParse' -v`. Expected: FAIL (undefined).
- [ ] **Step 3:** Implement a hand-written lexer and a precedence-climbing parser. Depth is counted during parsing; past 64 the parser returns `too-complex` without recursing further.
- [ ] **Step 4:** Run `go test ./internal/formula -run 'TestParse|FuzzFormulaParse' -v`. Expected: PASS. Also run `go test ./internal/formula -fuzz FuzzFormulaParse -fuzztime 30s`: no failures.
- [ ] **Step 5:** Commit (`formula: lex and parse formulas`).

### Task 3: Types, binding and compile-time checks

**Files:**
- Create: `internal/formula/types.go`, `internal/formula/bind.go`, `internal/formula/check.go`, `internal/formula/problem.go` (extend it)
- Test: `internal/formula/check_test.go`, `internal/formula/snapshot_test.go` (a synthetic `metadata.Snapshot` builder for tests)

**Interfaces:**
- Consumes: `Parse`, the AST, `metadata.Snapshot`, `metadata.Field` (`Options.Kind`, `ReferenceTo`, `RelationshipName`, `Column`).
- Produces:

```go
type Type int // TNumber, TText, TBool, TDate, TDateTime, TPicklist, TAny
type Blanks int // BlankAsZero, BlankAsBlank
type Definition struct{ Source string; Type Type; Scale int; Blanks Blanks }
type Options struct {
    Type    Type   // declared return type; TAny for Flow
    Scale   int
    Blanks  Blanks
    Formula func(object, field string) (Definition, bool) // other formula fields (nil = none)
}
type Checked struct {
    Type       Type
    Reads      []FieldRef // object, field and path of every field read
    Spans      []string   // unique relationship paths, e.g. "Account__r"
    Size       int        // compiled size: source length with inlined formulas
    Volatile   bool       // uses TODAY or NOW
    // unexported: the typed tree, for the emitter
}
type FieldRef struct{ Path []metadata.Field; Field metadata.Field }
func Compile(snap *metadata.Snapshot, object, src string, opts Options) (*Checked, []Problem)
func Check(snap *metadata.Snapshot, object, src string, opts Options) []Problem
```

Problem codes, as exported constants: `syntax`, `unknown-field`, `unknown-function`, `unsupported-function`, `unsupported-field-type`, `wrong-arg-count`, `wrong-arg-type`, `return-type`, `picklist-usage`, `cycle`, `too-long`, `too-big`, `too-complex`, `span-too-deep`, `too-many-relationships`, `currency-cross-object`. Messages use Task 1's observed wording; until it's observed, the documented wording.

- [ ] **Step 1: Write the failing tests** against a synthetic snapshot: object `Probe__c` with Task 1's input fields, `Account__c` → `Account`, and Account with `Name`, `Acct_Num__c` and `Parent` (self-lookup, for depth).
  - `TestBindFields`: `Num__c + 1` is `TNumber`; field names resolve case-insensitively.
  - `TestBindSpan`: `Account__r.Acct_Num__c` is `TNumber`, and `Reads` holds the path.
  - `TestUnknownField`: wording and `Pos` from the corpus `problems.json`.
  - `TestSpanDepth`: `Account__r.Parent.Parent…` at 10 levels is OK; at 11 it fails with `span-too-deep`.
  - `TestReturnType`: Text into `Options.Type=TNumber` fails with `return-type`.
  - `TestPicklistRestricted`: `Pick__c = 'A'` fails with `picklist-usage`; `ISPICKVAL(Pick__c,'A')` is OK.
  - `TestUnsupportedKinds`: a MultiselectPicklist reference fails with `unsupported-field-type`.
  - `TestUnsupportedFunctionNamed`: `VLOOKUP(...)` and `REGEX(...)` fail with `unsupported-function` (never `unknown-function`); `FOO()` fails with `unknown-function`.
  - `TestFormulaInlining`: through `Options.Formula`, `F1__c` → `F2__c` inlines and `Size` counts both sources; `F1__c` → `F1__c` fails with `cycle`.
  - `TestLimits`: source at 3,900 characters is OK and at 3,901 fails with `too-long`; inlined size at 5,000 is OK and at 5,001 fails with `too-big`.
  - `TestCurrencyCrossObject`: with `snap.MultiCurrency` on, `Account__r.Cur_Parent__c` fails with `currency-cross-object`; the same-record `Cur__c` is OK.
  - `TestBlanks`: `Checked` remembers `Blanks` for the emitter.
- [ ] **Step 2:** Run `go test ./internal/formula -run 'TestBind|TestUnknown|TestSpan|TestReturn|TestPicklist|TestUnsupported|TestFormulaInlining|TestLimits|TestCurrency|TestBlanks' -v`. Expected: FAIL.
- [ ] **Step 3:** Implement binding and checking. Function signatures are checked against the function table that Tasks 5 and 6 fill. For this task, register only `IF`, `ISPICKVAL` and `ISBLANK` signatures, plus the list of known-but-unsupported names from the spec's non-goals.
- [ ] **Step 4:** Run the same command. Expected: PASS.
- [ ] **Step 5:** Commit (`formula: bind and check formulas against the catalog`).

### Task 4: SQL emitter and the result types (with the migration)

**Files:**
- Create: `internal/migration/migrations/0025_formula_types.sql`, `internal/formula/emit.go`, `internal/formula/resolver.go`
- Test: `internal/formula/emit_test.go`, `internal/formula/dbtest_test.go`, `internal/migration/migrate_test.go` (extend) (a pool and a seeded tenant, modelled on `internal/load/dbtest_test.go`)

**Interfaces:**
- Consumes: `Checked`.
- Produces:
  - The migration: schema `sc_formula` with composite types `sc_formula.num(v numeric, e boolean)`, `sc_formula.txt(v text, e boolean)`, `sc_formula.bool(v boolean, e boolean)`, `sc_formula.date(v date, e boolean)` and `sc_formula.ts(v timestamptz, e boolean)`, plus `GRANT USAGE ON SCHEMA sc_formula TO salescompel_records`. Add it to the migration manifest the way `0024` is listed.
  - The emitter:

```go
type Resolver interface {
    Column(path []metadata.Field, f metadata.Field) (string, error)
    Arg(v any) string // binds v, returns e.g. "$3"
    Now() string      // SQL for the evaluation instant, a bound timestamptz
    Zone() string     // SQL for the user's IANA zone name, a bound text
}
// SQL returns one expression of the composite type for c.Type.
// Callers read (expr).v and (expr).e.
func (c *Checked) SQL(r Resolver) (string, error)
```

- [ ] **Step 1: Write the failing tests.**
  - `TestEmitLiterals`: `1.5`, `'a'`, `TRUE` and `NULL` become parameters through `r.Arg`; the SQL text contains no literal characters.
  - `TestEmitInjection`: string literals containing `'; DROP TABLE x; --`, `$1` and `*/` appear only in the args.
  - `TestEmitDivZero` (database): `1/0` returns `e=true, v=null` and the transaction stays usable (a following `SELECT 1` succeeds).
  - `TestEmitBlanks` (database): `Num__c + 1` with `Num__c` null gives `1` under `BlankAsZero` and null under `BlankAsBlank`.
  - `TestEmitTextNull` (database): `'' & 'x'` gives `x`; `ISBLANK('')` is true.
  - `TestFormulaTypesMigration` (in `internal/migration`, following the existing upgrade tests): after `migration.Up` the five types exist, and the records login can cast `ROW(1,false)::sc_formula.num`.
  - `TestEmitLinearGrowth`: nesting `IF(a/b > 1, c/d, e/f)` 30 deep keeps the SQL length within 40× the source length, and it evaluates without error against the database.
- [ ] **Step 2:** Run `go test ./internal/formula -run TestEmit -v` with `TEST_DATABASE_URL` set. Expected: FAIL.
- [ ] **Step 3:** Implement the emitter. A leaf (column or parameter) emits `ROW(<expr>, false)::sc_formula.<t>`. Every other node emits:

```sql
(SELECT ROW(<value from s.a.v, s.b.v…>, <s.a.e OR s.b.e OR guard>)::sc_formula.<t>
   FROM (SELECT <childA> AS a, <childB> AS b) s)
```

  The value is `NULL` whenever the error is true. Guards cover `/` and `MOD` by zero, `SQRT` and `LN`/`LOG` of non-positive numbers, `DATE()` with an invalid day, and `VALUE()` of non-numeric text (test it with `pg_input_is_valid`, available in PG 16+). Operators and the operator rules (null, blanks, text collation) live here; functions come from the table in Tasks 5 and 6.
- [ ] **Step 4:** Run the same command. Expected: PASS.
- [ ] **Step 5:** Commit (`formula: emit guarded SQL with linear growth`).

### Task 5: Logical and math functions

**Files:**
- Create: `internal/formula/funcs.go` (the table type and registry), `internal/formula/funcs_logic.go`, `internal/formula/funcs_math.go`
- Test: `internal/formula/funcs_logic_test.go`, `internal/formula/funcs_math_test.go`

**Interfaces:**
- Consumes: the emitter's child-value access (`s.a.v`, and so on).
- Produces: `type fn struct{ name string; args func([]Type) (Type, error); sql func(vs, es []string, r Resolver) (v, e string) }`, registered by name. Task 6 adds to the same table.

Functions: `AND OR NOT IF CASE ISBLANK ISNULL NULLVALUE BLANKVALUE ISNUMBER ISPICKVAL ABS CEILING FLOOR ROUND TRUNC MOD MAX MIN SQRT EXP LN LOG MCEILING MFLOOR`.

- [ ] **Step 1: Write the failing tests.** These are table tests run against the database: each function's normal case, null and blank inputs, and argument-count and type problems. Include:
  - `ROUND(2.5,0)=3` and `ROUND(-2.5,0)=-3`
  - `MOD(-7,3)`, with the result Task 1 observed
  - `CASE` with a default and without one
  - `IF` that short-circuits an error in the branch not taken (`IF(TRUE, 1, 1/0)` has `e=false`)
- [ ] **Step 2:** Run `go test ./internal/formula -run 'TestFuncsLogic|TestFuncsMath' -v`. Expected: FAIL.
- [ ] **Step 3:** Implement the table entries. `IF` and `CASE` propagate the error flag only from the branch taken.
- [ ] **Step 4:** Run the same command. Expected: PASS.
- [ ] **Step 5:** Commit (`formula: logical and math functions`).

### Task 6: Text and date functions

**Files:**
- Create: `internal/formula/funcs_text.go`, `internal/formula/funcs_date.go`
- Test: `internal/formula/funcs_text_test.go`, `internal/formula/funcs_date_test.go`

**Interfaces:**
- Consumes: the function table from Task 5; `Resolver.Now()` and `Resolver.Zone()`.

Functions: `BEGINS CONTAINS FIND LEFT RIGHT MID LEN LOWER UPPER LPAD RPAD TRIM SUBSTITUTE TEXT VALUE CASESAFEID BR DATE DATEVALUE DATETIMEVALUE DAY MONTH YEAR WEEKDAY DAYOFYEAR ISOWEEK ISOYEAR ADDMONTHS TODAY NOW UNIXTIMESTAMP FROMUNIXTIME`.

- [ ] **Step 1: Write the failing tests** (database), including:
  - `TestTextNonASCII`: `LEN`, `LEFT` and `MID` on `é`, `日本` and `😀`, matching Task 1's observed unit.
  - `TestCaseSafeID`: a 15-character ID gives the 18-character ID (use `recordid.Checksum` as the oracle).
  - `TestTextOfTypes`: `TEXT` of a number, a date, a date-time and a picklist matches the corpus formats.
  - `TestDateEdges`: `ADDMONTHS(DATE(2024,1,31),1)=2024-02-29`; `DATE(2023,2,29)` gives `e=true`; `DATEVALUE` of a date-time at 23:30 local time in `America/Los_Angeles` follows the observed zone rule.
  - `TestTodayNow`: with the resolver's `Now` fixed at `2026-03-08T09:30:00Z` and zone `America/Los_Angeles`, `TODAY()` is `2026-03-08` and `NOW()` equals the bound instant.
- [ ] **Step 2:** Run `go test ./internal/formula -run 'TestText|TestCaseSafe|TestDate|TestToday' -v`. Expected: FAIL.
- [ ] **Step 3:** Implement the table entries. `CASESAFEID` is a pure SQL expression over the 15 characters, not a call out to Go.
- [ ] **Step 4:** Run the same command. Expected: PASS.
- [ ] **Step 5:** Commit (`formula: text and date functions`).

### Task 7: Table resolver and in-memory evaluation

**Files:**
- Create: `internal/formula/table.go` (`TableResolver`), `internal/formula/eval.go`
- Test: `internal/formula/table_test.go`, `internal/formula/eval_test.go`

**Interfaces:**
- Consumes: `Resolver` and `(*Checked).SQL`.
- Produces:

```go
// TableResolver resolves columns over a root alias, adding tenant-scoped
// LEFT JOINs for parents. It applies no sharing or field-level security.
type TableResolver struct { /* root alias, joins, args, now, zone */ }
func NewTableResolver(root string, now time.Time, zone *time.Location, firstArg int) *TableResolver
func (t *TableResolver) Joins() string // " LEFT JOIN … " clauses to append after FROM
func (t *TableResolver) Args() []any

type Env struct{ Now time.Time; Zone *time.Location }
type Result struct{ Value any; Err bool } // string (numbers and dates), bool, time.Time (date-times, UTC) or nil
func Eval(ctx context.Context, tx pgx.Tx, snap *metadata.Snapshot, c *Checked, object string, env Env, rows []map[string]any) ([]Result, error)
```

`Eval` builds `SELECT (expr).v::text-or-native, (expr).e FROM (VALUES (…), …) AS r(tenant_id, <columns>) <joins> ORDER BY r.ord`. Every cell is bound with an explicit cast to the field's SQL type, and `tenant_id` is bound to `snap.Tenant`. It batches at 500 rows. Input values are the field's API name mapped to a string (numbers as decimal strings, dates as `YYYY-MM-DD`), a bool, a `time.Time` or nil.

- [ ] **Step 1: Write the failing tests.**
  - `TestResolverNullLookup`: a null `Account__c` makes `Account__r.Acct_Num__c` blank.
  - `TestResolverTenantIsolation`: a lookup ID that exists only in another tenant reads as blank.
  - `TestEvalMatchesQuery`: for 20 formulas over 5 seeded rows, `Eval` on the rows' values equals `SELECT` through `TableResolver` on the stored rows.
  - `TestEvalBatch`: 1,201 rows come back in input order.
  - `TestEvalInTx`: a division-by-zero row inside the caller's transaction leaves it usable.
- [ ] **Step 2:** Run `go test ./internal/formula -run 'TestResolver|TestEval' -v`. Expected: FAIL.
- [ ] **Step 3:** Implement both.
- [ ] **Step 4:** Run the same command. Expected: PASS.
- [ ] **Step 5:** Commit (`formula: table resolver and in-memory evaluation`).

### Task 8: Corpus test, docs and finish

**Files:**
- Create: `internal/formula/corpus_test.go`, `openspec/changes/plan-60-formula-engine/proposal.md`, `openspec/changes/plan-60-formula-engine/tasks.md`, `openspec/changes/plan-60-formula-engine/specs/formula-engine/spec.md`
- Modify: `docs/compat/plan-60-formula-engine.md` (decisions, gaps, function list, limits), `docs/paths/README.md` (a Plan 60 status line when it merges)

**Interfaces:**
- Consumes: everything above, and the corpus format from Task 1.

- [ ] **Step 1: Write `TestCorpus`.** For every case in `testdata/corpus/*.json`:
  - Create the probe object and fields from Task 1 in a fresh test tenant (once per test run).
  - Compile with the case's options. A `problem` case must match the code and message exactly.
  - Otherwise, evaluate the formula both through `Eval` and through a `SELECT` with `TableResolver` over an inserted row, and require both results to equal `want`.
  - Report failures by case `id` and `evidence`.
- [ ] **Step 2:** Run `go test ./internal/formula -run TestCorpus -v`. Fix the engine (not the corpus) until it passes. If an `observed` case can't be met within this plan's scope, leave it in the corpus marked `"skip": "G60-NN"`, add that gap row, and count the skips in the record.
- [ ] **Step 3:** Write the OpenSpec change and finish the compatibility record: sources, decisions D60-xx, gaps G60-xx, the supported function list, the limits and the corpus counts (observed, documented, skipped).
- [ ] **Step 4:** Run `go vet ./... && gofmt -l . && sh scripts/check-file-size.sh && go test ./internal/formula/... ./internal/migration/...`. Expected: no output from `gofmt`, and every check passing.
- [ ] **Step 5:** Commit (`formula: corpus test and Plan 60 record`). Then run the final whole-branch review. Then push `plan-60-formula-engine` and open the pull request with `Closes #108`.
