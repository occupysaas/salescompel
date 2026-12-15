package metadata_test

import (
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/fieldtype"
	. "salescompel/internal/metadata"
)

func TestRollupCreateFieldColumn(t *testing.T) {
	p := catalogPool(t)
	ctx := t.Context()
	const tenant = "rollupcreate"
	seed(t, p, tenant)
	const masterID = "a00000000000001AAA"
	var master Object
	var count Field
	err := OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error {
		var e error
		if master, e = CreateObjectTx(ctx, tx, tenant, ObjectInput{Name: "Master__c", Label: "Master", PluralLabel: "Masters"}); e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, "INSERT INTO "+master.TableSQL()+"(tenant_id,id,name) VALUES($1,$2,'m')", tenant, masterID); e != nil {
			return e
		}
		if _, e = CreateObjectTx(ctx, tx, tenant, ObjectInput{Name: "Detail__c", Label: "Detail", PluralLabel: "Details"}); e != nil {
			return e
		}
		if _, e = CreateFieldTx(ctx, tx, tenant, FieldInput{Object: "Detail__c", Name: "Master__c", Label: "Master", Type: "MasterDetail", ReferenceTo: "Master__c"}); e != nil {
			return e
		}
		count, e = CreateFieldTx(ctx, tx, tenant, FieldInput{Object: "Master__c", Name: "Count__c", Label: "Count", Type: "RollupSummary",
			Summary: &Summary{Detail: "Detail__c", ForeignKey: "Master__c", Operation: "count"}})
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	column := func(table string) string {
		t.Helper()
		var v string
		e := p.QueryRow(ctx, `SELECT format_type(atttypid,atttypmod)||'|'||coalesce(pg_get_expr(adbin,adrelid),'') FROM pg_attribute LEFT JOIN pg_attrdef ON adrelid=attrelid AND adnum=attnum WHERE attrelid=$1::regclass AND attname=$2 AND NOT attisdropped`, table, count.Column).Scan(&v)
		if e != nil {
			t.Fatalf("%s: %v", table, e)
		}
		return v
	}
	if got := column(master.TableSQL()); got != "numeric(18,0)|0" {
		t.Errorf("live column %q", got)
	}
	if got := column(BinTableSQL(master)); got != "numeric(18,0)|" {
		t.Errorf("bin column %q", got)
	}
	var value string
	if e := p.QueryRow(ctx, "SELECT "+pgx.Identifier{count.Column}.Sanitize()+"::text FROM "+master.TableSQL()+" WHERE tenant_id=$1 AND id=$2", tenant, masterID).Scan(&value); e != nil || value != "0" {
		t.Errorf("existing master reads %q: %v", value, e)
	}
	tx, err := p.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	s, err := Load(ctx, tx, tenant)
	if err != nil {
		t.Fatal(err)
	}
	f, err := s.Field("Master__c", "Count__c")
	if err != nil {
		t.Fatal(err)
	}
	if !f.Calculated || !f.Nillable || f.Createable || f.Updateable || f.DefaultValue != nil || f.Options.Kind != fieldtype.Number || f.Precision != 18 || f.Scale != 0 || f.Options.Summary == nil {
		t.Errorf("loaded field %#v", f)
	}
	if !RollupsIndexed(s) || RollupsIndexed(Snapshot{Tenant: s.Tenant, Objects: s.Objects}) {
		t.Fatal("LoadSnapshot did not index the roll-ups, or a hand-built snapshot claims an index")
	}
	over := s.RollupsOver("Detail__c")
	scan := Snapshot{Tenant: s.Tenant, Objects: s.Objects}.RollupsOver("Detail__c")
	if len(over) != 1 || over[0].Master != "Master__c" || over[0].Field.Name != "Count__c" || !reflect.DeepEqual(over, scan) {
		t.Fatalf("roll-ups over Detail__c: indexed %#v, scanned %#v", over, scan)
	}
	if lower := s.RollupsOver("detail__c"); !reflect.DeepEqual(lower, over) {
		t.Fatalf("lower-case lookup %#v", lower)
	}
	if none := s.RollupsOver("Master__c"); none != nil {
		t.Fatalf("roll-ups over Master__c %#v", none)
	}
}
