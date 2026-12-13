package formula

import (
	"errors"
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
	checkDBDateValues(t, cases, "2000-01-01", "2000-01-01 UTC")
}

func checkDBDateValues(t *testing.T, cases []emitCase, date, dateTime any) {
	t.Helper()
	tx, tenant, s := newProbeTenant(t)
	ctx := t.Context()
	obj, _ := s.Object(probeObject)
	var cols []string
	for _, name := range []string{"Pick__c", "Date__c", "DateTime__c", "Text__c"} {
		f, _ := s.Field(probeObject, name)
		cols = append(cols, pgx.Identifier{f.Column}.Sanitize())
	}
	for _, txt := range []any{nil, ""} {
		_, err := tx.Exec(ctx, "INSERT INTO "+obj.TableSQL()+"(tenant_id,id,name,"+strings.Join(cols, ",")+") VALUES($1,$2,'probe','A',$4,$5,$3)", tenant, obj.Prefix+"000000000001AAA", txt, date, dateTime)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cases {
			sql, args := emitTest(t, s, probeObject, c.src, c.typ, c.blanks)
			var got *string
			var failed bool
			err = tx.QueryRow(ctx, "SELECT (x).v::text,(x).e FROM (SELECT "+sql+" AS x FROM "+obj.TableSQL()+" r OFFSET 0) q", args...).Scan(&got, &failed)
			if err != nil {
				t.Fatal(err)
			}
			if failed != c.failed || (got == nil) != (c.want == "NULL") || got != nil && *got != c.want {
				t.Fatalf("%s: got %v (null=%v), error %v", c.src, got, got == nil, failed)
			}
		}
		if _, err = tx.Exec(ctx, "DELETE FROM "+obj.TableSQL()+" WHERE tenant_id=$1", tenant); err != nil {
			t.Fatal(err)
		}
		var one int
		if err = tx.QueryRow(ctx, "SELECT 1").Scan(&one); err != nil || one != 1 {
			t.Fatal(one, err)
		}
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
		{"Num__c=0", TBool, BlankAsBlank, "false", false},
		{"Num__c > -1", TBool, BlankAsBlank, "false", false},
		{"Text__c = ''", TBool, BlankAsBlank, "true", false},
		{"Text__c & 'x'", TText, BlankAsBlank, "x", false},
		{"Text__c != 'x'", TBool, BlankAsBlank, "true", false},
		{"ISBLANK(Text__c)", TBool, BlankAsBlank, "true", false},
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
		_, err := c.SQL(new(rootResolver))
		if tc.message == CodeTooComplex {
			var problem *Problem
			if !errors.As(err, &problem) || problem.Code != CodeTooComplex {
				t.Fatalf("expected typed complexity error, got %T: %v", err, err)
			}
		}
		if err == nil || !strings.Contains(err.Error(), tc.message) {
			t.Fatal(err)
		}
	}
}

func TestEmitArithmeticBounds(t *testing.T) {
	t.Run("populated dates", func(t *testing.T) {
		checkDBValues(t, []emitCase{
			{"(9*10^999)+(10^999)", TNumber, BlankAsBlank, "NULL", true},
			{"(-9*10^999)-(10^999)", TNumber, BlankAsBlank, "NULL", true},
			{"10^999 * 10", TNumber, BlankAsBlank, "NULL", true},
			{"10^999 / 0.1", TNumber, BlankAsBlank, "NULL", true},
			{"1/(10^-200000)", TNumber, BlankAsBlank, "NULL", true},
			{"10^-1000 > 0", TBool, BlankAsBlank, "true", false},
			{"Date__c - 109572", TDate, BlankAsBlank, "1700-01-01", false},
			{"Date__c - 109573", TDate, BlankAsBlank, "NULL", true},
			{"DateTime__c - 109573", TDateTime, BlankAsBlank, "NULL", true},
			{"DateTime__c + 0.5 > DateTime__c", TBool, BlankAsBlank, "true", false},
			{"10^200000", TNumber, BlankAsBlank, "NULL", true},
			{"10^-200000", TNumber, BlankAsBlank, "0", false},
			{"10^999 * 10^999", TNumber, BlankAsBlank, "NULL", true},
			{"4^0.5", TNumber, BlankAsBlank, "NULL", true},
			{"2^(1/2)", TNumber, BlankAsBlank, "NULL", true},
			{"(-8)^(1/3)", TNumber, BlankAsBlank, "NULL", true},
			{"0^-1", TNumber, BlankAsBlank, "NULL", true},
			{"10^20 = 100000000000000000000", TBool, BlankAsBlank, "true", false},
			{"Date__c + 3000000000", TDate, BlankAsBlank, "NULL", true},
			{"Date__c - 3000000000", TDate, BlankAsBlank, "NULL", true},
			{"DateTime__c + 1000000000000", TDateTime, BlankAsBlank, "NULL", true},
		})
	})
	t.Run("blank fields", func(t *testing.T) {
		checkDBDateValues(t, []emitCase{
			{"Date__c + 840422", TDate, BlankAsBlank, "NULL", false},
			{"DateTime__c - 840422.1", TDateTime, BlankAsBlank, "NULL", true},
			{"Date__c + 1", TDate, BlankAsBlank, "NULL", false},
			{"Date__c + 3000000000", TDate, BlankAsBlank, "NULL", true},
			{"Date__c - 3000000000", TDate, BlankAsBlank, "NULL", true},
			{"DateTime__c - 0.5", TDateTime, BlankAsBlank, "NULL", false},
			{"DateTime__c + 1000000000000", TDateTime, BlankAsBlank, "NULL", true},
			{"Num__c + Cur__c", TNumber, BlankAsBlank, "NULL", false},
			{"Num__c + Cur__c", TNumber, BlankAsZero, "0", false},
			{"Num__c / Cur__c", TNumber, BlankAsBlank, "NULL", false},
			{"Num__c / Cur__c", TNumber, BlankAsZero, "NULL", true},
		}, nil, nil)
	})
}

func TestEmitPowerScale(t *testing.T) {
	t.Run("integer powers", func(t *testing.T) {
		checkDBValues(t, []emitCase{
			{"2^3", TNumber, BlankAsBlank, "8", false},
			{"10^20", TNumber, BlankAsBlank, "100000000000000000000", false},
		})
	})
	tx, _, s := newProbeTenant(t)
	for _, tc := range []struct {
		src, prefix string
		maxLength   int
	}{
		{"1.1^50", "117.3908528796953165066664959903583199389821", 45},
		{strings.Repeat("(1.1^50)*", 17) + "(1.1^50)", "17923245042372923208852974977513205539.", 235},
	} {
		sql, args := emitTest(t, s, probeObject, tc.src, TNumber, BlankAsBlank)
		var value string
		var failed bool
		if err := tx.QueryRow(t.Context(), "SELECT (x).v::text,(x).e FROM (SELECT "+sql+" AS x OFFSET 0) q", args...).Scan(&value, &failed); err != nil {
			t.Fatal(err)
		}
		if failed || len(value) > tc.maxLength || !strings.HasPrefix(value, tc.prefix) {
			t.Fatalf("%s: value length %d, error %v, value %.45s", tc.src, len(value), failed, value)
		}
	}
}
