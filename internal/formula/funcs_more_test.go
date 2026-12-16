package formula

import (
	"html"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
)

// sqlIn compiles src in ctx and emits it with a root-row resolver.
func sqlIn(t *testing.T, s *metadata.Snapshot, obj, src string, ctx Context, typ Type) (string, []any) {
	t.Helper()
	c, p := Compile(s, obj, src, Options{Type: typ, Blanks: BlankAsBlank, Context: ctx})
	if len(p) > 0 {
		t.Fatal(src, p)
	}
	r := new(rootResolver)
	sql, err := c.SQL(r)
	if err != nil {
		t.Fatal(src, err)
	}
	return sql, r.args
}

// evalIn evaluates src, compiled in ctx, on transient probe rows.
func evalIn(t *testing.T, tx pgx.Tx, s *metadata.Snapshot, ctx Context, src string, typ Type, rows ...map[string]any) []Result {
	t.Helper()
	c, p := Compile(s, probeObject, src, Options{Type: typ, Blanks: BlankAsBlank, Context: ctx})
	if len(p) > 0 {
		t.Fatal(src, p)
	}
	got, err := Eval(t.Context(), tx, s, c, probeObject, Env{}, rows)
	if err != nil || len(got) != len(rows) {
		t.Fatal(src, got, err)
	}
	return got
}

type refusal struct {
	src  string
	ctx  Context
	code string
	msg  string
}

func checkRefused(t *testing.T, s *metadata.Snapshot, cases []refusal) {
	t.Helper()
	for _, tc := range cases {
		p := Check(s, "Probe__c", tc.src, Options{Type: TAny, Context: tc.ctx})
		if len(p) != 1 || p[0].Code != tc.code || !strings.Contains(p[0].Message, tc.msg) {
			t.Errorf("%s in %d: %v, want %s %q", tc.src, tc.ctx, p, tc.code, tc.msg)
		}
	}
}

func TestIncludesCheck(t *testing.T) {
	s := probeSnapshot()
	for _, tc := range []struct {
		src string
		ctx Context
	}{
		{"INCLUDES(Multi__c, 'A')", ContextField}, {`NOT(INCLUDES(multi__C, "B"))`, ContextField},
		{"INCLUDES(Multi__c, 'A')", ContextValidation}, {"INCLUDES(PRIORVALUE(Multi__c), 'A')", ContextValidation},
	} {
		c, p := Compile(s, "Probe__c", tc.src, Options{Type: TBool, Context: tc.ctx})
		if len(p) > 0 || c.Type != TBool || len(c.Reads) != 1 || c.Reads[0].Field.Name != "Multi__c" {
			t.Errorf("%s: %+v %v", tc.src, c, p)
		}
	}
	const literal = "Incorrect parameter type for function 'INCLUDES()'. Expected a non-empty text literal"
	const multi = "Incorrect parameter type for function 'INCLUDES()'. Expected Multi-Select Picklist, received "
	const unsupportedMulti = "Field type MultiselectPicklist is not supported yet"
	checkRefused(t, s, []refusal{
		{"INCLUDES(Multi__c, '')", ContextField, CodeWrongArgType, literal},
		{"INCLUDES(Multi__c, Text__c)", ContextField, CodeWrongArgType, literal},
		{"INCLUDES(Multi__c, 'A' & 'B')", ContextField, CodeWrongArgType, literal},
		{"INCLUDES(Multi__c, NULL)", ContextField, CodeWrongArgType, literal},
		{"INCLUDES(Pick__c, 'A')", ContextField, CodeWrongArgType, multi + "Picklist"},
		{"INCLUDES(PRIORVALUE(Pick__c), 'A')", ContextValidation, CodeWrongArgType, multi + "Picklist"},
		{"INCLUDES(Text__c, 'A')", ContextField, CodeWrongArgType, multi + "Text"},
		{"INCLUDES(NULL, 'A')", ContextField, CodeWrongArgType, multi + "Any"},
		{"INCLUDES(Multi__c)", ContextField, CodeWrongArgCount, "Expected 2, received 1"},
		{"INCLUDES(Multi__c, 1)", ContextField, CodeWrongArgType, "Expected Text, received Number"},
		{"INCLUDES(PRIORVALUE(Multi__c), 'A')", ContextField, CodeFunctionContext, "PRIORVALUE"},
		{"INCLUDES(Multi__c, 'A')", ContextDefault, CodeFieldInDefault, "Default values can't reference fields"},
		// A multi-select picklist binds nowhere else.
		{"Multi__c", ContextField, CodeUnsupportedFieldType, unsupportedMulti},
		{"ISPICKVAL(Multi__c, 'A')", ContextField, CodeUnsupportedFieldType, unsupportedMulti},
		{"TEXT(Multi__c)", ContextField, CodeUnsupportedFieldType, unsupportedMulti},
		{"CASE(Multi__c, 'A', 1, 0)", ContextField, CodeUnsupportedFieldType, unsupportedMulti},
		{"ISBLANK(Multi__c)", ContextField, CodeUnsupportedFieldType, unsupportedMulti},
		{"INCLUDES(IF(TRUE, Multi__c, Multi__c), 'A')", ContextField, CodeUnsupportedFieldType, unsupportedMulti},
		{"INCLUDES(Multi__c, 'A') && ISPICKVAL(Multi__c, 'A')", ContextField, CodeUnsupportedFieldType, unsupportedMulti},
		{"ISCHANGED(Multi__c)", ContextValidation, CodeUnsupportedFieldType, unsupportedMulti},
		{"PRIORVALUE(Multi__c) = 'A'", ContextValidation, CodeUnsupportedFieldType, unsupportedMulti},
	})
	// The literal refusal names the second argument's position.
	if p := Check(s, "Probe__c", "INCLUDES(Multi__c, '')", Options{Type: TAny}); len(p) != 1 || p[0].Pos != (Pos{1, 20}) {
		t.Fatal(p)
	}
}

func TestMoreFunctionChecks(t *testing.T) {
	s := probeSnapshot()
	for _, src := range []string{
		"HYPERLINK('a', 'b')", "HYPERLINK(Text__c, Text__c, '_self')", "IMAGE('a', 'b')", "IMAGE('a', 'b', 1)", "IMAGE('a', 'b', 1, Num__c)",
		"CURRENCYRATE('EUR')", "CURRENCYRATE(Text__c)", "CURRENCYRATE(NULL)",
	} {
		if p := Check(s, "Probe__c", src, Options{Type: TAny}); len(p) > 0 {
			t.Errorf("%s: %v", src, p)
		}
	}
	checkRefused(t, s, []refusal{
		{"IMAGE('a', 'b')", ContextValidation, CodeUnsupportedFunction, "IMAGE is not available in validation rules"},
		{"IMAGE('a', 'b')", ContextDefault, CodeUnsupportedFunction, "IMAGE is not available in default values"},
		{"HYPERLINK('a')", ContextField, CodeWrongArgCount, "Expected 2 or 3, received 1"},
		{"HYPERLINK('a', 'b', 'c', 'd')", ContextField, CodeWrongArgCount, "Expected 2 or 3, received 4"},
		{"HYPERLINK(1, 'b')", ContextField, CodeWrongArgType, "Expected Text, received Number"},
		{"IMAGE('a')", ContextField, CodeWrongArgCount, "Expected 2 to 4, received 1"},
		{"IMAGE('a', 'b', 'c')", ContextField, CodeWrongArgType, "Expected Number, received Text"},
		{"CURRENCYRATE()", ContextField, CodeWrongArgCount, "Expected 1, received 0"},
		{"CURRENCYRATE('EUR', 1)", ContextField, CodeWrongArgCount, "Expected 1, received 2"},
		{"CURRENCYRATE(1)", ContextField, CodeWrongArgType, "Expected Text, received Number"},
		{"VLOOKUP()", ContextValidation, CodeUnsupportedFunction, "Function VLOOKUP is not supported yet"},
		{"TIMEVALUE('1')", ContextField, CodeUnsupportedFunction, "Function TIMEVALUE is not supported yet"},
	})
	// Each is available in a default value; HYPERLINK and CURRENCYRATE read no field.
	for _, src := range []string{"HYPERLINK('/x', $User.Alias)", "CURRENCYRATE('EUR')", "REGEX($User.Alias, '[a-z]+')"} {
		if p := Check(standardSnapshot(), "Account", src, Options{Type: TAny, Context: ContextDefault}); len(p) > 0 {
			t.Errorf("%s: %v", src, p)
		}
	}
}

// escapedSQL is html.EscapeString of v in SQL, as the golden strings spell it.
func escapedSQL(v string) string {
	return `replace(replace(replace(replace(replace(coalesce(` + v + `,''),'&','&amp;'),'''','&#39;'),'<','&lt;'),'>','&gt;'),'"','&#34;')`
}

func TestMoreFunctionsSQL(t *testing.T) {
	s := probeSnapshot()
	sql, args := sqlIn(t, s, "Probe__c", "INCLUDES(Multi__c, 'A')", ContextField, TBool)
	want := `(SELECT ROW(CASE WHEN (a0).e OR (a1).e THEN NULL ELSE coalesce((a1).v=ANY(string_to_array((a0).v,';')),false) END,(a0).e OR (a1).e)::sc_formula.bool` +
		` FROM (SELECT ROW(NULLIF(r."multi__c",''),false)::sc_formula.txt AS a0,ROW(NULLIF($1::text,''),false)::sc_formula.txt AS a1 OFFSET 0) s)`
	if sql != want || !reflect.DeepEqual(args, []any{"A"}) {
		t.Errorf("INCLUDES:\n%s\n%v", sql, args)
	}

	sql, args = sqlIn(t, s, "Probe__c", "REGEX(Text__c, '[0-9]{3}')", ContextValidation, TBool)
	want = `(coalesce((a0).v,'')<>'' AND coalesce(((a0).v COLLATE "C") ~ ('^(?:'||coalesce((a1).v,'')||')$'),false))`
	if !strings.Contains(sql, want) || strings.Contains(sql, "[0-9]") || !reflect.DeepEqual(args, []any{"[0-9]{3}"}) {
		t.Errorf("REGEX:\n%s\n%v", sql, args)
	}

	script := `starts_with(lower(regexp_replace(coalesce((a0).v,''),E'[\\x01-\\x20]','','g') COLLATE "C"),'javascript:')`
	sql, args = sqlIn(t, s, "Probe__c", "HYPERLINK(Text__c, 'Site')", ContextField, TText)
	link := `'<a href="'||` + escapedSQL("(a0).v") + `||'" target="'||'_blank'||'">'||` + escapedSQL("(a1).v") + `||'</a>'`
	if !strings.Contains(sql, "ELSE NULLIF("+link+",'') END") || !strings.Contains(sql, "COALESCE("+script+",false)") || !reflect.DeepEqual(args, []any{"Site"}) {
		t.Errorf("HYPERLINK:\n%s\n%v", sql, args)
	}
	sql, _ = sqlIn(t, s, "Probe__c", "HYPERLINK(Text__c, 'Site', '_self')", ContextField, TText)
	if !strings.Contains(sql, `||'" target="'||`+escapedSQL("(a2).v")+`||'">'||`) {
		t.Errorf("HYPERLINK target:\n%s", sql)
	}

	sql, args = sqlIn(t, s, "Probe__c", "IMAGE(Text__c, 'Logo')", ContextField, TText)
	image := `'<img src="'||` + escapedSQL("(a0).v") + `||'" alt="'||` + escapedSQL("(a1).v") + `||'"'||' border="0"/>'`
	if !strings.Contains(sql, "ELSE NULLIF("+image+",'') END") || !strings.Contains(sql, script) || !reflect.DeepEqual(args, []any{"Logo"}) {
		t.Errorf("IMAGE:\n%s\n%v", sql, args)
	}
	sql, _ = sqlIn(t, s, "Probe__c", "IMAGE(Text__c, 'Logo', 10, Num__c)", ContextField, TText)
	if !strings.Contains(sql, `||' height="'||coalesce(regexp_replace(trim_scale(round((a2).v,`) || !strings.Contains(sql, `||' width="'||coalesce(regexp_replace(trim_scale(round((a3).v,`) {
		t.Errorf("IMAGE size:\n%s", sql)
	}

	multi := probeSnapshot()
	multi.MultiCurrency = true
	sql, args = sqlIn(t, multi, "Probe__c", "CURRENCYRATE('EUR')", ContextField, TNumber)
	want = `(SELECT ROW(CASE WHEN (a0).e THEN NULL ELSE coalesce((SELECT sc_cr.conversion_rate FROM sc_setup.currency_types sc_cr WHERE sc_cr.tenant_id=$2::text AND sc_cr.iso_code=(a0).v),1::numeric) END,(a0).e)::sc_formula.num` +
		` FROM (SELECT ROW(NULLIF($1::text,''),false)::sc_formula.txt AS a0 OFFSET 0) s)`
	if sql != want || !reflect.DeepEqual(args, []any{"EUR", nil}) {
		t.Errorf("CURRENCYRATE:\n%s\n%v", sql, args)
	}
	sql, args = sqlIn(t, s, "Probe__c", "CURRENCYRATE('EUR')", ContextField, TNumber)
	want = `(SELECT ROW(CASE WHEN (a0).e OR (a1).e THEN NULL ELSE (a1).v END,(a0).e OR (a1).e)::sc_formula.num` +
		` FROM (SELECT ROW(NULLIF($1::text,''),false)::sc_formula.txt AS a0,ROW($2::numeric,false)::sc_formula.num AS a1 OFFSET 0) s)`
	if sql != want || !reflect.DeepEqual(args, []any{"EUR", "1"}) {
		t.Errorf("CURRENCYRATE, single currency:\n%s\n%v", sql, args)
	}
}

// multiProbeTenant is newProbeTenant with a multi-select picklist Multi__c.
func multiProbeTenant(t *testing.T) (pgx.Tx, string, *metadata.Snapshot) {
	t.Helper()
	tx, tenant, _ := newProbeTenant(t)
	var values []metadata.PicklistValue
	for _, v := range []string{"A", "B", "C", "AB"} {
		values = append(values, metadata.PicklistValue{Active: true, Label: v, Value: v})
	}
	in := metadata.FieldInput{Object: probeObject, Name: "Multi__c", Label: "Multi__c", Type: "MultiselectPicklist", Values: values}
	if _, err := metadata.CreateFieldTx(t.Context(), tx, tenant, in); err != nil {
		t.Fatal(err)
	}
	snap, err := metadata.Load(t.Context(), tx, tenant)
	if err != nil {
		t.Fatal(err)
	}
	return tx, tenant, &snap
}

// TestIncludesStoredRows reads INCLUDES from a stored multi-select value.
func TestIncludesStoredRows(t *testing.T) {
	tx, tenant, s := multiProbeTenant(t)
	ctx := t.Context()
	obj, _ := s.Object(probeObject)
	field, _ := s.Field(probeObject, "Multi__c")
	sql, args := sqlIn(t, s, probeObject, "INCLUDES(Multi__c, 'A')", ContextField, TBool)
	for _, tc := range []struct {
		stored any
		want   bool
	}{{"A;B", true}, {"B;A", true}, {"A", true}, {"AB;C", false}, {"AB", false}, {"B", false}, {nil, false}} {
		if _, err := tx.Exec(ctx, "INSERT INTO "+obj.TableSQL()+"(tenant_id,id,name,"+pgx.Identifier{field.Column}.Sanitize()+") VALUES($1,$2,'probe',$3)", tenant, obj.Prefix+"000000000001AAA", tc.stored); err != nil {
			t.Fatal(err)
		}
		var got *bool
		var failed bool
		if err := tx.QueryRow(ctx, "SELECT (x).v,(x).e FROM (SELECT "+sql+" AS x FROM "+obj.TableSQL()+" r OFFSET 0) q", args...).Scan(&got, &failed); err != nil {
			t.Fatal(err)
		}
		if got == nil || *got != tc.want || failed {
			t.Errorf("%v: got %v, error %v", tc.stored, got, failed)
		}
		if _, err := tx.Exec(ctx, "DELETE FROM "+obj.TableSQL()+" WHERE tenant_id=$1", tenant); err != nil {
			t.Fatal(err)
		}
	}
}

// TestIncludesEval evaluates INCLUDES on transient rows, as validation rules do.
func TestIncludesEval(t *testing.T) {
	tx, _, s := multiProbeTenant(t)
	got := evalIn(t, tx, s, ContextField, "INCLUDES(Multi__c, 'A')", TBool,
		map[string]any{"Multi__c": "A;B"}, map[string]any{"Multi__c": "AB;C"}, map[string]any{"Multi__c": nil}, map[string]any{})
	if want := []Result{{Value: true}, {Value: false}, {Value: false}, {Value: false}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v, want %+v", got, want)
	}
	c, p := Compile(s, probeObject, "INCLUDES(PRIORVALUE(Multi__c), 'A')", Options{Type: TBool, Context: ContextValidation})
	if len(p) > 0 {
		t.Fatal(p)
	}
	rows := []WriteRow{
		{New: map[string]any{"Multi__c": "C"}, Old: map[string]any{"Multi__c": "A;B"}},
		{New: map[string]any{"Multi__c": "A"}, Old: map[string]any{"Multi__c": "B"}},
		{New: map[string]any{"Multi__c": "A"}, IsNew: true},
	}
	matrix, err := EvalAll(t.Context(), tx, s, []*Checked{c}, probeObject, Env{}, rows)
	if err != nil {
		t.Fatal(err)
	}
	if want := [][]Result{{{Value: true}}, {{Value: false}}, {{Value: true}}}; !reflect.DeepEqual(matrix, want) {
		t.Fatalf("%+v, want %+v", matrix, want)
	}
}

func TestMarkupEval(t *testing.T) {
	tx, _, s := newProbeTenant(t)
	text := func(src string, value any) Result {
		t.Helper()
		return evalIn(t, tx, s, ContextField, src, TText, map[string]any{"Text__c": value})[0]
	}
	for _, tc := range []struct {
		src   string
		value any
		want  string
	}{
		{"HYPERLINK(Text__c, 'Site')", "https://example.com/?a=1&b=<2>", `<a href="https://example.com/?a=1&amp;b=&lt;2&gt;" target="_blank">Site</a>`},
		{"HYPERLINK('/x', Text__c, '_self')", `Tom's "deal"`, `<a href="/x" target="_self">Tom&#39;s &#34;deal&#34;</a>`},
		{"HYPERLINK(Text__c, 'n')", nil, `<a href="" target="_blank">n</a>`},
		{"HYPERLINK('/x', 'n', Text__c)", nil, `<a href="/x" target="">n</a>`},
		{"HYPERLINK(Text__c, 'n')", "&#106;avascript:x", `<a href="&amp;#106;avascript:x" target="_blank">n</a>`},
		{"HYPERLINK(Text__c, 'n')", "mailto:a@example.com", `<a href="mailto:a@example.com" target="_blank">n</a>`},
		{"IMAGE(Text__c, 'Logo')", "https://example.com/a.png", `<img src="https://example.com/a.png" alt="Logo" border="0"/>`},
		{`IMAGE('/i.png', Text__c, 10, 20.5)`, `A "b"`, `<img src="/i.png" alt="A &#34;b&#34;" height="10" width="20.5" border="0"/>`},
		{"IMAGE('/i.png', 'a', 100.00)", nil, `<img src="/i.png" alt="a" height="100" border="0"/>`},
		{"IMAGE('/i.png', Text__c, NULL, 5)", nil, `<img src="/i.png" alt="" height="" width="5" border="0"/>`},
	} {
		if got := text(tc.src, tc.value); got != (Result{Value: tc.want}) {
			t.Errorf("%s on %q: %+v, want %s", tc.src, tc.value, got, tc.want)
		}
	}
	// Escaping matches html.EscapeString exactly.
	for _, v := range []string{`<a&'">`, `&amp;`, `"'<>&`, "plain é ü"} {
		want := `<a href="` + html.EscapeString(v) + `" target="_blank">` + html.EscapeString(v) + `</a>`
		if got := text("HYPERLINK(Text__c, Text__c)", v); got != (Result{Value: want}) {
			t.Errorf("%q: %+v, want %s", v, got, want)
		}
	}
	// A javascript scheme, once controls and spaces are removed and letters
	// lower-cased, is a runtime error; so is an error in any argument.
	for _, url := range []string{"JaVaScRiPt:alert(1)", "java\tscript:x", " javascript:x", "JAVASCRIPT:x", "\x01java\nscript:x", "javascript :x"} {
		for _, src := range []string{"HYPERLINK(Text__c, 'n')", "HYPERLINK(Text__c, 'n', '_self')", "IMAGE(Text__c, 'a')", "IMAGE(Text__c, 'a', 1, 2)"} {
			if got := text(src, url); got != (Result{Err: true}) {
				t.Errorf("%s on %q: %+v", src, url, got)
			}
		}
	}
	for _, src := range []string{"HYPERLINK(TEXT(1/0), 'n')", "HYPERLINK('/x', TEXT(1/0))", "HYPERLINK('/x', 'n', TEXT(1/0))", "IMAGE('/x', 'a', 1/0)"} {
		if got := text(src, nil); got != (Result{Err: true}) {
			t.Errorf("%s: %+v", src, got)
		}
	}
}

func TestCurrencyRateEval(t *testing.T) {
	tx, tenant, single := newProbeTenant(t)
	ctx := t.Context()
	if err := metadata.EnableMultiCurrencyTx(ctx, tx, tenant); err != nil {
		t.Fatal(err)
	}
	id, err := recordid.New("01L")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO sc_setup.currency_types(id,tenant_id,iso_code,conversion_rate,decimal_places,is_active) VALUES($1,$2,'EUR',0.9,2,true)`, id, tenant); err != nil {
		t.Fatal(err)
	}
	loaded, err := metadata.Load(ctx, tx, tenant)
	if err != nil || !loaded.MultiCurrency {
		t.Fatal(loaded.MultiCurrency, err)
	}
	multi := &loaded
	corporate, _ := multi.Corporate()
	for _, tc := range []struct {
		s     *metadata.Snapshot
		src   string
		value any
		want  Result
	}{
		{multi, "CURRENCYRATE('EUR')", nil, Result{Value: "0.9"}},
		{multi, "CURRENCYRATE(Text__c)", "EUR", Result{Value: "0.9"}},
		{multi, "CURRENCYRATE(Text__c)", corporate.Code, Result{Value: "1"}},
		{multi, "CURRENCYRATE('XYZ')", nil, Result{Value: "1"}},
		{multi, "CURRENCYRATE(Text__c)", nil, Result{Value: "1"}},
		{multi, "CURRENCYRATE(TEXT(1/0))", nil, Result{Err: true}},
		// A single-currency snapshot reads 1 even where a rate is stored.
		{single, "CURRENCYRATE('EUR')", nil, Result{Value: "1"}},
		{single, "CURRENCYRATE(Text__c)", "EUR", Result{Value: "1"}},
		{single, "CURRENCYRATE(TEXT(1/0))", nil, Result{Err: true}},
	} {
		got := evalIn(t, tx, tc.s, ContextField, tc.src, TNumber, map[string]any{"Text__c": tc.value})
		if got[0] != tc.want {
			t.Errorf("%s on %v (multi %v): %+v, want %+v", tc.src, tc.value, tc.s.MultiCurrency, got[0], tc.want)
		}
	}
	// Another tenant's rate is never read.
	other := *multi
	other.Tenant = tenant + "-other"
	if got := evalIn(t, tx, &other, ContextField, "CURRENCYRATE('EUR')", TNumber, map[string]any{}); got[0] != (Result{Value: "1"}) {
		t.Fatalf("read across tenants: %+v", got[0])
	}
}
