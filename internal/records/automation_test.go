package records

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"reflect"
	"salescompel/internal/policy"
	"testing"
)

func automationWrite(b *binDB, fn SlotFunc) error {
	b.t.Helper()
	b.t.Cleanup(resetSlotsForTest)
	RegisterSlot(StageAfterSaveFlows, "Account", fn)
	return b.attempt(func(db database) error {
		_, err := create(BeginUnit(b.ctx), db, b.p, "Account", map[string]any{"Name": "outer"})
		return err
	})
}

func wantAutomationLimit(t *testing.T, err error, msg string) {
	t.Helper()
	var limit *LimitError
	if !errors.As(err, &limit) || limit.Message != msg {
		t.Fatalf("want %q, got %v", msg, err)
	}
}

func TestAutomationQueryCounts(t *testing.T) {
	b := ruleFixture(t)
	err := automationWrite(b, func(ctx context.Context, a *Automation, row SlotRow) error {
		for range 100 {
			res, err := a.Query(ctx, ModeUser, "SELECT Id FROM Account LIMIT 1")
			if err != nil || len(res.Records) != 1 {
				t.Fatal(res, err)
			}
		}
		if unit(ctx).queryRows != 100 {
			t.Fatal(unit(ctx).queryRows)
		}
		// A slot swallowing the error must still fail the unit.
		_, _ = a.Query(ctx, ModeUser, "SELECT Id FROM Account LIMIT 1")
		return nil
	})
	wantAutomationLimit(t, err, "Too many SOQL queries: 101")
}

func TestAutomationSaveCountsAndNests(t *testing.T) {
	b := ruleFixture(t)
	RegisterSlot(StageAfterSaveFlows, "Contact", func(ctx context.Context, a *Automation, row SlotRow) error {
		if unit(ctx).depth != 1 || a.EnteredAfterSave(row.ID()) != 1 {
			t.Fatal("wrong nested depth or entry count")
		}
		return nil
	})
	err := automationWrite(b, func(ctx context.Context, a *Automation, row SlotRow) error {
		if unit(ctx).dmlStatements != 0 {
			t.Fatal("outer write counted")
		}
		for range 150 {
			if _, err := a.Save(ctx, ModeUser, "Contact", "", map[string]any{"LastName": "nested"}); err != nil {
				t.Fatal(err)
			}
		}
		if unit(ctx).dmlRows != 150 {
			t.Fatal(unit(ctx).dmlRows)
		}
		_, err := a.Save(ctx, ModeUser, "Contact", "", map[string]any{"LastName": "overflow"})
		return err
	})
	wantAutomationLimit(t, err, "Too many DML statements: 151")
}

func TestDepthLimitRollsBackChain(t *testing.T) {
	b := ruleFixture(t)
	var ids []string
	err := automationWrite(b, func(ctx context.Context, a *Automation, row SlotRow) error {
		ids = append(ids, row.ID())
		_, err := a.Save(ctx, ModeUser, "Account", "", map[string]any{"Name": "recursive"})
		return err
	})
	wantAutomationLimit(t, err, "maximum trigger depth exceeded")
	if len(ids) != 17 {
		t.Fatal(len(ids))
	}
	for _, id := range ids {
		if b.live("Account", id) {
			t.Fatal("stored", id)
		}
	}
}

func TestSystemModeRunsRules(t *testing.T) {
	b := ruleFixture(t)
	b.installRule("Contact", "Reject", "ISNEW()", true, false)
	err := automationWrite(b, func(ctx context.Context, a *Automation, row SlotRow) error {
		_, err := a.Save(ctx, ModeSystem, "Contact", "", map[string]any{"LastName": "nested"})
		return err
	})
	if ruleFailure(t, err).Message != "refused" {
		t.Fatal(err)
	}
}

func restrictedAutomation(t *testing.T, mode SaveMode) error {
	b := ruleFixture(t)
	id := b.create("Contact", map[string]any{"LastName": "before"})
	b.p.Perms = policy.Union(policy.PermissionSet{Objects: map[string]policy.ObjectAccess{"Account": {Read: true, Create: true}, "Contact": {Read: true}}, Fields: map[string]policy.FieldAccess{"Account.Name": {Read: true, Edit: true}}})
	if mode == ModeSystem {
		t.Cleanup(ObserveStagesForTest(func(stage Stage, obj string) {
			if obj == "Contact" && stage == StageAccess {
				t.Fatal("nested access stage")
			}
		}))
	}
	return automationWrite(b, func(ctx context.Context, a *Automation, row SlotRow) error {
		saved, err := a.Save(ctx, mode, "Contact", id, map[string]any{"LastName": "after"})
		if err != nil {
			return err
		}
		if saved != id {
			t.Fatal(saved)
		}
		return a.Delete(ctx, mode, "Contact", id)
	})
}
func TestUserModeRefusesNoAccess(t *testing.T) {
	if err := restrictedAutomation(t, ModeUser); !errors.Is(err, errInsufficientAccess) {
		t.Fatal(err)
	}
}
func TestSystemModeSkipsAccess(t *testing.T) {
	if err := restrictedAutomation(t, ModeSystem); err != nil {
		t.Fatal(err)
	}
}

func TestMasterSaveCountsNothing(t *testing.T) {
	r, m := masterFixture(t)
	t.Cleanup(resetSlotsForTest)
	called := false
	RegisterSlot(StageAfterSaveFlows, "Rm__c", func(ctx context.Context, a *Automation, row SlotRow) error {
		u := unit(ctx)
		if u.queries != 0 || u.queryRows != 0 || u.dmlRows != 0 || u.dmlStatements != 0 || u.depth != 1 {
			t.Fatal(u)
		}
		called = true
		return nil
	})
	err := r.masterUnit(func(ctx context.Context, tx *Tx) error {
		_, err := tx.Create(ctx, "Rd__c", detailAmount(m, "1"))
		return err
	})
	if err != nil || !called {
		t.Fatal(called, err)
	}
}
func TestSlotsHaveNoDatabase(t *testing.T) {
	fn := reflect.TypeFor[SlotFunc]()
	for i := range fn.NumIn() {
		p := fn.In(i)
		if p.Implements(reflect.TypeFor[database]()) || p.Implements(reflect.TypeFor[pgx.Tx]()) || p == reflect.TypeFor[*pgxpool.Pool]() {
			t.Fatal(p)
		}
	}
	a := reflect.TypeFor[Automation]()
	for i := range a.NumField() {
		if a.Field(i).IsExported() {
			t.Fatal(a.Field(i).Name)
		}
	}
}

func TestAutomationQueryRowLimit(t *testing.T) {
	b := ruleFixture(t)
	b.create("Account", map[string]any{"Name": "existing"})
	err := automationWrite(b, func(ctx context.Context, a *Automation, _ SlotRow) error {
		u := unit(ctx)
		u.queryRows = maxQueryRows - 1
		_, err := a.Query(ctx, ModeSystem, "SELECT Id FROM Account LIMIT 2")
		return err
	})
	wantAutomationLimit(t, err, "Too many query rows: 50001")
}

func TestAutomationNestedUserQueryUsesCaller(t *testing.T) {
	b := ruleFixture(t)
	b.p.Perms = policy.Union(policy.PermissionSet{Objects: map[string]policy.ObjectAccess{"Account": {Read: true, Create: true}}, Fields: map[string]policy.FieldAccess{"Account.Name": {Read: true, Edit: true}}})
	called := false
	RegisterSlot(StageAfterSaveFlows, "Contact", func(ctx context.Context, a *Automation, row SlotRow) error {
		called = true
		if _, err := a.Query(ctx, ModeUser, "SELECT Id FROM Contact"); err == nil {
			t.Fatal("user query read hidden object")
		}
		result, err := a.Query(ctx, ModeSystem, "SELECT Id FROM Contact")
		if err != nil || len(result.Records) != 1 || result.Records[0]["Id"] != row.ID() {
			t.Fatal(result, err)
		}
		return nil
	})
	err := automationWrite(b, func(ctx context.Context, a *Automation, _ SlotRow) error {
		_, err := a.Save(ctx, ModeSystem, "Contact", "", map[string]any{"LastName": "nested"})
		return err
	})
	if err != nil || !called {
		t.Fatal(called, err)
	}
}
