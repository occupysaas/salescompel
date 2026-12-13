package formula

import (
	"context"
	"fmt"
	"github.com/jackc/pgx/v5"
	"reflect"
	"strings"
	"testing"
	"time"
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
	got, err := Eval(t.Context(), nil, nil, nil, "", Env{}, nil)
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
		rows[i] = map[string]any{"Num__c": fmt.Sprint(i), "Other": struct{}{}}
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
	names := []string{"Num__c", "Cur__c", "Pct__c", "Text__c", "Check__c", "Date__c", "DateTime__c", "Pick__c"}
	cols := []string{"tenant_id", "id", "name"}
	for _, name := range names {
		f, _ := s.Field(probeObject, name)
		cols = append(cols, pgx.Identifier{f.Column}.Sanitize())
	}
	var rows []map[string]any
	for i := 0; i < 5; i++ {
		vals := []any{fmt.Sprint(i), "1.20", "3.50", fmt.Sprint("text", i), i%2 == 0, "2026-12-13", "2026-12-13T01:00:00-05:00", "A"}
		row := map[string]any{}
		for j, name := range names {
			row[name] = vals[j]
		}
		rows = append(rows, row)
		args := append([]any{tenant, fmt.Sprintf("%s%012dAAA", obj.Prefix, i), "probe"}, vals...)
		_, err := tx.Exec(t.Context(), "INSERT INTO "+obj.TableSQL()+"("+strings.Join(cols, ",")+") VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)", args...)
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, src := range []string{"Num__c", "Cur__c", "Pct__c", "Text__c", "Check__c", "Date__c", "DateTime__c", "ISPICKVAL(Pick__c,'A')", "Account__r.Acct_Num__c", "Num__c + Cur__c", "Num__c - 1", "Num__c * 2", "1 / Num__c", "-Num__c", "Num__c = 0", "Num__c > 2", "Text__c & '!'", "ISBLANK(Text__c)", "IF(Check__c,1,2)", "BLANKVALUE(Account__r.Acct_Num__c,9)"} {
		t.Run(src, func(t *testing.T) {
			c := checkedFor(t, s, probeObject, src, TAny)
			r := NewTableResolver("r", time.Time{}, time.UTC, 2)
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
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatal(got, want, err)
			}
		})
	}
}
