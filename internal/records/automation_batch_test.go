package records

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

func batchFixture(t *testing.T, b *binDB, p Principal, fn func(context.Context, *Automation) error) {
	t.Helper()
	if err := b.binTx(p, func(tx *Tx) error { ctx, a := tx.Automation(b.ctx); return fn(ctx, a) }); err != nil {
		t.Fatal(err)
	}
}

func accountBatch(names ...string) []BatchRow {
	var rows []BatchRow
	for _, name := range names {
		rows = append(rows, BatchRow{Data: map[string]any{"Name": name}})
	}
	return rows
}

func TestSaveBatchCountsOneStatement(t *testing.T) {
	b := ruleFixture(t)
	batchFixture(t, b, b.p, func(ctx context.Context, a *Automation) error {
		r, e := a.SaveBatch(ctx, ModeUser, "Account", accountBatch("A", "B", "C"))
		if e != nil {
			return e
		}
		var ids []string
		for _, row := range r {
			if row.Err != nil {
				return row.Err
			}
			ids = append(ids, row.ID)
		}
		if len(ids) != 3 || a.unit.dmlStatements != 1 || a.unit.dmlRows != 3 {
			t.Fatal(r, a.unit)
		}
		deleted, e := a.DeleteBatch(ctx, ModeUser, "Account", ids)
		if e != nil {
			return e
		}
		for i, row := range deleted {
			if row.Err != nil || row.ID != ids[i] {
				t.Fatal(row)
			}
		}
		if len(deleted) != 3 || a.unit.dmlStatements != 2 || a.unit.dmlRows != 6 {
			t.Fatal(deleted, a.unit)
		}
		return nil
	})
}

func TestSaveBatchRowFailureKeepsOthers(t *testing.T) {
	b := ruleFixture(t)
	var r []BatchResult
	batchFixture(t, b, b.p, func(ctx context.Context, a *Automation) error {
		var e error
		r, e = a.SaveBatch(ctx, ModeUser, "Account", accountBatch("A", strings.Repeat("x", 300), "C"))
		return e
	})
	if len(r) != 3 || !isAPIError(r[1].Err, 400, "STRING_TOO_LONG") {
		t.Fatal(r)
	}
	for _, i := range []int{0, 2} {
		if r[i].Err != nil || !b.live("Account", r[i].ID) {
			t.Fatal(r[i])
		}
	}
}

func TestQueryGroupCountsOneQuery(t *testing.T) {
	b := ruleFixture(t)
	b.create("Account", map[string]any{"Name": "visible"})
	batchFixture(t, b, b.p, func(ctx context.Context, a *Automation) error {
		texts := []string{"SELECT Id FROM Account WHERE Name='absent'"}
		for range 4 {
			texts = append(texts, "SELECT Id FROM Account LIMIT 1")
		}
		r, e := a.QueryGroup(ctx, ModeUser, texts)
		if e != nil {
			return e
		}
		if len(r) != 5 || r[0].TotalSize != 0 || a.unit.queries != 1 || a.unit.queryRows != 4 {
			t.Fatal(r, a.unit)
		}
		return nil
	})
}

func TestReserveDoesNotCount(t *testing.T) {
	u := &saveContext{queries: 100, dmlStatements: 150, dmlRows: 10000}
	a := Automation{unit: u}
	wantAutomationLimit(t, a.Reserve(1, 0, 0), "Too many SOQL queries: 101")
	wantAutomationLimit(t, a.Reserve(1, 1, 1), "Too many SOQL queries: 101")
	wantAutomationLimit(t, a.Reserve(0, 1, 1), "Too many DML statements: 151")
	wantAutomationLimit(t, a.Reserve(0, 0, 1), "Too many DML rows: 10001")
	if u.queries != 100 || u.dmlStatements != 150 || u.dmlRows != 10000 || u.limit != nil {
		t.Fatal(u)
	}
}

func TestTxAutomationOutsideSave(t *testing.T) {
	b := ruleFixture(t)
	if err := b.binTx(b.p, func(tx *Tx) error {
		ctx, a := tx.Automation(b.ctx)
		_, again := tx.Automation(ctx)
		if a.unit == nil || a.unit != again.unit || a.unit != unit(ctx) {
			t.Fatal("missing shared unit")
		}
		_, err := again.Query(ctx, ModeUser, "SELECT Id FROM Account LIMIT 1")
		if a.unit.queries != 1 {
			t.Fatal(a.unit)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestSystemWithSharingSeesOnlySharedRecords(t *testing.T) {
	b := ruleFixture(t)
	b.create("Account", map[string]any{"Name": "private"})
	p := b.standardUser("005000000000051AAA", map[string]string{"Account": metadata.AccessNone})
	batchFixture(t, b, p, func(ctx context.Context, a *Automation) error {
		id, e := a.Save(ctx, ModeSystemWithSharing, "Account", "", map[string]any{"Name": "own"})
		if e != nil {
			return e
		}
		r, e := a.Query(ctx, ModeSystemWithSharing, "SELECT Id FROM Account")
		if e != nil {
			return e
		}
		if len(r.Records) != 1 || r.Records[0]["Id"] != id {
			t.Fatal(r)
		}
		return nil
	})
}

func TestSystemWithSharingPreservesViewAllData(t *testing.T) {
	b := ruleFixture(t)
	id := b.create("Account", map[string]any{"Name": "private"})
	p := b.standardUser("005000000000051AAA", map[string]string{"Account": metadata.AccessNone})
	p.Perms = policy.Union(policy.PermissionSet{System: policy.SystemPerms{ViewAllData: true}})
	batchFixture(t, b, p, func(ctx context.Context, a *Automation) error {
		r, err := a.Query(ctx, ModeSystemWithSharing, "SELECT Id FROM Account")
		if err != nil {
			return err
		}
		if len(r.Records) != 1 || r.Records[0]["Id"] != id {
			t.Fatal(r)
		}
		return nil
	})
}

func TestEmptyAutomationGroups(t *testing.T) {
	a := Automation{unit: &saveContext{}}
	ctx := context.Background()
	saved, err := a.SaveBatch(ctx, ModeUser, "Account", nil)
	if err != nil || len(saved) != 0 || a.unit.dmlStatements != 0 || a.unit.dmlRows != 0 {
		t.Errorf("empty SaveBatch: %v, %v, unit %v", saved, err, a.unit)
	}
	deleted, err := a.DeleteBatch(ctx, ModeUser, "Account", nil)
	if err != nil || len(deleted) != 0 || a.unit.dmlStatements != 0 || a.unit.dmlRows != 0 {
		t.Errorf("empty DeleteBatch: %v, %v, unit %v", deleted, err, a.unit)
	}
	results, err := a.QueryGroup(ctx, ModeUser, nil)
	if err != nil || len(results) != 0 || a.unit.queries != 0 || a.unit.queryRows != 0 {
		t.Errorf("empty QueryGroup: %v, %v, unit %v", results, err, a.unit)
	}
}

func TestSystemWithSharingWritesFieldWithoutFLS(t *testing.T) {
	b := ruleFixture(t)
	id := b.create("Account", map[string]any{"Name": "own"})
	p := b.p
	p.Perms = policy.Union(policy.PermissionSet{
		Objects: map[string]policy.ObjectAccess{"Account": {Read: true, Edit: true}},
		Fields:  map[string]policy.FieldAccess{"Account.Phone": {Read: true}},
	})
	batchFixture(t, b, p, func(ctx context.Context, a *Automation) error {
		data := map[string]any{"Phone": "555-0123"}
		_, e := a.Save(ctx, ModeUser, "Account", id, data)
		wantCode(t, e, "INVALID_FIELD_FOR_INSERT_UPDATE")
		_, e = a.Save(ctx, ModeSystemWithSharing, "Account", id, data)
		return e
	})
}

func TestSaveBatchLimitBeforeWrite(t *testing.T) {
	b := ruleFixture(t)
	batchFixture(t, b, b.p, func(ctx context.Context, a *Automation) error {
		a.unit.dmlRows = maxDMLRows - 1
		_, err := a.SaveBatch(ctx, ModeUser, "Account", accountBatch("first", "second"))
		wantAutomationLimit(t, err, "Too many DML rows: 10001")
		return nil
	})
	if n := b.count("SELECT count(*) FROM " + b.object("Account").TableSQL() + " WHERE tenant_id=$1 AND name IN ('first','second')"); n != 0 {
		t.Fatal(n)
	}
}

func TestSaveBatchNestedLimit(t *testing.T) {
	b := ruleFixture(t)
	t.Cleanup(resetSlotsForTest)
	RegisterSlot(StageAfterSaveFlows, "Account", func(ctx context.Context, a *Automation, _ SlotRow) error {
		_, err := a.Save(ctx, ModeUser, "Contact", "", map[string]any{"LastName": "nested"})
		return err
	})
	err := b.binTx(b.p, func(tx *Tx) error {
		ctx, a := tx.Automation(b.ctx)
		a.unit.dmlStatements = maxDMLStatements - 1
		_, err := a.SaveBatch(ctx, ModeUser, "Account", accountBatch("outer"))
		return err
	})
	wantAutomationLimit(t, err, "Too many DML statements: 151")
}

func TestTxRetryRebindsAttempt(t *testing.T) {
	b := ruleFixture(t)
	var ids []string
	rejected := errors.New("interview failed")
	err := b.binTx(b.p, func(tx *Tx) error {
		failed, err := tx.Retry(b.ctx, 2, func(ctx context.Context, attempt *Tx, failed map[int]error) error {
			if attempt.db == tx.db || attempt.principal.User != tx.principal.User {
				t.Fatal("incorrect attempt binding")
			}
			id, err := attempt.Create(ctx, "Account", map[string]any{"Name": "attempt"})
			if err != nil {
				return err
			}
			ids = append(ids, id)
			if len(ids) == 1 {
				return &ChunkError{Failures: []MasterFailure{{Rows: []int{0}, Err: rejected}}}
			}
			if failed[0] != rejected {
				t.Fatal(failed)
			}
			return nil
		})
		if err == nil && len(failed) != 1 {
			t.Fatal(failed)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 || b.live("Account", ids[0]) || !b.live("Account", ids[1]) {
		t.Fatal(ids)
	}
}

func runChargedQuery(t *testing.T, ctx context.Context, a *Automation, key string, queries, rows int) {
	t.Helper()
	result, err := a.QueryGroupOnce(ctx, ModeUser, key, []string{"SELECT Id FROM Account LIMIT 1"})
	if err != nil || len(result) != 1 || result[0].TotalSize != 1 || a.unit.queries != queries || a.unit.queryRows != rows {
		t.Fatalf("key %q: result %v, error %v, counts (%d,%d), want (%d,%d)", key, result, err, a.unit.queries, a.unit.queryRows, queries, rows)
	}
}

func TestQueryGroupOnceChargesOnce(t *testing.T) {
	b := ruleFixture(t)
	b.create("Account", map[string]any{"Name": "visible"})
	batchFixture(t, b, b.p, func(ctx context.Context, a *Automation) error {
		runChargedQuery(t, ctx, a, "first", 1, 1)
		runChargedQuery(t, ctx, a, "first", 1, 2)
		runChargedQuery(t, ctx, a, "second", 2, 3)
		return nil
	})
}

func TestQueryGroupOncePerDepth(t *testing.T) {
	b := ruleFixture(t)
	b.create("Account", map[string]any{"Name": "visible"})
	batchFixture(t, b, b.p, func(ctx context.Context, a *Automation) error {
		runChargedQuery(t, ctx, a, "get", 1, 1)
		leave, err := a.unit.enter()
		if err != nil {
			return err
		}
		runChargedQuery(t, ctx, a, "get", 2, 2)
		leave()
		runChargedQuery(t, ctx, a, "get", 2, 3)
		return nil
	})
}

func TestQueryGroupOnceResetsPerChunk(t *testing.T) {
	b := ruleFixture(t)
	b.create("Account", map[string]any{"Name": "visible"})
	for _, tc := range []struct {
		name  string
		begin func(context.Context) context.Context
		count int
	}{
		{"Bulk", BeginBulkUnit, 1}, {"Composite", BeginCompositeUnit, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := b.binTx(b.p, func(tx *Tx) error {
				ctx, a := tx.Automation(tc.begin(b.ctx))
				if a.FlowTx() != tx.db {
					t.Fatal("wrong bound transaction")
				}
				runChargedQuery(t, ctx, a, "get", 1, 1)
				if err := tx.EndChunk(ctx); err != nil {
					return err
				}
				runChargedQuery(t, ctx, a, "get", tc.count, tc.count)
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestQueryGroupOnceResetsPerAttempt(t *testing.T) {
	b := ruleFixture(t)
	b.create("Account", map[string]any{"Name": "visible"})
	err := b.binTx(b.p, func(tx *Tx) error {
		ctx, a := tx.Automation(b.ctx)
		runChargedQuery(t, ctx, a, "get", 1, 1)
		_, err := tx.Retry(ctx, 2, func(ctx context.Context, attempt *Tx, failed map[int]error) error {
			ctx, a := attempt.Automation(ctx)
			runChargedQuery(t, ctx, a, "get", 2, 2)
			if len(failed) == 0 {
				return &ChunkError{Failures: []MasterFailure{{Rows: []int{0}, Err: errors.New("retry")}}}
			}
			return nil
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func saveOnce(t *testing.T, ctx context.Context, a *Automation, key string, names []string, statements, rows int) []BatchResult {
	t.Helper()
	r, err := a.SaveBatchOnce(ctx, ModeUser, key, "Account", accountBatch(names...))
	if err != nil || a.unit.dmlStatements != statements || a.unit.dmlRows != rows {
		t.Fatalf("key %q: error %v, counts (%d,%d), want (%d,%d)", key, err, a.unit.dmlStatements, a.unit.dmlRows, statements, rows)
	}
	return r
}

func TestSaveBatchOnceChargesOnce(t *testing.T) {
	b := ruleFixture(t)
	batchFixture(t, b, b.p, func(ctx context.Context, a *Automation) error {
		saveOnce(t, ctx, a, "create", []string{"A"}, 1, 1)
		saveOnce(t, ctx, a, "create", []string{"B"}, 1, 2)
		return nil
	})
}

func TestSaveBatchOnceKeysSeparate(t *testing.T) {
	b := ruleFixture(t)
	batchFixture(t, b, b.p, func(ctx context.Context, a *Automation) error {
		saveOnce(t, ctx, a, "one", []string{"A"}, 1, 1)
		saveOnce(t, ctx, a, "two", []string{"B"}, 2, 2)
		return nil
	})
}

func TestBatchOnceKeysApartFromQueries(t *testing.T) {
	b := ruleFixture(t)
	b.create("Account", map[string]any{"Name": "visible"})
	batchFixture(t, b, b.p, func(ctx context.Context, a *Automation) error {
		runChargedQuery(t, ctx, a, "same", 1, 1)
		saveOnce(t, ctx, a, "same", []string{"A"}, 1, 1)
		if err := a.ReserveOnce("same", 1, 1, 0); err != nil {
			return err
		}
		return nil
	})
}

func TestDeleteBatchOnceChargesOnce(t *testing.T) {
	b := ruleFixture(t)
	batchFixture(t, b, b.p, func(ctx context.Context, a *Automation) error {
		var ids []string
		for _, r := range saveOnce(t, ctx, a, "create", []string{"A", "B"}, 1, 2) {
			ids = append(ids, r.ID)
		}
		for i, id := range ids {
			r, err := a.DeleteBatchOnce(ctx, ModeUser, "delete", "Account", []string{id})
			if err != nil || len(r) != 1 || r[0].Err != nil || a.unit.dmlStatements != 2 || a.unit.dmlRows != 3+i {
				return fmt.Errorf("delete %d: %v %v counts (%d,%d)", i, r, err, a.unit.dmlStatements, a.unit.dmlRows)
			}
		}
		return nil
	})
}

func TestBatchOnceResetsPerChunk(t *testing.T) {
	b := ruleFixture(t)
	for _, tc := range []struct {
		name  string
		begin func(context.Context) context.Context
		count int
	}{
		{"Bulk", BeginBulkUnit, 1}, {"Composite", BeginCompositeUnit, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := b.binTx(b.p, func(tx *Tx) error {
				ctx, a := tx.Automation(tc.begin(b.ctx))
				saveOnce(t, ctx, a, "create", []string{"A"}, 1, 1)
				if err := tx.EndChunk(ctx); err != nil {
					return err
				}
				saveOnce(t, ctx, a, "create", []string{"B"}, tc.count, tc.count)
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestBatchOncePerDepth(t *testing.T) {
	b := ruleFixture(t)
	batchFixture(t, b, b.p, func(ctx context.Context, a *Automation) error {
		saveOnce(t, ctx, a, "create", []string{"A"}, 1, 1)
		leave, err := a.unit.enter()
		if err != nil {
			return err
		}
		saveOnce(t, ctx, a, "create", []string{"B"}, 2, 2)
		leave()
		saveOnce(t, ctx, a, "create", []string{"C"}, 2, 3)
		return nil
	})
}
