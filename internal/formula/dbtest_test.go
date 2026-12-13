package formula

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/metadata"
	"salescompel/internal/migration"
)

const probeObject = "SC_Formula_Probe__c"

type rootResolver struct{ args []any }

func (r *rootResolver) Column(path []metadata.Field, f metadata.Field) (string, error) {
	if len(path) > 0 {
		return "", fmt.Errorf("unexpected relationship path")
	}
	return "r." + pgx.Identifier{f.Column}.Sanitize(), nil
}
func (r *rootResolver) Arg(v any) string {
	r.args = append(r.args, v)
	return fmt.Sprintf("$%d", len(r.args))
}
func (r *rootResolver) Now() string  { return r.Arg(time.Unix(0, 0)) + "::timestamptz" }
func (r *rootResolver) Zone() string { return r.Arg("UTC") + "::text" }

func newProbeTenant(t *testing.T) (*pgxpool.Pool, string, *metadata.Snapshot) {
	t.Helper()
	if testing.Short() {
		t.Skip("database test")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err = migration.Up(ctx, pool); err != nil {
		t.Fatal(err)
	}
	tenant := fmt.Sprintf("formula-%d", time.Now().UnixNano())
	// Keep all tenant DDL and data together so teardown also removes physical columns.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "INSERT INTO tenants(id) VALUES($1)", tenant); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
		t.Fatal(err)
	}
	if _, err = metadata.SeedTenant(ctx, tx, tenant); err != nil {
		t.Fatal(err)
	}
	obj, err := metadata.CreateObjectTx(ctx, tx, tenant, metadata.ObjectInput{Name: probeObject, Label: "Formula Probe", PluralLabel: "Formula Probes"})
	if err != nil {
		t.Fatal(err)
	}
	var values []metadata.PicklistValue
	for _, s := range []string{"A", "B", "C"} {
		values = append(values, metadata.PicklistValue{Active: true, Label: s, Value: s})
	}
	fields := []metadata.FieldInput{
		{Name: "Num__c", Type: "Number", Precision: 18, Scale: 4},
		{Name: "Cur__c", Type: "Currency", Precision: 16, Scale: 2},
		{Name: "Pct__c", Type: "Percent", Precision: 5, Scale: 2},
		{Name: "Text__c", Type: "Text", Length: 255},
		{Name: "Date__c", Type: "Date"},
		{Name: "DateTime__c", Type: "DateTime"},
		{Name: "Check__c", Type: "Checkbox"},
		{Name: "Pick__c", Type: "Picklist", Values: values},
		{Name: "Account__c", Type: "Lookup", ReferenceTo: "Account"},
		{Object: "Account", Name: "Acct_Num__c", Type: "Number", Precision: 18, Scale: 2},
	}
	for _, f := range fields {
		if f.Object == "" {
			f.Object = probeObject
		}
		f.Label = f.Name
		if _, err = metadata.CreateFieldTx(ctx, tx, tenant, f); err != nil {
			t.Fatal(err)
		}
	}
	snap, err := metadata.Load(ctx, tx, tenant)
	if err != nil {
		t.Fatal(err)
	}
	account, _ := snap.Object("Account")
	field, _ := snap.Field("Account", "Acct_Num__c")
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, q := range []string{"DROP TABLE " + obj.TableSQL(), "ALTER TABLE " + account.TableSQL() + " DROP COLUMN " + pgx.Identifier{field.Column}.Sanitize()} {
			if _, err := pool.Exec(context.Background(), q); err != nil {
				t.Error(err)
			}
		}
		if _, err := pool.Exec(context.Background(), "DELETE FROM tenants WHERE id=$1", tenant); err != nil {
			t.Error(err)
		}
	})
	return pool, tenant, &snap
}
