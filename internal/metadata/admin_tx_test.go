package metadata_test

import (
	"errors"
	"reflect"
	. "salescompel/internal/metadata"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/records"
)

func TestTxVariantsRollBack(t *testing.T) {
	p := catalogPool(t)
	ctx := t.Context()
	const tenant = "rollback"
	seed(t, p, tenant)
	stop := errors.New("rollback")
	var o Object
	var f Field
	err := OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error {
		var err error
		o, err = CreateObjectTx(ctx, tx, tenant, ObjectInput{Name: "Temp__c", Label: "Temp", PluralLabel: "Temps"})
		if err != nil {
			return err
		}
		f, err = CreateFieldTx(ctx, tx, tenant, FieldInput{Object: "Account", Name: "Temp__c", Label: "Temp", Type: "Text", Length: 80})
		if err != nil {
			return err
		}
		if _, err = AddPicklistValuesTx(ctx, tx, tenant, "Opportunity", "StageName", []PicklistValue{{Value: "Testing", Label: "Testing", Active: true}}); err != nil {
			return err
		}
		return stop
	})
	if !errors.Is(err, stop) {
		t.Fatal(err)
	}
	var exists bool
	err = p.QueryRow(ctx, `SELECT EXISTS(SELECT FROM information_schema.tables WHERE table_schema='sc_records' AND table_name=$1) OR EXISTS(SELECT FROM information_schema.columns WHERE table_schema='public' AND table_name='accounts' AND column_name=$2)`, o.Table, f.Column).Scan(&exists)
	if err != nil || exists {
		t.Fatalf("DDL present %v: %v", exists, err)
	}
	err = OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error {
		s, e := Load(ctx, tx, tenant)
		if e != nil {
			return e
		}
		if _, e = s.Object("Temp__c"); e == nil {
			t.Fatal("object survived")
		}
		if _, e = s.Field("Account", "Temp__c"); e == nil {
			t.Fatal("field survived")
		}
		stage, e := s.Field("Opportunity", "StageName")
		if e != nil {
			return e
		}
		for _, v := range stage.PicklistValues {
			if v.Value == "Testing" {
				t.Fatal("value survived")
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestUpdateLabelsTx(t *testing.T) {
	p := catalogPool(t)
	ctx := t.Context()
	const tenant = "labels"
	seed(t, p, tenant)
	err := OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error {
		o, e := CreateObjectTx(ctx, tx, tenant, ObjectInput{Name: "Item__c", Label: "Item", PluralLabel: "Items"})
		if e != nil {
			return e
		}
		for _, want := range []bool{true, false} {
			changed, e := UpdateObjectLabelsTx(ctx, tx, tenant, o.Name, "Thing", "Things", "Thing name")
			if e != nil || changed != want {
				t.Fatalf("object changed=%v err=%v", changed, e)
			}
			changed, e = UpdateFieldLabelTx(ctx, tx, tenant, o.Name, "OwnerId", "Assignee")
			if e != nil || changed != want {
				t.Fatalf("field changed=%v err=%v", changed, e)
			}
		}
		s, e := Load(ctx, tx, tenant)
		if e != nil {
			return e
		}
		obj, e := records.Describe(records.Principal{Catalog: &s, Perms: adminPerms(), Role: "admin"}, o.Name)
		if e != nil {
			return e
		}
		labels := map[string]string{}
		for _, f := range obj.Fields {
			labels[f.Name] = f.Label
		}
		if obj.Label != "Thing" || obj.PluralLabel != "Things" || labels["Name"] != "Thing name" || labels["OwnerId"] != "Assignee" || s.Revision != 1 {
			t.Fatal(obj, s.Revision)
		}
		return BumpRevisionTx(ctx, tx, tenant)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAddPicklistValuesTx(t *testing.T) {
	p := catalogPool(t)
	ctx := t.Context()
	const tenant = "picks"
	seed(t, p, tenant)
	err := OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error {
		s, e := Load(ctx, tx, tenant)
		if e != nil {
			return e
		}
		f, e := s.Field("Opportunity", "StageName")
		if e != nil {
			return e
		}
		old := f.PicklistValues
		newValue := PicklistValue{Value: "Testing", Label: "Test stage", Active: true}
		for _, want := range []int{1, 0} {
			added, e := AddPicklistValuesTx(ctx, tx, tenant, "Opportunity", "StageName", []PicklistValue{{Value: old[0].Value, Label: "ignored"}, newValue, newValue})
			if added != want || e != nil {
				t.Fatalf("added %d err %v", added, e)
			}
		}
		s, e = Load(ctx, tx, tenant)
		if e != nil {
			return e
		}
		f, e = s.Field("Opportunity", "StageName")
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(f.PicklistValues, append(old, newValue)) {
			t.Fatal(f.PicklistValues)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPublicCreateValidationBeforeTenantLock(t *testing.T) {
	p := catalogPool(t)
	ctx := t.Context()
	_, objectErr := CreateObject(ctx, p, "missing", ObjectInput{Name: "Test__c", Label: "Test", PluralLabel: "Tests", NameType: "Unknown"})
	_, fieldErr := CreateField(ctx, p, "missing", FieldInput{})
	_, storedErr := CreateStoredField(ctx, p, "missing", "Account", []byte("invalid"))
	for want, err := range map[string]error{"name type must be Text or AutoNumber": objectErr, "invalid field name, label or type": fieldErr, "definition must be a JSON object": storedErr} {
		if err == nil || err.Error() != want {
			t.Errorf("want %q, got %v", want, err)
		}
	}
}

func TestCatalogEditGuards(t *testing.T) {
	p := catalogPool(t)
	ctx := t.Context()
	const tenant = "guards"
	seed(t, p, tenant)
	err := OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error {
		_, obj := UpdateObjectLabelsTx(ctx, tx, tenant, "User", "Person", "People", "")
		_, field := UpdateFieldLabelTx(ctx, tx, tenant, "User", "Username", "Login")
		_, pick := AddPicklistValuesTx(ctx, tx, tenant, "User", "LocaleSidKey", nil)
		for _, e := range []error{obj, field, pick} {
			if e == nil || e.Error() != "setup objects can't be changed" {
				t.Errorf("setup edit returned %v", e)
			}
		}
		changed, e := UpdateObjectLabelsTx(ctx, tx, tenant, "Account", "Other", "Others", " ")
		if changed || e == nil {
			t.Errorf("invalid name label returned changed=%v, error=%v", changed, e)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// RecentlyViewed is a view over sc_ui with no table to alter (review of
// #82): its schema is refused like a setup object's.
func TestRecentlyViewedSchemaFixed(t *testing.T) {
	p := catalogPool(t)
	ctx := t.Context()
	const tenant = "recentfixed"
	seed(t, p, tenant)
	_, created := CreateField(ctx, p, tenant, FieldInput{Object: "RecentlyViewed", Name: "Foo__c", Label: "Foo", Type: "Text", Length: 10})
	var labels, recordType error
	err := OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error {
		_, labels = UpdateObjectLabelsTx(ctx, tx, tenant, "RecentlyViewed", "Recent", "Recents", "")
		_, recordType = AddRecordTypeFieldTx(ctx, tx, tenant, "RecentlyViewed")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, e := range map[string]error{"field": created, "labels": labels, "record type": recordType} {
		if e == nil || e.Error() != "setup objects can't be changed" {
			t.Errorf("%s: %v", name, e)
		}
	}
}

func TestDeleteObjectRemovesItsRecordTypes(t *testing.T) {
	p := catalogPool(t)
	ctx := t.Context()
	const tenant = "rtdelete"
	seed(t, p, tenant)
	count := func(object string) (n int) {
		err := OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT count(*) FROM sc_setup.record_types WHERE tenant_id=$1 AND sobject_type=$2", tenant, object).Scan(&n)
		})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	err := OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error {
		if _, e := CreateObjectTx(ctx, tx, tenant, ObjectInput{Name: "Typed__c", Label: "Typed", PluralLabel: "Typeds"}); e != nil {
			return e
		}
		if _, e := AddRecordTypeFieldTx(ctx, tx, tenant, "Typed__c"); e != nil {
			return e
		}
		for _, id := range []string{"012000000000001AAA", "012000000000002AAA"} {
			if _, e := tx.Exec(ctx, "INSERT INTO sc_setup.record_types(tenant_id,id,sobject_type,developer_name,name,created_by,modified_by) VALUES($1,$2,'Typed__c',$2,$2,'actor','actor')", tenant, id); e != nil {
				return e
			}
		}
		_, e := tx.Exec(ctx, "INSERT INTO sc_setup.record_types(tenant_id,id,sobject_type,developer_name,name,created_by,modified_by) VALUES($1,'012000000000003AAA','Account','Keep','Keep','actor','actor')", tenant)
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	if count("Typed__c") != 2 {
		t.Fatal("seed")
	}
	if err = OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error { return DeleteObjectTx(ctx, tx, tenant, "Typed__c") }); err != nil {
		t.Fatal(err)
	}
	if n := count("Typed__c"); n != 0 {
		t.Fatalf("%d record types left behind", n)
	}
	if n := count("Account"); n != 1 {
		t.Fatalf("another object's record type changed: %d", n)
	}
}
