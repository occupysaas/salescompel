package metadata_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	. "salescompel/internal/metadata"
)

// The catalog checks a default formula through CheckDefaultFormula on create
// and update, fails closed without it, and takes a default only on a custom
// field that can be created.
func TestDefaultFormulaCatalogTx(t *testing.T) {
	p := catalogPool(t)
	ctx := t.Context()
	const tenant = "defaultformula"
	seed(t, p, tenant)
	old := CheckDefaultFormula
	t.Cleanup(func() { CheckDefaultFormula = old })
	var checked []string
	stub := func(_ Snapshot, _ string, f Field) error {
		checked = append(checked, *f.DefaultValueFormula)
		if strings.Contains(*f.DefaultValueFormula, "BAD") {
			return errors.New("bad default")
		}
		return nil
	}
	CheckDefaultFormula = stub
	run := func(fn func(tx pgx.Tx) error) error { return OwnerTx(ctx, p, tenant, fn) }
	create := func(in FieldInput) error {
		return run(func(tx pgx.Tx) error { _, e := CreateFieldTx(ctx, tx, tenant, in); return e })
	}
	update := func(object, name string, source *string) (bool, error) {
		var changed bool
		err := run(func(tx pgx.Tx) error {
			var e error
			changed, e = UpdateFieldDefaultFormulaTx(ctx, tx, tenant, object, name, source)
			return e
		})
		return changed, err
	}
	load := func(object, name string) (Field, error) {
		t.Helper()
		tx, err := p.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		s, err := Load(ctx, tx, tenant)
		if err != nil {
			t.Fatal(err)
		}
		return s.Field(object, name)
	}
	refused := func(name string, err error, want string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want %q, got %v", name, want, err)
		}
	}
	text := func(name string, def *string) FieldInput {
		return FieldInput{Object: "Account", Name: name, Label: name, Type: "Text", Length: 80, DefaultFormula: def}
	}

	// Create: the hook refuses, and the field is not created.
	refused("create BAD", create(text("Bad__c", ptr(`"BAD"`))), "bad default")
	if _, err := load("Account", "Bad__c"); err == nil {
		t.Fatal("refused field created")
	}
	if len(checked) != 1 {
		t.Fatalf("hook calls %v", checked)
	}
	// Without the engine linked in, a default fails closed; a field without
	// one is still created.
	CheckDefaultFormula = nil
	refused("create unlinked", create(text("Unchecked__c", ptr(`"x"`))), "not linked")
	if err := create(text("Plain__c", nil)); err != nil {
		t.Fatal(err)
	}
	_, err := update("Account", "Plain__c", ptr(`"x"`))
	refused("update unlinked", err, "not linked")
	CheckDefaultFormula = stub

	// Update: set, same again, drop.
	if changed, err := update("Account", "Plain__c", ptr(`"hello"`)); err != nil || !changed {
		t.Fatalf("set: %v %v", changed, err)
	}
	f, err := load("Account", "Plain__c")
	if err != nil || f.DefaultValueFormula == nil || *f.DefaultValueFormula != `"hello"` || !f.DefaultedOnCreate {
		t.Fatalf("set: %v %#v", err, f)
	}
	if changed, err := update("Account", "Plain__c", ptr(`"hello"`)); err != nil || changed {
		t.Fatalf("same: %v %v", changed, err)
	}
	if changed, err := update("Account", "Plain__c", nil); err != nil || !changed {
		t.Fatalf("drop: %v %v", changed, err)
	}
	if f, err = load("Account", "Plain__c"); err != nil || f.DefaultValueFormula != nil || f.DefaultedOnCreate {
		t.Fatalf("drop: %v %#v", err, f)
	}
	_, err = update("Account", "Plain__c", ptr("   "))
	refused("blank", err, "default formula is empty")
	_, err = update("Account", "Plain__c", ptr(`"BAD"`))
	refused("BAD", err, "bad default")

	// Only a custom field that can be created takes a default.
	_, err = update("Account", "Phone", ptr(`"1"`))
	refused("standard field", err, "only to custom fields that can be created")
	if err := create(text("Locked__c", nil)); err != nil {
		t.Fatal(err)
	}
	tag, err := p.Exec(ctx, `UPDATE sc_catalog.fields SET definition=jsonb_set(definition,'{field,createable}','false') WHERE tenant_id=$1 AND api_name='Locked__c' AND object_id=(SELECT id FROM sc_catalog.objects WHERE tenant_id=$1 AND api_name='Account')`, tenant)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatal(tag, err)
	}
	if f, err = load("Account", "Locked__c"); err != nil || f.Createable {
		t.Fatalf("locked: %v %#v", err, f)
	}
	_, err = update("Account", "Locked__c", ptr(`"x"`))
	refused("non-createable field", err, "only to custom fields that can be created")

	// A setup object's schema is fixed.
	_, err = update("User", "Username", ptr(`"x"`))
	refused("setup object", err, "setup objects can't be changed")

	// A roll-up is calculated: it has no default of its own.
	err = run(func(tx pgx.Tx) error {
		var e error
		if _, e = CreateObjectTx(ctx, tx, tenant, ObjectInput{Name: "Master__c", Label: "Master", PluralLabel: "Masters"}); e != nil {
			return e
		}
		if _, e = CreateObjectTx(ctx, tx, tenant, ObjectInput{Name: "Detail__c", Label: "Detail", PluralLabel: "Details"}); e != nil {
			return e
		}
		if _, e = CreateFieldTx(ctx, tx, tenant, FieldInput{Object: "Detail__c", Name: "Master__c", Label: "Master", Type: "MasterDetail", ReferenceTo: "Master__c"}); e != nil {
			return e
		}
		_, e = CreateFieldTx(ctx, tx, tenant, FieldInput{Object: "Master__c", Name: "Count__c", Label: "Count", Type: "RollupSummary",
			Summary: &Summary{Detail: "Detail__c", ForeignKey: "Master__c", Operation: "count"}})
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = update("Master__c", "Count__c", ptr("1"))
	refused("roll-up", err, "does not apply")
}
