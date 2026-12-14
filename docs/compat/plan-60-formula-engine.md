# Plan 60 — Formula engine: observation and decisions

Status: 2026-12-13. Task 1 (observation and corpus) of
[Plan 60](../superpowers/plans/2026-12-13-plan-60-formula-engine.md); design in
the [spec](../superpowers/specs/2026-12-12-plan-60-formula-engine-design.md).
Task 8 adds the executable corpus, function list and implementation limits.

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). Behavior was observed through
the Metadata API (deploy) and the REST API (query) with unmodified Salesforce
CLI commands. No CLI, plugin or library source was read. Public pages are
cited and paraphrased.

- `observed`: captured from the reference org on 2026-12-13.
- `documented`: a public Salesforce page, read in full, states it. No row in
  this record is `documented` (G60-01).
- `extract`: only a search-result extract of a page states it.
- `assumed`: a candidate choice. A gap says what would settle it.

## How it was observed

| Item | Value |
|---|---|
| Org | Reference trial org (`salescompel-reference-admin-fresh`), "Base Edition", single currency, API 68.0 available |
| Client | `@salesforce/cli` 2.160.6; metadata source API 65.0 (deployed through the v68.0 SOAP API); REST `/services/data/v65.0/query` |
| Running user | System Administrator profile, locale `en_US`, time zone `America/Los_Angeles` (one pass under `Asia/Tokyo`, then restored) |
| Probe | [`compat/probes/plan-60/`](../../compat/probes/plan-60/): metadata, case lists, runner scripts |
| Corpus | [`internal/formula/testdata/corpus/`](../../internal/formula/testdata/corpus/) |

**Probe host.** The brief asks for a custom object `SC_Formula_Probe__c`.
The edition refuses it ("reached maximum number of custom objects"). The probe
fields were put on **Contact** instead, with the same API names: `Num__c`
Number(18,4), `Cur__c` Currency(16,2), `Pct__c` Percent(5,2), `Text__c`
Text(255), `Date__c`, `DateTime__c`, `Check__c`, `Pick__c` (restricted
picklist A, B, C) and `Account__c` Lookup(Account, relationship
`Account__r`), plus `Acct_Num__c` Number(18,2) on Account. Formulas only use
these fields, so the corpus is written against `SC_Formula_Probe__c` as
planned (G60-02). A permission set granted read access to the fields.

**Field limit and batching.** Contact allows 25 custom fields here. Nine are
inputs, leaving 16. Deleted fields keep counting until erased, so creating and
deleting fields per batch would have run out. Instead 16 formula fields
(`F000__c`–`F015__c`) were created once and **redeployed with a new formula,
return type and scale for each batch of 16 cases** (deploy, query, next
batch). The 300 value formulas, the discriminators and the Tokyo pass took
about 30 deploys; Salesforce accepted changing a formula field's return type
in place.

**Records.** Seven Contacts with chosen inputs (all blank; zero and empty
text; negatives; `0.3333` and `é日本😀`; large values and numeric text; mixed
case `MiXeD café ß`) and two Accounts (`Acct_Num__c` 5 and blank). Dates cover
a leap day, month ends, a year end; date-times cover both 2024 US DST
changes and moments near midnight in Los Angeles. The API trimmed
`"  padded  "` to `padded` on insert; the corpus uses the values read back.

**Telling `#Error!` from blank.** The REST API shows both as `null` (D60-01).
Every case that came back `null` (and every Checkbox case in the errors
group) was rerun as a discriminator formula,
`"[" & IF(ISBLANK(<case>), "B", "V") & "]"` (Checkbox:
`"[" & IF(<case>, "T", "F") & "]"`). A blank result gives `[B]`; an error
makes the whole discriminator `null`. That decides between
`{"value": null}` and `{"error": true}`.

**Compile failures.** Invalid formulas were deployed with
`sf project deploy start --dry-run`, so nothing was saved. The problem cases
in the corpus each come from a deploy that held that formula alone, so every
message is attributed to exactly one case. The first pass ran 16 formulas
per deploy on Contact. Its driver read results by batch position instead of
slot, which misattributed the explicit-slot cycle probes. In fix round 1 every
multi-case problem was re-run one per deploy on an Account host (phase 2,
below), with the same messages. The cycles were re-run with correct
attribution (D60-15).

**Phase 2 (fix round 1, 2026-12-13).** Contact had no free slots, so phase 2
put `Num__c`, `Text__c`, `Check__c`, `Pick__c` and `Account__c` (lookup,
`Account__r`) on **Account**. It re-ran the problem cases one per dry-run
deploy and the cycle probes, and read ten literal-only precedence formulas
from two real Account formula fields. Every case records its host in
`probe_host`. The exact phase order is in
[`compat/probes/plan-60/README.md`](../../compat/probes/plan-60/README.md).

## Reference review (Step 1)

Formula-related release notes for API 60.0 (Spring '24) to 65.0 (Winter '26),
attempted 2026-12-13.

| Source | Result |
|---|---|
| Release notes PDFs on `resources.docs.salesforce.com` (releases 248–258) | Not read: the host's TLS certificate chain failed verification from this machine (curl error 60, fetch tool "unable to verify the first certificate"). Not bypassed. |
| Release notes on `help.salesforce.com` (e.g. `...id=release-notes.salesforce_release_notes.htm&release=258`) | Not read: the automated reader gets the page shell ("Loading", "Sorry to interrupt") without content. Retried in fix round 1 with the formula operators and functions page (`help.salesforce.com/articleView?id=sf.customize_functions.htm`): same shell. |
| Formula reference on `developer.salesforce.com` (`docs/atlas.en-us.usefulFormulaFields.meta/...`) | Fix round 1: HTTP 403 to the automated reader. |
| Search extracts (S1–S4) | Spring '24: "Explain Formula" (Einstein for Formulas), an assistant, no language change. Winter '26: Data Processing Engine formula functions and Change Data Capture of formula fields, neither the field formula language. Winter '27 (API 68.0, after the window): SOQL `FORMULA()` beta. No extract reports a change to formula-field functions, operators or null rules in 60.0–65.0. |
| Formula size tip sheet (S5, extract) | Compiled limit 15,000 bytes in all editions, with the message "Compiled formula is too big to execute (N characters). Maximum size is 15,000 characters". Older sources give 5,000. The org confirms 15,000 (D60-09). |
| Spanning relationships knowledge article (S6, extract) | 15 unique relationships per object, counted across formula fields and rules. The org confirms it (D60-08). Other extracts mention a 10-level depth; the org accepted 15 levels. |

Nothing in the review contradicts an observation. The review is incomplete
(G60-01).

## Observations

Value cases are in the corpus. The table lists the facts the decisions rest
on; the case id is given where one case shows it.

| Fact | Evidence |
|---|---|
| Operators `&&`, `||`, `!`, `==`, `!=`, `<>`, `/* */` comments and single-quoted strings all parse. | observed (logic-*) |
| `"B" < "a"` is true: text `<` compares by code order, case-sensitive. `=` on text is case-sensitive. | observed (logic-lt-text-case, logic-eq-text-case) |
| Field names are case-insensitive (`num__C + 1` works). | observed (logic-field-name-case) |
| `ROUND` is half away from zero (2.5 → 3, −2.5 → −3, 1.005 → 1.01). The result rounds to the field's scale the same way (0.125 → 0.13 at scale 2). | observed |
| `TEXT(number)` drops a leading zero and trailing zeros: `.5`, `-.5`, `1.5` for `1.50`, `.3333`. `TEXT(Pct__c)` gives the fraction (`.125` for 12.5%); `Pct__c * 2` is 0.25. A Percent formula of `0.25` shows 25. | observed |
| `TEXT(date)` is `YYYY-MM-DD`; `TEXT(datetime)` is `YYYY-MM-DD HH:MM:SSZ` in GMT whatever the user's zone. | observed (text-text-datetime, Tokyo pass) |
| `MOD` takes the dividend's sign (−7 mod 3 = −1, 7 mod −3 = 1) and `MOD(5, 0)` is 5, not an error. | observed |
| `MCEILING(-2.5)` = −2, `MFLOOR(-2.5)` = −3, `CEILING(-2.1)` = −3, `FLOOR(-2.1)` = −2. | observed |
| `^`: `0^0` = 1, `0^-1` is an error, `4^0.5` is an error (non-integer exponent), `(-2)^3` = −8. | observed |
| `VALUE` accepts `"1e3"` and `"+4"` and rejects `" 7 "` and `"abc"` (error). `ISNUMBER("1e3")` is true, `ISNUMBER(" 12")` and `ISNUMBER("1,000")` false. | observed |
| `ADDMONTHS` keeps month ends: Jan 31 → Feb 29 (leap) / Feb 28; Apr 30 → May 31; Feb 28 2023 → Mar 31. A fractional month count is truncated (1.9 → 1). | observed |
| Date ± fraction truncates the fraction (`Date__c + 1.7` adds 1, `- 0.5` adds 0). Date-time ± fraction keeps it (`+ 1/24` is one hour). | observed |
| `WEEKDAY` is 1 for Sunday … 7 for Saturday. `ISOWEEK`/`ISOYEAR` follow ISO 8601 (2024-12-30 is week 1 of 2025; 2021-01-01 is week 53 of 2020). | observed |
| `IF` evaluates only the chosen branch; `AND` and `OR` stop early; `CASE` does not: `CASE(1, 1, 5, 1/0)` is an error. | observed (errors-*) |
| `ISBLANK`, `BLANKVALUE` and `NULLVALUE` of an error are an error. An error anywhere in a text concatenation errors the result. | observed |
| `LPAD("ab", 4) & "|"` gives `ab|`; `LPAD("abcdef", 3)` gives `abc`; `RPAD("ab", 5, "xy")` gives `abxyx`. | observed |
| `MID("abc", 0, 2)` and `MID("abc", -1, 2)` give `ab`; `LEFT("abc", -1)` gives empty; `RIGHT("abc", 10)` gives `abc`. | observed |
| `UPPER("ß")` is `SS`; `UPPER` and `LOWER` handle accented letters. | observed |
| `SUBSTITUTE("aaa", "a", "")` is blank (empty text is null). `CONTAINS(x, "")` is true. | observed |
| `LEN("a\nb")` is 4: the backslash and `n` count as two characters. `\"` inside a string is a quote. | observed |
| `CASESAFEID("003000000000001")` is `003000000000001AAA`. `BR()` is the text `<br>`. | observed |
| `10^20` in a Number(18,0) formula comes back as `100000000000000000000`. `EXP(1000)` comes back over REST as `Infinity`, while `TEXT(EXP(1000))` gives all 435 digits. | observed |
| A 15-relationship path through a lookup that is blank evaluates to blank, not an error. | observed (null-span-15-missing-parent) |

## Decisions

| ID | Question | Decision | Basis |
|---|---|---|---|
| D60-01 | What REST returns for `#Error!` | A runtime error comes back as `null` for Number, Currency, Percent, Text, Date and DateTime formulas, and as `false` for Checkbox formulas, the same as a blank or false result. The engine keeps `err` separate (spec); Plan 61 must map an error to `null`/`false` on the wire. | observed (discriminator pass) |
| D60-02 | Division scale | Salesforce divides to about 40 significant digits (`TEXT(1/3)` is `.` followed by 40 threes; `TEXT(2/3)` ends in 7; `TEXT(12.5/3)` has 39 significant digits) and rounds the final value to the field's scale, half away from zero. The engine divides with at least 40 significant digits and leaves the final rounding to the caller. Cases with 40-digit `TEXT` output may need an exact match of that rule (G60-08). | observed |
| D60-03 | Operator precedence | From tightest to loosest: (1) unary `-`/`+` and `!`; (2) `*` and `/`, left-associative; (3) `^`, left-associative, **looser than `*` and `/`**; (4) `+` and `-`, left-associative; (5) `&`, which binds tighter than comparisons (its order against `+` can't be seen, since the types differ); (6) `=`, `==`, `!=`, `<>`, `<`, `<=`, `>`, `>=`; (7) `&&`; (8) `\|\|`. Evidence: `-2^2` = 4, `-2^2*3` = 64 (`(-2)^(2*3)`), `2^-1*4` = 0.0625 (`2^(-1*4)`), `2 * 3 ^ 2` = 36 (`(2*3)^2`), `2*2^3` = 64, `2^3*2` = 64 (`2^(3*2)`), `8/2^2` = 16 (`(8/2)^2`), `2^2/2` = 2 (`2^(2/2)`), `-2*3^2` = 36, `2^3^2` = 64 (left), `8/4/2` = 1, `10-4-3` = 3, `2^1+1` = 3, `1+2^2` = 5, `10-2^2` = 6, `1 + 2 * 3` = 7, `"a" & "b" = "ab"` true, `true \|\| false && false` true. | observed (logic-prec-*) |
| D60-04 | `LEN` unit | Code points for values that reach the formula at run time: `LEN("é日本😀")` from a field is 4, `RIGHT(.., 1)` is `😀`, and `LEN(Text__c & "😀")` counts the emoji once. A formula made only of literals is computed when it is saved, in UTF-16 units: `LEN("😀")` is 2, `LEFT("😀a", 1)` and `MID("a😀b", 3, 1)` give U+FFFD, `FIND("b", "a😀b")` is 4. The engine uses code points everywhere; the literal-only astral cases are G60-07. | observed |
| D60-05 | Time zones | `TODAY()` is the date in the user's zone. `DATEVALUE(datetime)` converts to the user's zone (2024-01-01T07:59:59Z is 2023-12-31 in Los Angeles and 2024-01-01 in Tokyo), so `DATEVALUE(NOW()) = TODAY()`. `DATETIMEVALUE(text)` reads `YYYY-MM-DD HH:MM:SS` as GMT and rejects date-only and ISO `T…Z` text (error). `DATETIMEVALUE(date)` and `UNIXTIMESTAMP(date)` use GMT midnight. `TEXT(datetime)` is GMT. Corpus cases carry `tz`; 29 date cases are repeated under `Asia/Tokyo`. | observed |
| D60-06 | Cross-object references and sharing | Not settled (G60-03). The engine reads parent fields without sharing or field-level checks, as the spec says; Plan 61 decides what readers see. | assumed |
| D60-07 | Parent currency values | Not settled (G60-04). Keep the spec's rule: a cross-object or cross-record currency reference in a multi-currency tenant is refused with `currency-cross-object`. | assumed |
| D60-08 | Relationship limits | 15 unique relationships per object. Each distinct path counts (`Account.Owner` and `Account__r.Owner` count separately), across every formula on the object; the 16th is refused with "The formula references fields across 16 unique relationships while only 15 are allowed. Please contact support at salesforce.com for more assistance." The message always says 16. No separate depth limit was found: a path of 15 relationships was accepted. The engine enforces 15 unique relationships per formula with code `too-many-relationships`, and drops the planned depth limit of 10 (or keeps `span-too-deep` only for depths over 15, which the unique count already prevents). Per-object counting needs the object's other formulas (G60-10). | observed |
| D60-09 | Compiled size | The limit is 15,000 characters of Salesforce's compiled form, not 5,000. Five references to a 1,117-character formula compiled to 21,237 and were refused; three were accepted (no count is reported on success). Salesforce's compiled form was about 3.8 times the inlined source here, so the spec's "inlined source ≤ 5,000" rule would accept formulas of roughly 4,000–5,000 inlined characters that Salesforce refuses. The engine accepts up to 15,000 characters of inlined source. This permits some locally authored formulas that Salesforce refuses. The reported count can't be reproduced (G60-06). | observed |
| D60-10 | Source length | 3,900 characters are accepted; 3,901 are refused with "Formula is too long (3,901 characters).  Maximum length is 3,900 characters" (two spaces after the period). | observed |
| D60-11 | Blank handling | `BlankAsZero` turns a blank number field (also through a missing parent) into 0 before anything else, so `ISBLANK(Num__c)` is false and `BLANKVALUE(Num__c, 9)` is 0. `BlankAsBlank` propagates blank through arithmetic, `MAX` and `TEXT`; a comparison with blank is false (`Num__c = 0`, `Num__c > -1`). Text: empty is blank, `Text__c = ""` is true for both, `ISNULL(text)` is always false, `Text__c & "x"` is `x`, `LEN` of blank is 0, `Text__c != "x"` is true. | observed |
| D60-12 | Problem messages and positions | Messages are recorded verbatim, without the trailing HTML "Tell me more" link (which carries instance and release identifiers) that the API appends to the picklist message. The Metadata API gives no position inside the formula: its line and column point at the `<formula>` element of the deployed object file. Each problem case keeps them as `metadata_pos` and carries no formula position; SalesCompel's positions are its own (G60-05). In `want`, the cycle message's object name is normalized to `SC_Formula_Probe__c`; the text as observed (with `Account`) is kept in `observed_message`. | observed |
| D60-13 | Picklists | A picklist is allowed in `ISPICKVAL`, `CASE` and `TEXT` only. `ISBLANK(Pick__c)` is refused with the picklist message, contrary to the spec's type table, which must drop `ISBLANK`. `ISPICKVAL(Pick__c, "")` is true for a blank picklist. | observed |
| D60-14 | Function arity | `TRUNC` needs two arguments ("Incorrect number of parameters for function 'TRUNC()'. Expected 2, received 1"). | observed |
| D60-15 | Cycles | Both dry runs and real deploys refuse a cycle: a self-reference, a field closing a cycle with one already saved, and two fields that refer to each other in the same deploy. The message names the path from the field being saved: "Formula cannot use another formula field that directly or indirectly refers to itself. Account.F000__c -> Account.F001__c -> Account.F000__c". (The first pass reported that a dry run missed the two-field cycle. That was the attribution bug described above; fix round 1 retested with correct attribution.) The engine always checks cycles. | observed (phase 2) |
| D60-16 | Volatile functions | `TEXT(TODAY())` and `TEXT(NOW())` were observed (2026-12-12 in Los Angeles and 2026-12-13 in Tokyo at 06:42Z) but are not corpus cases. The corpus keeps only time-independent checks (`YEAR(TODAY()) >= 2026`, `TODAY() - DATEVALUE(NOW())` = 0). | observed |

### Corpus format

As in the plan, with these rules:

- `want.value` numbers are fixed-point strings at the case's `scale`
  (`12.50`), the REST value padded with zeros and never rounded. Dates are
  `YYYY-MM-DD`; date-times `YYYY-MM-DDTHH:MM:SSZ`.
- `inputs` lists only the input fields the formula names, as read back after
  insert (a blank text field is `null`). `parent` appears only when the
  formula uses `Account__r`: `null` means no parent; otherwise it holds
  `Name` and `Acct_Num__c`.
- `inputs` includes fields read through referenced formulas (`formulas`),
  matched as whole field names: `Num__c` doesn't match inside
  `Account__r.Acct_Num__c`.
- When the formula follows `Account__r.Parent`, the `parent` object also
  holds `"Parent": null`: the probe accounts have no parent, so the chain
  ends after the first account.
- `captured` is the capture date the runner saved for that case.
  `probe_host` is the object that hosted the formula (`Contact` or
  `Account`).
- Optional keys:
  - `field`: the API name of the formula field being compiled (cycle
    cases).
  - `formulas`: other formula fields the case refers to, by API name, each
    with `source`, `type`, `scale` and `blanks` (inlining, cycle and
    compiled-size cases). Task 8 feeds them to `Options.Formula`.
  - `schema`: present when the formula follows relationships beyond
    `Account__r.Name` and `Account__r.Acct_Num__c`. It is one fixed
    structure: per object (`SC_Formula_Probe__c`, `Account`, `User`), its
    `fields` (name → type) and `relationships` (relationship name → target
    object). The probe object has `Account__r`, `Owner`, `CreatedBy` and
    `LastModifiedBy`. Account has `Name`, `Acct_Num__c`, `Parent`, `Owner`,
    `CreatedBy` and `LastModifiedBy`. User has `Alias`, `LastName` and
    `Manager`, and no `Owner`, which is why `span-owner-chain` fails.
  - `metadata_pos` (problems): the Metadata API's `lineNumber` and
    `columnNumber`, which locate the `<formula>` element and are not formula
    positions.
  - `observed_message` (problems): the message as observed, when `want`
    normalizes it.
- Problem `code`s are the plan's codes, chosen by message.
- Left out: `1/3` at scale 17 (REST sends a double, so only 16 digits came
  back), `EXP(1000)` as a number (`Infinity` over REST), and the two volatile
  cases.

### Corpus counts

| File | Observed | Documented | Assertions passed | Skipped by gap |
|---|---:|---:|---:|---|
| logic.json | 87 | 0 | 87 | 0 |
| math.json | 85 | 0 | 84 | 1 (G60-08) |
| text.json | 78 | 0 | 72 | 6 (G60-07) |
| date.json | 89 | 0 | 89 | 0 |
| null.json | 66 | 0 | 66 | 0 |
| errors.json | 41 | 0 | 41 | 0 |
| problems.json | 38 | 0 | 37 | 1 (G60-06) |
| **Total** | **484** | **0** | **476** | **8** |

Both 15-relationship null cases run against a physical Account self-lookup.
The third and two-thirds division cases now match their observations. Only
`math-text-div-num-typ` still differs under G60-08. D60-09 accepts the
5,597-character expansion in `problems-too-big-expr-5`, so that case is
skipped under G60-06. The reference reports 21,237 compiled characters.

## Gaps

| ID | Gap | Status |
|---|---|---|
| G60-01 | The API 60.0–65.0 release notes and the formula reference pages were not read in full (TLS failure on `resources.docs.salesforce.com`, page shell on `help.salesforce.com`). The review rests on search extracts, and no case is `documented`. | open |
| G60-02 | The edition allows no custom object, so the probe fields lived on Contact. Behavior on a custom object is assumed identical; the cycle message's object name was rewritten. | open |
| G60-03 | Whether a cross-object reference shows parent values the reader can't see. Needs a second, restricted user; the trial has one admin. No official page was read. | open |
| G60-04 | Whether a parent's currency value is converted. The org is single-currency, and enabling multi-currency can't be undone. | open |
| G60-05 | Salesforce reports no position for formula errors through the Metadata API. Positions are SalesCompel's own. | open |
| G60-06 | The compiled size in the too-big message (`21,237`) can't be reproduced. | open |
| G60-07 | Literal-only formulas with astral-plane text count UTF-16 units (D60-04). Cases: text-len-emoji, text-left-emoji, text-mid-emoji, text-right-emoji-literal, text-find-in-literal-emoji, text-len-emoji-upper. | open |
| G60-08 | 40-significant-digit division in `TEXT()` output (`math-text-div-num-typ`). | open |
| G60-09 | REST returns numbers as doubles, so values with more than about 15 significant digits can't be checked through it. | open |
| G60-10 | The relationship limit counts across all formulas on an object; `Compile` sees one formula. Plan 61 needs the object's other formulas to apply it. | open |
| G60-11 | Only formula fields were observed, not validation rules, defaults or Flow. | open |
| G60-12 | The deleted probe fields stay in the org's deleted-fields list until Salesforce erases them (about 15 days) or someone erases them in Setup. The API refused to purge them. That is 25 on Contact, which fills Contact's 25-field limit, and 8 on Account (phase 1 `Acct_Num__c` plus phase 2's five inputs and two formula fields), leaving 16 free there. | open |
| G60-13 | The compiler refuses a polymorphic relationship with the unknown-field diagnostic when its lookup has multiple possible targets. | open |
| G60-14 | Number + Date, with the number on the left, is refused. Reference behavior is unobserved. | open |
| G60-15 | LPAD/RPAD widths, predicted SUBSTITUTE output lengths and concatenation results (`&` or text `+`) exceeding 131,072 characters produce a runtime error. Pass-through functions and Eval text inputs have no such cap. The Salesforce ceiling is unobserved. | open |
| G60-16 | Below approximately 1e-960, power, exponential and logarithmic calculations can lose significant digits at PostgreSQL's 1,000 fractional-digit limit. | open |
| G60-17 | Eval accepts fixed-point numeric inputs with at most 40 integer and 40 fractional digits. | open |
| G60-18 | A referenced formula’s scale is not applied before use in another formula (unobserved). | open |
| G60-19 | An outer BlankAsZero formula does not coalesce a referenced formula’s blank result (unobserved). | open |

## Supported functions and limits

| Family | Functions |
|---|---|
| Logic and blanks | AND, OR, NOT, IF, CASE, ISBLANK, ISNULL, NULLVALUE, BLANKVALUE, ISNUMBER, ISPICKVAL |
| Numeric | ABS, CEILING, FLOOR, MCEILING, MFLOOR, ROUND, TRUNC, MOD, MAX, MIN, SQRT, EXP, LN, LOG |
| Text and conversion | BEGINS, CONTAINS, FIND, LEFT, RIGHT, MID, LEN, LOWER, UPPER, LPAD, RPAD, TRIM, SUBSTITUTE, TEXT, VALUE, CASESAFEID, BR |
| Dates and times | DATE, DATEVALUE, DATETIMEVALUE, DAY, MONTH, YEAR, WEEKDAY, DAYOFYEAR, ISOWEEK, ISOYEAR, ADDMONTHS, TODAY, NOW, UNIXTIMESTAMP, FROMUNIXTIME |

Compilation allows 3,900 source characters, 15,000 inlined characters, 15 distinct relationship paths, 4,000 nodes, nesting depth 64 and 256 KiB of generated SQL (Compile reserves 1 KiB using worst-case identifier and placeholder sizes). Parentheses, calls, unary operators and right operands increase nesting depth. A binary operator’s left operand keeps its parent’s depth. Numeric magnitudes reaching 10^1000 produce an error. Power results below 10^-1000 in magnitude underflow to zero. Dates and datetimes cover years 1700 through 4000 inclusive. Eval processes up to 500 rows per batch. G60-15 through G60-17 describe the text and numeric precision bounds.

## Unobserved assumptions

- CASE accepts an omitted default and yields blank if no key matches. Errors in untaken WHEN results are ignored. An error in the default propagates even on a match (observed).
- NULLVALUE on text returns its first argument. BLANKVALUE propagates an error in its default even when the first argument supplies the value.
- ISNUMBER accepts both `"+1"` and `"1."`. AND, OR, MAX and MIN require at least one argument.
- FIND with an empty needle returns the start position.
- A blank date or datetime with an ordinary numeric offset stays blank. The absolute-offset guard in `offsetSQL` applies independently: a magnitude above 840,422 days sets the error flag even for a blank base. With a populated base, crossing the supported date range also sets the flag.
- G60-15 limits pad widths, predicted substitution lengths and concatenation results. Pass-through functions and Eval accept longer text.

## Differences from the implementation plan

- `NewTableResolver(snap, root, now, zone, firstArg)` takes the metadata snapshot to resolve tenant-specific tables. Eval binds one array per column and uses PostgreSQL unnest to retain row order across batches. `Checked.Object` identifies the compilation root so Eval can reject an object mismatch.
- The parser follows D60-03 for unary operators, multiplication, division and left-associative exponentiation. Compilation uses D60-09's inlined-source limit. Relationship counting follows D60-08 and picklist use follows D60-13.
- MOD(x, 0) returns x. IF, AND and OR short-circuit per the corpus. A non-integer exponent produces a runtime error, including for a positive base.

## Cleanup

On 2026-12-13: the 7 probe Contacts and 2 Accounts were deleted
(`SELECT COUNT()` 0 for both), the permission set assignment was deleted,
and a destructive deploy (`compat/probes/plan-60/destroy/`) removed the 25
Contact fields, `Account.Acct_Num__c` and the permission set (27
components, Succeeded). Describe on Contact and Account lists no custom
fields; the permission set query returns 0. The user's time zone is back to
`America/Los_Angeles`.

Phase 2 (fix round 1, same day): the precedence Account was deleted by its
script. The permission set assignment was deleted. A destructive deploy
(`compat/probes/plan-60/phase2/p5_cleanup.py`) removed the five Account
inputs, `F000__c`, `F001__c` and the permission set (8 components,
Succeeded). Describe on Account lists no custom fields, and
`SELECT COUNT()` returns 0 for both the permission set and Accounts named
`SC Probe%`.

Open: deleted fields (G60-12) and the deleted records in the recycle bin.

## Sources

Accessed 2026-12-13, all through search extracts (G60-01).

| ID | Page |
|---|---|
| S1 | Salesforce Admins blog, "Einstein for Formulas" (Spring '24) — `admin.salesforce.com/blog/2024/einstein-for-formulas-spring-24` |
| S2 | Winter '26 release notes — `help.salesforce.com/s/articleView?language=en_US&id=release-notes.salesforce_release_notes.htm&release=258&type=5` (shell only) |
| S3 | Salesforce Developers blog, Winter '27 developer guide — `developer.salesforce.com/blogs/2026/10/developers-guide-to-the-winter-27-release` |
| S4 | Spring '24 and Summer '24 developer posts — `developer.salesforce.com/blogs/2024/01/spring24-developers`, `developer.salesforce.com/blogs/2024/05/summer24-developers` |
| S5 | Formula size tip sheet — `resources.docs.salesforce.com/242/latest/en-us/sfdc/pdf/salesforce_formula_size_tipsheet.pdf` |
| S6 | Knowledge article on spanning relationships — `help.salesforce.com/HTViewSolution?id=000006372` |
