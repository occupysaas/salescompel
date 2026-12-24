package metadata_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	. "salescompel/internal/metadata"
)

// fieldQueryTx counts the queries that read the fields' physical columns.
type fieldQueryTx struct {
	pgx.Tx
	reads int
}

func (tx *fieldQueryTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if strings.Contains(sql, "physical_column") && strings.Contains(sql, "sc_catalog.fields") {
		tx.reads++
	}
	return tx.Tx.Query(ctx, sql, args...)
}

func TestLoadSnapshotReadsFieldsOnce(t *testing.T) {
	ctx := context.Background()
	p := catalogPool(t)
	const tenant = "fieldsonce"
	seed(t, p, tenant)
	// A row whose name no definition carries belongs to no field.
	if _, e := p.Exec(ctx, `UPDATE sc_catalog.fields SET api_name='Ghost' WHERE tenant_id=$1 AND api_name='Website'
 AND object_id=(SELECT id FROM sc_catalog.objects WHERE tenant_id=$1 AND api_name='Account')`, tenant); e != nil {
		t.Fatal(e)
	}
	inner, e := p.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if e != nil {
		t.Fatal(e)
	}
	defer inner.Rollback(ctx)
	tx := &fieldQueryTx{Tx: inner}
	snap, e := LoadSnapshot(ctx, tx, tenant)
	if e != nil {
		t.Fatal(e)
	}
	if tx.reads != 1 {
		t.Errorf("read the fields in %d queries, want 1", tx.reads)
	}
	type stored struct{ id, column string }
	want := map[string]stored{}
	rows, e := inner.Query(ctx, `SELECT o.api_name||'.'||f.api_name,f.id,f.physical_column FROM sc_catalog.fields f
 JOIN sc_catalog.objects o ON o.tenant_id=f.tenant_id AND o.id=f.object_id WHERE f.tenant_id=$1`, tenant)
	if e != nil {
		t.Fatal(e)
	}
	for rows.Next() {
		var name string
		var s stored
		if e = rows.Scan(&name, &s.id, &s.column); e != nil {
			t.Fatal(e)
		}
		want[name] = s
	}
	if e = rows.Err(); e != nil {
		t.Fatal(e)
	}
	matched := 0
	for _, o := range snap.Objects {
		for _, f := range o.Fields {
			name := o.Name + "." + f.Name
			if name == "Account.Website" {
				if f.ID != "" || f.Column != "" {
					t.Errorf("%s took another row's column %q", name, f.Column)
				}
				continue
			}
			if s, ok := want[name]; ok {
				matched++
				if f.ID != s.id || f.Column != s.column {
					t.Errorf("%s: %s %s, want %+v", name, f.ID, f.Column, s)
				}
			}
		}
	}
	if matched < 100 {
		t.Fatalf("compared only %d fields", matched)
	}
}
