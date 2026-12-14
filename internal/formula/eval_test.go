package formula

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

type countingTx struct {
	pgx.Tx
	queries int
}

func (tx *countingTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	tx.queries++
	return tx.Tx.Query(ctx, sql, args...)
}
func TestEvalEmpty(t *testing.T) {
	got, err := Eval(t.Context(), nil, probeSnapshot(), &Checked{Object: "Probe__c"}, "Probe__c", Env{}, nil)
	if err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
}
func TestEvalBatch(t *testing.T) {
	tx, _, s := newProbeTenant(t)
	q := &countingTx{Tx: tx}
	c := checkedFor(t, s, probeObject, "Num__c", TNumber)
	rows := make([]map[string]any, 1201)
	for i := range rows {
		rows[i] = map[string]any{"nUm__C": fmt.Sprint(i), "Other": struct{}{}}
	}
	got, err := Eval(t.Context(), q, s, c, probeObject, Env{}, rows)
	if err != nil || len(got) != len(rows) || q.queries != 3 {
		t.Fatal(len(got), q.queries, err)
	}
	for i, r := range got {
		if r != (Result{Value: fmt.Sprint(i)}) {
			t.Fatal(i, r)
		}
	}
	rows[1200]["Date__c"] = true
	q.queries = 0
	_, err = Eval(t.Context(), q, s, c, probeObject, Env{}, rows)
	if err == nil || !strings.Contains(err.Error(), "Date__c") || q.queries != 0 {
		t.Fatal(err, q.queries)
	}
}
func TestEvalInTx(t *testing.T) {
	tx, _, s := newProbeTenant(t)
	c := checkedFor(t, s, probeObject, "1 / Num__c", TNumber)
	got, err := Eval(t.Context(), tx, s, c, probeObject, Env{}, []map[string]any{{"Num__c": "0"}})
	if err != nil || len(got) != 1 || got[0] != (Result{Err: true}) {
		t.Fatal(got, err)
	}
	if _, err = tx.Exec(t.Context(), "SELECT 1"); err != nil {
		t.Fatal(err)
	}
}
func TestEvalMatchesQuery(t *testing.T) {
	tx, tenant, s := newProbeTenant(t)
	obj, _ := s.Object(probeObject)
	names := []string{"Num__c", "Cur__c", "Pct__c", "Text__c", "Check__c", "Date__c", "DateTime__c", "Pick__c", "Account__c"}
	cols := []string{"tenant_id", "id", "name"}
	for _, name := range names {
		f, _ := s.Field(probeObject, name)
		cols = append(cols, pgx.Identifier{f.Column}.Sanitize())
	}
	accountID := "001000000000001AAA"
	num, _ := s.Field("Account", "Acct_Num__c")
	if _, err := tx.Exec(t.Context(), "INSERT INTO accounts(tenant_id,id,name,"+pgx.Identifier{num.Column}.Sanitize()+") VALUES ($1,$2,'parent',42)", tenant, accountID); err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	for i := 0; i < 5; i++ {
		vals := []any{fmt.Sprint(i), "1.20", "3.50", fmt.Sprint("text", i), i%2 == 0, "2026-12-13", "2026-12-13T01:00:00-05:00", "A", nil}
		if i == 0 {
			vals[len(vals)-1] = accountID
		}
		row := map[string]any{}
		for j, name := range names {
			row[name] = vals[j]
		}
		rows = append(rows, row)
		args := append([]any{tenant, fmt.Sprintf("%s%012dAAA", obj.Prefix, i), "probe"}, vals...)
		_, err := tx.Exec(t.Context(), "INSERT INTO "+obj.TableSQL()+"("+strings.Join(cols, ",")+") VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)", args...)
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, src := range []string{"Num__c", "Cur__c", "Pct__c", "Text__c", "Check__c", "Date__c", "DateTime__c", "ISPICKVAL(Pick__c,'A')", "Account__r.Acct_Num__c", "Num__c + Cur__c", "Num__c - 1", "Num__c * 2", "1 / Num__c", "-Num__c", "Num__c = 0", "Num__c > 2", "Text__c & '!'", "ISBLANK(Text__c)", "IF(Check__c,1,2)", "BLANKVALUE(Account__r.Acct_Num__c,9)"} {
		t.Run(src, func(t *testing.T) {
			c := checkedFor(t, s, probeObject, src, TAny)
			r := NewTableResolver(s, "r", time.Time{}, time.UTC, 2)
			expr, err := c.SQL(r)
			if err != nil {
				t.Fatal(err)
			}
			value := "(x).v"
			switch c.Type {
			case TNumber:
				value = "trim_scale((x).v)::text"
			case TDate:
				value = "to_char((x).v,'YYYY-MM-DD')"
			}
			query := "SELECT " + value + ",(x).e FROM (SELECT r.id," + expr + " AS x FROM " + obj.TableSQL() + " r" + r.Joins() + " WHERE r.tenant_id=$1 OFFSET 0) q ORDER BY id"
			data, err := tx.Query(t.Context(), query, append([]any{tenant}, r.Args()...)...)
			if err != nil {
				t.Fatal(err)
			}
			want, err := pgx.CollectRows(data, func(r pgx.CollectableRow) (Result, error) {
				var result Result
				err := r.Scan(&result.Value, &result.Err)
				if dt, ok := result.Value.(time.Time); ok {
					result.Value = dt.UTC()
				}
				return result, err
			})
			if err != nil {
				t.Fatal(err)
			}
			got, err := Eval(t.Context(), tx, s, c, probeObject, Env{}, rows)
			if src == "Account__r.Acct_Num__c" && want[0] != (Result{Value: "42"}) {
				t.Fatal(want)
			}
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatal(got, want, err)
			}
		})
	}
}

func TestEvalRejectsInvalidCells(t *testing.T) {
	tx, _, s := newProbeTenant(t)
	q := &countingTx{Tx: tx}
	c := checkedFor(t, s, probeObject, "Num__c", TNumber)
	for _, tc := range []struct{ field, value string }{
		{"Num__c", "abc"}, {"Cur__c", "NaN"}, {"Pct__c", "Infinity"}, {"num__c", " 1e3 "},
		{"Num__c", strings.Repeat("9", 131073)}, {"Cur__c", strings.Repeat("0", 41)},
		{"Pct__c", "." + strings.Repeat("9", 41)}, {"Text__c", "a\x00b"}, {"Text__c", "\xff"},
		{"Date__c", "2026-02-30"}, {"Date__c", "today"}, {"Date__c", "epoch"}, {"Date__c", "infinity"},
		{"DateTime__c", "today"}, {"DateTime__c", "2026-02-30T00:00:00Z"},
	} {
		_, err := Eval(t.Context(), q, s, c, probeObject, Env{}, []map[string]any{{tc.field: tc.value}})
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.field)) || q.queries != 0 {
			t.Fatalf("%s: queries=%d err=%v", tc.field, q.queries, err)
		}
		if _, err := tx.Exec(t.Context(), "SELECT 1"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestEvalObjectMismatch(t *testing.T) {
	tx, _, s := newProbeTenant(t)
	q := &countingTx{Tx: tx}
	c := checkedFor(t, s, strings.ToLower(probeObject), "1", TNumber)
	if c.Object != probeObject {
		t.Fatal(c.Object)
	}
	rows := []map[string]any{{}}
	if _, err := Eval(t.Context(), q, s, c, "Contact", Env{}, rows); err == nil || q.queries != 0 {
		t.Fatal(err, q.queries)
	}
	if _, err := Eval(t.Context(), q, s, c, strings.ToLower(probeObject), Env{}, rows); err != nil {
		t.Fatal(err)
	}
}

func TestBatchSourceParameterCount(t *testing.T) {
	fields := make([]metadata.Field, 150)
	for i := range fields {
		fields[i].Column = fmt.Sprintf("field_%d", i)
	}
	for _, size := range []int{1, 500} {
		source, args := batchSource(nil, "tenant", fields, make([]map[string]*string, size), make([]bool, size))
		if len(args) != 153 || strings.Count(source, "$") != 153 {
			t.Fatalf("%d rows: %d parameters in %s", size, len(args), source)
		}
	}
}
