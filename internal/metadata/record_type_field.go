package metadata

import (
	"context"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/fieldtype"
)

func recordTypeObject() Object {
	name := setupField("Name", "Record Type Label", "name", fieldtype.Text, 80, false, false)
	name.NameField = true
	return Object{Name: "RecordType", Label: "Record Type", PluralLabel: "Record Types", Table: "record_types", Prefix: "012", Fields: []Field{
		{Name: "Id", Column: "id", Options: Options{Kind: fieldtype.Id}}, name,
		setupField("DeveloperName", "Developer Name", "developer_name", fieldtype.Text, 80, false, false),
		setupField("Description", "Description", "description", fieldtype.Text, 255, true, false),
		setupField("SobjectType", "SObject Type Name", "sobject_type", fieldtype.Text, 255, false, false),
		setupField("IsActive", "Active", "is_active", fieldtype.Checkbox, 0, false, false),
		setupField("BusinessProcessId", "Business Process ID", "business_process_id", fieldtype.Id, 18, true, false),
		setupField("NamespacePrefix", "Namespace Prefix", "namespace_prefix", fieldtype.Text, 15, true, false),
		setupLookup("CreatedById", "Created By ID", "created_by", "User", "CreatedBy", "", "Restrict", false, false, false),
		setupField("CreatedDate", "Created Date", "created_at", fieldtype.DateTime, 0, false, false),
		setupLookup("LastModifiedById", "Last Modified By ID", "modified_by", "User", "LastModifiedBy", "", "Restrict", false, false, false),
		setupField("LastModifiedDate", "Last Modified Date", "modified_at", fieldtype.DateTime, 0, false, false),
		setupField("SystemModstamp", "System Modstamp", "modified_at", fieldtype.DateTime, 0, false, false),
	}}
}

// AddRecordTypeFieldTx runs inside the caller's serialized catalog transaction.
// The nullable column deliberately survives deletion of the last type.
func AddRecordTypeFieldTx(ctx context.Context, tx pgx.Tx, tenant, object string) (bool, error) {
	s, e := Load(ctx, tx, tenant)
	if e != nil {
		return false, e
	}
	o, e := s.Object(object)
	if e != nil {
		return false, e
	}
	if IsSetupObject(o.Name) {
		return false, errSetupSchema
	}
	if _, e = s.Field(object, "RecordTypeId"); e == nil {
		return false, nil
	}
	id := randomID()
	f := setupLookup("RecordTypeId", "Record Type ID", "f_"+id, "RecordType", "RecordType", "", "Restrict", true, true, true)
	f.ID = id
	col := pgx.Identifier{f.Column}.Sanitize()
	fk := ", ADD CONSTRAINT " + pgx.Identifier{"fk_" + id}.Sanitize() + " FOREIGN KEY(tenant_id," + col + ") REFERENCES sc_setup.record_types(tenant_id,id) ON DELETE RESTRICT"
	if e = AlterRecordColumn(ctx, tx, o, ColumnOp{Kind: "add", Column: f.Column, Type: "varchar(18)", Constraint: fk}); e != nil {
		return false, e
	}
	if _, e = tx.Exec(ctx, "CREATE INDEX "+pgx.Identifier{"ix_" + id}.Sanitize()+" ON "+o.TableSQL()+"(tenant_id,"+col+")"); e != nil {
		return false, e
	}
	if e = insertField(ctx, tx, tenant, o.ID, f, len(o.Fields)); e != nil {
		return false, e
	}
	return true, nil
}
