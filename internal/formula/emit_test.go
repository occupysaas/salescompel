package formula

import (
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

func emitTest(t *testing.T, s *metadata.Snapshot, obj, src string, typ Type, blanks Blanks) (string, []any) {
	t.Helper()
	c, p := Compile(s, obj, src, Options{Type: typ, Blanks: blanks})
	if len(p) > 0 {
		t.Fatal(p)
	}
	r := new(rootResolver)
	sql, err := c.SQL(r)
	if err != nil {
		t.Fatal(err)
	}
	return sql, r.args
}
func TestEmitLiterals(t *testing.T) {
	for _, tt := range []struct {
		src, cast string
		typ       Type
		arg       any
	}{{"1.5", "numeric", TNumber, "1.5"}, {"'a'", "text", TText, "a"}, {"TRUE", "boolean", TBool, true}, {"NULL", "date", TDate, nil}} {
		sql, args := emitTest(t, probeSnapshot(), "Probe__c", tt.src, tt.typ, BlankAsBlank)
		if !strings.Contains(sql, "$1::"+tt.cast) || !reflect.DeepEqual(args, []any{tt.arg}) {
			t.Fatal(sql, args)
		}
	}
}
func TestEmitInjection(t *testing.T) {
	for _, v := range []string{"'; DROP TABLE x; --", "$1", "*/"} {
		sql, args := emitTest(t, probeSnapshot(), "Probe__c", `"`+v+`"`, TText, BlankAsBlank)
		if strings.Contains(strings.Replace(sql, "$1::text", "", 1), v) || !reflect.DeepEqual(args, []any{v}) {
			t.Fatal(sql, args)
		}
	}
}
func checkDBValues(t *testing.T, cases []emitCase) {
	t.Helper()
	p, _, s := newProbeTenant(t)
	ctx := t.Context()
	tx, err := p.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	field, _ := s.Field(probeObject, "Num__c")
	pick, _ := s.Field(probeObject, "Pick__c")
	columns := "NULL::numeric AS " + pgx.Identifier{field.Column}.Sanitize() + ", 'A'::text AS " + pgx.Identifier{pick.Column}.Sanitize()
	for _, c := range cases {
		sql, args := emitTest(t, s, probeObject, c.src, c.typ, c.blanks)
		var got *string
		var failed bool
		err = tx.QueryRow(ctx, "SELECT (x).v::text,(x).e FROM (SELECT "+sql+" AS x FROM (SELECT "+columns+") r OFFSET 0) q", args...).Scan(&got, &failed)
		if err != nil {
			t.Fatal(err)
		}
		if failed != c.failed || (got == nil) != (c.want == "NULL") || got != nil && *got != c.want {
			t.Fatalf("%s: got %v (null=%v), error %v", c.src, got, got == nil, failed)
		}
	}
	var one int
	if err = tx.QueryRow(ctx, "SELECT 1").Scan(&one); err != nil || one != 1 {
		t.Fatal(one, err)
	}
}

type emitCase struct {
	src    string
	typ    Type
	blanks Blanks
	want   string
	failed bool
}

func TestEmitDivZero(t *testing.T) {
	checkDBValues(t, []emitCase{
		{"1/0", TNumber, BlankAsBlank, "NULL", true},
		{"1/3 > 0." + strings.Repeat("3", 39), TBool, BlankAsBlank, "true", false},
		{"IF(1/0>0,3,4)", TNumber, BlankAsBlank, "NULL", true},
		{"IF(TRUE,3,1/0)", TNumber, BlankAsBlank, "3", false},
	})
}
func TestEmitBlanks(t *testing.T) {
	checkDBValues(t, []emitCase{
		{"Num__c+1", TNumber, BlankAsZero, "1", false},
		{"Num__c+1", TNumber, BlankAsBlank, "NULL", false},
		{"Num__c!=0", TBool, BlankAsBlank, "false", false},
	})
}
func TestEmitTextNull(t *testing.T) {
	checkDBValues(t, []emitCase{
		{"'' & 'x'", TText, BlankAsBlank, "x", false},
		{"ISBLANK('')", TBool, BlankAsBlank, "true", false},
		{"ISPICKVAL(Pick__c,'A')", TBool, BlankAsBlank, "true", false},
		{"'a' = 'A'", TBool, BlankAsBlank, "false", false},
		{"NULL = ''", TBool, BlankAsBlank, "true", false},
		{"'' != 'x'", TBool, BlankAsBlank, "true", false},
	})
}
func TestEmitLinearGrowth(t *testing.T) {
	src := "Cur__c/Pct__c"
	for range 30 {
		src = "IF(Num__c/Cur__c > 1, Pct__c/Num__c, " + src + ")"
	}
	p, _, s := newProbeTenant(t)
	sql, args := emitTest(t, s, probeObject, src, TNumber, BlankAsBlank)
	t.Logf("source %d bytes, SQL %d bytes", len(src), len(sql))
	if len(sql) > 40*len(src) {
		t.Fatal(len(sql), len(src))
	}
	var cols []string
	for _, name := range []string{"Cur__c", "Pct__c", "Num__c"} {
		f, _ := s.Field(probeObject, name)
		value := "1"
		if name == "Pct__c" {
			value = "100"
		}
		cols = append(cols, value+"::numeric AS "+pgx.Identifier{f.Column}.Sanitize())
	}
	var ok bool
	if err := p.QueryRow(t.Context(), "SELECT (x).v=1 AND NOT (x).e FROM (SELECT "+sql+" AS x FROM (SELECT "+strings.Join(cols, ",")+") r OFFSET 0) q", args...).Scan(&ok); err != nil || !ok {
		t.Fatal(ok, err)
	}
}

func TestEmitLimits(t *testing.T) {
	// A balanced tree fits the source and nesting limits but exceeds the SQL limit.
	src := "1/2"
	var extra string
	for range 9 {
		src = "(" + src + "+" + src + ")"
		if len(src) < 800 {
			extra = src
		}
	}
	src = "(" + src + "+" + extra + ")"
	for _, tc := range []struct {
		src     string
		typ     Type
		message string
	}{{src, TNumber, CodeTooComplex}, {"TEXT(1)", TText, "TEXT"}} {
		c, p := Compile(probeSnapshot(), "Probe__c", tc.src, Options{Type: tc.typ})
		if len(p) > 0 {
			t.Fatal(p)
		}
		if _, err := c.SQL(new(rootResolver)); err == nil || !strings.Contains(err.Error(), tc.message) {
			t.Fatal(err)
		}
	}
}
