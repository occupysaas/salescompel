package soql

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

func restrictionFixture() *Bound {
	id := cField("Id", fieldtype.Id)
	return &Bound{Object: cObj("Account", "001", id), Columns: []BoundColumn{{Key: "Id", Field: id}},
		Where:       &BoundCmp{Left: BoundValue{Field: id}, Op: "=", Right: Param{Value: "where-value", Cast: "text"}},
		RestrictIDs: []string{"ranked-id"},
		RestrictSQL: &Statement{SQL: "SELECT t.record_id FROM membership t WHERE t.tenant_id=$1 AND t.field_id=ANY($2::text[]) AND t.term=$3 OR t.other=$1", Args: []any{"tenant-marker", []string{"field-marker"}, "term-marker"}}}
}
func TestCompileRestrictSQLNumberingAndCopies(t *testing.T) {
	b := restrictionFixture()
	zero, limit := 0, 25
	b.Offset = &zero
	b.Limit = &limit
	variants := []Bound{*b, *b, *b, *b}
	variants[1].Columns = []BoundColumn{{Key: "Id", Field: b.Object.Fields[0]}} // membership/offset count projection
	variants[1].Children = nil
	variants[1].PageIDs = nil
	variants[2].CountOnly = true
	variants[3].PageIDs = []string{"page-id"}
	for _, copy := range variants {
		p, err := Compile(&copy)
		if err != nil {
			t.Fatal(err)
		}
		sql := p.Stmt.SQL
		if strings.Count(sql, "FROM membership") != 1 || !strings.Contains(sql, "r.id IN (SELECT t.record_id") {
			t.Fatal(sql)
		}
		// User WHERE, page membership and RestrictIDs can occupy earlier slots.
		start := -1
		for i, arg := range p.Stmt.Args {
			if arg == "tenant-marker" {
				start = i + 1
				break
			}
		}
		if start < 1 {
			t.Fatal(p.Stmt.Args)
		}
		want := "t.tenant_id=$" + itoa(start) + " AND t.field_id=ANY($" + itoa(start+1) + "::text[]) AND t.term=$" + itoa(start+2) + " OR t.other=$" + itoa(start)
		if !strings.Contains(sql, want) {
			t.Fatal(sql, want)
		}
		if strings.Contains(sql, "marker") || !reflect.DeepEqual(p.Stmt.Args[start:start+2], b.RestrictSQL.Args[1:]) {
			t.Fatal(sql, p.Stmt.Args)
		}
	}
	if b.RestrictSQL.SQL != restrictionFixture().RestrictSQL.SQL {
		t.Fatal("compiler mutated fragment")
	}
}
func TestCompileRestrictSQLDoesNotReachSubqueries(t *testing.T) {
	b := restrictionFixture()
	id := b.Object.Fields[0]
	ref := cField("AccountId", fieldtype.Lookup)
	child := &Bound{Object: cObj("Contact", "003", id, ref), Columns: []BoundColumn{{Key: "AccountId", Field: ref}}}
	b.Where = &BoundIn{Left: BoundValue{Field: id}, Semi: child}
	b.Children = []BoundChild{{Key: "Contacts", Relationship: metadata.ChildRelationship{Field: "AccountId"}, Query: child}}
	p, err := Compile(b)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(p.Stmt.SQL, "FROM membership") != 1 || strings.Contains(p.Stmt.SQL, "s.id IN (SELECT t.record_id") {
		t.Fatal(p.Stmt.SQL)
	}
	cp, err := CompileChild(b.Children[0], []string{"parent"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(cp.SQL, "membership") {
		t.Fatal(cp.SQL)
	}
}

// Capture real RunBound -> executeOffset/offsetTotal and membership/page
// recompiles, rather than only imitating their Bound copies in a unit test.
type restrictionTx struct {
	pgx.Tx
	statements []string
}

func (tx *restrictionTx) Query(_ context.Context, sql string, _ ...any) (pgx.Rows, error) {
	tx.statements = append(tx.statements, sql)
	return &restrictionRows{}, nil
}
func (tx *restrictionTx) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	tx.statements = append(tx.statements, sql)
	return restrictionRow{}
}

type restrictionRows struct{ pgx.Rows }

func (*restrictionRows) Next() bool { return false }
func (*restrictionRows) Close()     {}
func (*restrictionRows) Err() error { return nil }

type restrictionRow struct{}

func (restrictionRow) Scan(dst ...any) error { *dst[0].(*int64) = 0; return nil }
func TestRunBoundRestrictSQLSurvivesRecompiles(t *testing.T) {
	for _, offset := range []bool{false, true} {
		b := restrictionFixture()
		sql := b.RestrictSQL
		b.RestrictSQL = nil
		b.RestrictIDs = nil
		if offset {
			zero := 0
			b.Offset = &zero
		}
		tx := &restrictionTx{}
		if _, err := RunBound(context.Background(), tx, b, Options{RestrictSQL: sql}); err != nil {
			t.Fatal(err)
		}
		if len(tx.statements) != 2 {
			t.Fatal(tx.statements)
		}
		for _, s := range tx.statements {
			if strings.Count(s, "FROM membership") != 1 {
				t.Fatal(s)
			}
		}
	}
}

func TestCompileRestrictSQLMultiDigitParametersAndValidation(t *testing.T) {
	args := make([]any, 12)
	var parts []string
	for i := range args {
		args[i] = i
		parts = append(parts, "$"+itoa(i+1))
	}
	c := &compiler{args: []any{"outer"}}
	sql, err := c.compileRestriction("r", &Statement{SQL: "SELECT id FROM trusted WHERE (" + strings.Join(parts, ",") + ") IS NOT NULL", Args: args})
	if err != nil || !strings.Contains(sql, "$10,$11,$12,$13") {
		t.Fatal(sql, err)
	}
	for _, bad := range []Statement{{SQL: ""}, {SQL: "SELECT $0", Args: []any{1}}, {SQL: "SELECT $2", Args: []any{1}}, {SQL: "SELECT 1", Args: []any{1}}} {
		if _, err := (&compiler{}).compileRestriction("r", &bad); err == nil {
			t.Fatal("accepted invalid fragment", bad)
		}
	}
}
