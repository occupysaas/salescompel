package value

import (
	"encoding/json"
	"math/big"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/formula"
)

func TestValueEncodeRoundTrip(t *testing.T) {
	// The formula engine returns a high-precision decimal. Also exercise an
	// exact rational whose denominator has no terminating decimal expansion.
	conn, err := pgx.Connect(t.Context(), os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(t.Context())
	expr, problems := formula.Compile(nil, "", "1 / 3", formula.Options{Context: formula.ContextFlow, Type: formula.TNumber})
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	results, err := formula.EvalParams(t.Context(), conn, expr, formula.Env{Now: time.Unix(0, 0).UTC(), Zone: time.UTC}, []map[string]any{{}})
	if err != nil || len(results) != 1 || results[0].Err {
		t.Fatal(results, err)
	}
	third := Num(results[0].Value.(string))
	exactThird := Value{Type{Kind: KNumber, Scale: 6}, big.NewRat(1, 3)}
	record := Rec("Account", map[string]any{"Name": "ACME", "Amount": json.Number("9007199254740993.125"), "Detail": []any{int64(9), 0.125}})
	values := []Value{
		Text(""), third, exactThird, {Type{Kind: KCurrency, Scale: 2}, big.NewRat(999, 100)},
		Bool(false), Date("1699-12-31"), Date("2026-12-19"), DateTime(time.Date(2026, 12, 19, 12, 0, 1, 123456789, time.UTC)),
		{Type{Kind: KPicklist}, "Blue"}, {Type{Kind: KMultipicklist}, "Red;Blue"}, record,
		List(third.Type(), []Value{third, Null(third.Type())}), List(record.Type(), nil),
	}
	for _, v := range values {
		for _, want := range []Value{v, Null(v.Type())} {
			raw, err := want.Encode()
			if err != nil {
				t.Fatal(err)
			}
			got, err := Decode(raw)
			if err != nil || got.Type() != want.Type() || got.IsNull() != want.IsNull() {
				t.Fatalf("decode %s: got %v, %v", raw, got, err)
			}
			checkCompare(t, "EqualTo", got, want, true)
		}
	}
}
