package records

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

// rollupDB is a committed test tenant for the roll-up tests, built on binDB:
// each step runs in its own transaction, as a request would.
type rollupDB struct{ *binDB }

func newRollupDB(t *testing.T) *rollupDB {
	t.Helper()
	return &rollupDB{newBinDB(t)}
}

// rollupStages are the detail's picklist values.
var rollupStages = []metadata.PicklistValue{{Value: "Open", Label: "Open", Active: true}, {Value: "Won", Label: "Won", Active: true}, {Value: "Lost", Label: "Lost", Active: true}}

// masterDetail creates a custom master object and a custom detail object
// whose Master__c is a master-detail field to it, with one field of each
// kind a roll-up summarizes or filters on, then reloads the catalog.
// Amount__c is Number(18,0), Price__c Currency(16,2), Rate__c
// Percent(5,2), Day__c Date, At__c DateTime, Note__c Text, Stage__c
// Picklist and Flag__c Checkbox.
func (r *rollupDB) masterDetail(master, detail string, extra ...metadata.FieldInput) {
	r.t.Helper()
	fields := []metadata.FieldInput{
		{Object: detail, Name: "Master__c", Label: "Master", Type: "MasterDetail", ReferenceTo: master},
		{Object: detail, Name: "Amount__c", Label: "Amount", Type: "Number", Precision: 18, Scale: 0},
		{Object: detail, Name: "Price__c", Label: "Price", Type: "Currency", Precision: 16, Scale: 2},
		{Object: detail, Name: "Rate__c", Label: "Rate", Type: "Percent", Precision: 5, Scale: 2},
		{Object: detail, Name: "Day__c", Label: "Day", Type: "Date"},
		{Object: detail, Name: "At__c", Label: "At", Type: "DateTime"},
		{Object: detail, Name: "Note__c", Label: "Note", Type: "Text", Length: 40},
		{Object: detail, Name: "Stage__c", Label: "Stage", Type: "Picklist", Values: rollupStages},
		{Object: detail, Name: "Flag__c", Label: "Flag", Type: "Checkbox"},
	}
	r.customObjects([]string{master, detail}, append(fields, extra...))
}

// rollupInput is the request for a roll-up field name on master over
// detail's Master__c.
func rollupInput(master, name, detail, op, field string, filters ...metadata.SummaryFilter) metadata.FieldInput {
	return metadata.FieldInput{Object: master, Name: name, Label: strings.TrimSuffix(name, "__c"), Type: "RollupSummary",
		Summary: &metadata.Summary{Detail: detail, ForeignKey: "Master__c", Operation: op, Field: field, Filters: filters}}
}

// rollups creates roll-up fields and reloads the catalog.
func (r *rollupDB) rollups(inputs ...metadata.FieldInput) {
	r.t.Helper()
	r.customObjects(nil, inputs)
}

// field returns a field of object from the current catalog.
func (r *rollupDB) field(object, name string) metadata.Field {
	r.t.Helper()
	f, err := r.p.Catalog.Field(object, name)
	if err != nil {
		r.t.Fatal(object, name, err)
	}
	return f
}

// fields returns several fields of object.
func (r *rollupDB) fields(object string, names ...string) []metadata.Field {
	r.t.Helper()
	out := make([]metadata.Field, 0, len(names))
	for _, name := range names {
		out = append(out, r.field(object, name))
	}
	return out
}

// detailRow creates a detail row under master with the given values.
func (r *rollupDB) detailRow(detail, master string, data map[string]any) string {
	r.t.Helper()
	if data == nil {
		data = map[string]any{}
	}
	return r.create(detail, with(data, "Name", "d", "Master__c", master))
}

// value reads object.field of id as text, nil for NULL, through the owner pool.
func (r *rollupDB) value(object, field, id string) *string {
	r.t.Helper()
	f := r.field(object, field)
	var v *string
	if err := r.pool.QueryRow(r.ctx, "SELECT "+pgx.Identifier{f.Column}.Sanitize()+"::text FROM "+r.object(object).TableSQL()+
		" WHERE tenant_id=$1 AND id=$2", r.p.Tenant, id).Scan(&v); err != nil {
		r.t.Fatal(object, field, id, err)
	}
	return v
}

// textOf reads object.field of id as text; NULL reads as "NULL".
func (r *rollupDB) textOf(object, field, id string) string {
	r.t.Helper()
	if v := r.value(object, field, id); v != nil {
		return *v
	}
	return "NULL"
}

// calculate locks the master ids and calculates the named roll-ups of
// master in one transaction as p, which commits only when both succeed.
func (r *rollupDB) calculate(p Principal, master string, names []string, ids ...string) error {
	r.t.Helper()
	rollups := r.fields(master, names...)
	return r.attempt(func(db database) error {
		if err := lockRollupMasters(r.ctx, db, p, map[string][]string{master: ids}, nil); err != nil {
			return err
		}
		return calculateRollups(r.ctx, db, p, r.object(master), rollups, ids)
	})
}

// mustCalculate is calculate that fails the test on an error.
func (r *rollupDB) mustCalculate(p Principal, master string, names []string, ids ...string) {
	r.t.Helper()
	if err := r.calculate(p, master, names, ids...); err != nil {
		r.t.Fatal("calculate", master, names, err)
	}
}

// batch runs one RollupBatch in its own committed transaction.
func (r *rollupDB) batch(master, field, after string, limit int) (string, bool) {
	r.t.Helper()
	var last string
	var done bool
	r.do(func(db database) {
		tx := Bind(db.(pgx.Tx), policy.ExecutionContext{Principal: r.p, APIVersion: "65.0", PrivilegeMode: "user", SharingMode: "tenant"}, *r.p.Catalog)
		var err error
		if last, done, err = tx.RollupBatch(r.ctx, master, field, after, limit); err != nil {
			r.t.Fatal("RollupBatch", err)
		}
	})
	return last, done
}
