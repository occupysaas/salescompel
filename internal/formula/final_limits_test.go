package formula

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

func TestEvalFlatChains(t *testing.T) {
	tx, _, s := newProbeTenant(t)
	for _, tc := range []struct {
		field, op string
		n         int
		typ       Type
		want      string
	}{
		{"Num__c", "+", 200, TNumber, "200"}, {"Text__c", "&", 60, TText, strings.Repeat("x", 60)},
	} {
		src := tc.field + strings.Repeat(tc.op+tc.field, tc.n-1)
		c := checkedFor(t, s, probeObject, src, tc.typ)
		got, err := Eval(t.Context(), tx, s, c, probeObject, Env{}, []map[string]any{{"Num__c": json.Number("1"), "Text__c": "x"}})
		if err != nil || len(got) != 1 || got[0] != (Result{Value: tc.want}) {
			t.Fatal(err, got)
		}
	}
}

func TestCompileNestedParens(t *testing.T) {
	_, p := Compile(probeSnapshot(), "Probe__c", strings.Repeat("(", 70)+"1"+strings.Repeat(")", 70), Options{Type: TNumber})
	if len(p) != 1 || p[0].Code != CodeTooComplex {
		t.Fatal(p)
	}
}

func TestEvalInvalidConfig(t *testing.T) {
	s := probeSnapshot()
	c := checkedFor(t, s, "Probe__c", "TODAY()", TDate)
	for _, zone := range []*time.Location{time.Local, time.FixedZone("", 3600), time.FixedZone("Synthetic", 3600), time.FixedZone("America/New_York", 3600)} {
		r := NewTableResolver(s, "r", time.Time{}, zone, 1)
		if _, err := r.Column(nil, metadata.Field{}); err == nil {
			t.Fatal(zone)
		}
		if _, err := Eval(t.Context(), nil, s, c, "Probe__c", Env{Zone: zone}, []map[string]any{{}}); err == nil {
			t.Fatal(zone)
		}
	}
	for _, name := range []string{"UTC", "America/Los_Angeles", "Asia/Tokyo", "Australia/Sydney", "Etc/GMT+5"} {
		zone, err := time.LoadLocation(name)
		if err != nil {
			t.Fatal(err)
		}
		// A copy has the same rules but its own lookup cache.
		copied := *zone
		for _, z := range []*time.Location{zone, &copied} {
			if _, err := NewTableResolver(s, "r", time.Time{}, z, 1).Column(nil, metadata.Field{Name: "Num__c", Column: "num__c"}); err != nil && strings.Contains(err.Error(), "time zone") {
				t.Fatalf("%s refused: %v", name, err)
			}
		}
	}
	if _, err := Eval(t.Context(), nil, s, nil, "Probe__c", Env{}, []map[string]any{{}}); err == nil {
		t.Fatal("accepted nil formula")
	}
	for _, n := range []json.Number{"1e2", json.Number(strings.Repeat("1", 41))} {
		if _, ok := cellText(TNumber, n); ok {
			t.Fatal(n)
		}
	}
}

func recordsFormulaTx(t *testing.T) pgx.Tx {
	t.Helper()
	url := os.Getenv("TEST_RECORDS_URL")
	if url == "" {
		t.Skip("TEST_RECORDS_URL unset")
	}
	conn, err := pgx.Connect(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	tx, err := conn.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	// CI names the records login per run, so check its privileges, not its name.
	var role string
	var super, bypass bool
	err = tx.QueryRow(t.Context(), "SELECT rolname, rolsuper, rolbypassrls FROM pg_roles WHERE rolname = current_user").Scan(&role, &super, &bypass)
	if err != nil || super || bypass {
		t.Fatal(role, super, bypass, err)
	}
	return tx
}

func TestEvalRecordsRole(t *testing.T) {
	tx := recordsFormulaTx(t)
	s := probeSnapshot()
	c := checkedFor(t, s, "Probe__c", "Num__c+1", TNumber)
	got, err := Eval(t.Context(), tx, s, c, "Probe__c", Env{}, []map[string]any{{"Num__c": json.Number("1.25")}})
	if err != nil || len(got) != 1 || got[0] != (Result{Value: "2.25"}) {
		t.Fatal(got, err)
	}
}

func TestTableSelectRecordsRole(t *testing.T) {
	tx := recordsFormulaTx(t)
	s := &metadata.Snapshot{Objects: metadata.StandardObjects()}
	c := checkedFor(t, s, "Contact", `BLANKVALUE(Account.Name,"empty")`, TText)
	r := NewTableResolver(s, "r", time.Time{}, nil, 1)
	expr, err := c.SQL(r)
	if err != nil {
		t.Fatal(err)
	}
	var value string
	var failed bool
	err = tx.QueryRow(t.Context(), "SELECT (x).v,(x).e FROM (SELECT "+expr+" AS x FROM (VALUES (1)) seed(i) LEFT JOIN contacts AS r ON false"+r.Joins()+" OFFSET 0) q", r.Args()...).Scan(&value, &failed)
	if err != nil || failed || value != "empty" {
		t.Fatal(value, failed, err)
	}
}
