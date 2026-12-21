package metadata

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/fieldtype"
	"salescompel/internal/listviewseed"
	"salescompel/internal/searchindex"
)

var ownerTxHook func()

// OwnerTx serializes catalog edits and locks the tenant revision before applying them.
func OwnerTx(ctx context.Context, p *pgxpool.Pool, tenant string, fn func(pgx.Tx) error) error {
	if ownerTxHook != nil {
		ownerTxHook()
	}
	return ownerTx(ctx, p, tenant, func(tx pgx.Tx) error {
		if err := lockRevision(ctx, tx, tenant); err != nil {
			return err
		}
		return fn(tx)
	})
}

// BumpRevisionTx publishes all catalog changes made in the apply transaction.
func BumpRevisionTx(ctx context.Context, tx pgx.Tx, tenant string) error {
	_, e := tx.Exec(ctx, "UPDATE sc_catalog.revisions SET revision=revision+1 WHERE tenant_id=$1", tenant)
	return e
}

func prepareObjectName(in ObjectInput) (Field, string, error) {
	if !ValidAPIName(in.Name) || !validLabel(in.Label) || !validLabel(in.PluralLabel) {
		return Field{}, "", errors.New("invalid object name or label")
	}
	name := Field{Name: "Name", Label: "Name", Column: "name", Length: 80, Createable: true, Updateable: true, NameField: true, Options: Options{Kind: fieldtype.Text}}
	nameColumn := "name varchar(80) NOT NULL CHECK(length(trim(name))>0)"
	switch in.NameType {
	case "", "Text":
		if in.DisplayFormat != "" || in.StartingNumber != 0 {
			return Field{}, "", errors.New("display format applies only to an AutoNumber name")
		}
	case "AutoNumber":
		if !fieldtype.ValidAutoNumberFormat(in.DisplayFormat) || in.StartingNumber < 0 {
			return Field{}, "", errors.New("invalid auto-number display format or starting number")
		}
		name = Field{ID: randomID(), Name: "Name", Label: "Name", Column: "name", NameField: true, Options: Options{Kind: fieldtype.AutoNumber, DisplayFormat: in.DisplayFormat, StartingNumber: in.StartingNumber}}
		nameColumn = "name varchar(30)"
	default:
		return Field{}, "", errors.New("name type must be Text or AutoNumber")
	}
	return Complete(name), nameColumn, nil
}

func CreateObjectTx(ctx context.Context, tx pgx.Tx, tenant string, in ObjectInput) (Object, error) {
	name, column, err := prepareObjectName(in)
	if err != nil {
		return Object{}, err
	}
	return createObjectTx(ctx, tx, tenant, in, name, column)
}
func createObjectTx(ctx context.Context, tx pgx.Tx, tenant string, in ObjectInput, name Field, nameColumn string) (Object, error) {
	var o Object
	const alphabet = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	rows, e := tx.Query(ctx, "SELECT prefix FROM sc_catalog.objects WHERE tenant_id=$1", tenant)
	if e != nil {
		return o, e
	}
	defer rows.Close() // a Scan error returns early; Close is idempotent
	used := map[string]bool{}
	for rows.Next() {
		var p string
		if e = rows.Scan(&p); e != nil {
			return o, e
		}
		used[p] = true
	}
	rows.Close() // before the next query on tx
	if e = rows.Err(); e != nil {
		return o, e
	}
	prefix := ""
	for n := 0; n < 3844 && prefix == ""; n++ {
		if p := "a" + string(alphabet[n/62]) + string(alphabet[n%62]); !used[p] {
			prefix = p
		}
	}
	if prefix == "" {
		return o, errors.New("custom object prefixes exhausted")
	}
	id := randomID()
	o = Object{ID: id, Tenant: tenant, Name: in.Name, Label: in.Label, PluralLabel: in.PluralLabel, Schema: "sc_records", Table: "o_" + id, Prefix: prefix, Createable: true, Updateable: true, Deletable: true, Queryable: true, Searchable: true, Fields: initialFields(name)}
	if e := CreateRecordTable(ctx, tx, o, nameColumn+","+ownerColumnSQL); e != nil {
		return o, e
	}
	if _, e := tx.Exec(ctx, "CREATE INDEX ON "+o.TableSQL()+"(tenant_id,owner_id)"); e != nil {
		return o, e
	}
	if _, e := tx.Exec(ctx, `INSERT INTO sc_catalog.objects(id,tenant_id,api_name,label,plural_label,standard,physical_schema,physical_table,prefix,searchable) VALUES($1,$2,$3,$4,$5,false,$6,$7,$8,true)`, id, tenant, in.Name, in.Label, in.PluralLabel, o.Schema, o.Table, o.Prefix); e != nil {
		return o, e
	}
	for i, f := range o.Fields {
		if f.ID == "" {
			f.ID = randomID()
			o.Fields[i].ID = f.ID
		}
		if e := insertField(ctx, tx, tenant, id, f, i); e != nil {
			return o, e
		}
	}
	if name.Options.Kind == fieldtype.AutoNumber {
		if e := startCounter(ctx, tx, tenant, o, name); e != nil {
			return o, e
		}
	}
	recordObjectFlags(&o)
	// New custom objects use the generated layout: Name, Id, OwnerId.
	if e := listviewseed.Ensure(ctx, tx, tenant, o.ID, o.Name, o.PluralLabel, true, []string{"Name", "Id", "OwnerId"}); e != nil {
		return o, e
	}
	return o, nil
}

func validateFieldInput(in FieldInput) error {
	if _, err := fieldtype.ParseKind(in.Type); err != nil || !ValidAPIName(in.Name) || !validLabel(in.Label) {
		return errors.New("invalid field name, label or type")
	}
	return nil
}

func CreateFieldTx(ctx context.Context, tx pgx.Tx, tenant string, in FieldInput) (Field, error) {
	if err := validateFieldInput(in); err != nil {
		return Field{}, err
	}
	return createFieldTx(ctx, tx, tenant, in)
}
func createFieldTx(ctx context.Context, tx pgx.Tx, tenant string, in FieldInput) (Field, error) {
	var f Field
	snapshot, e := Load(ctx, tx, tenant)
	if e != nil {
		return f, e
	}
	o, e := snapshot.Object(in.Object)
	if e != nil {
		return f, e
	}
	if schemaFixed(o.Name) {
		return f, errSetupSchema
	}
	if taken, e := storedNameTaken(ctx, tx, tenant, o.ID, in.Name); e != nil || taken {
		if e == nil {
			e = errors.New("field already exists as a stored definition")
		}
		return f, e
	}
	var hasRecords bool
	if e = tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM "+o.TableSQL()+" WHERE tenant_id=$1)", tenant).Scan(&hasRecords); e != nil {
		return f, e
	}
	var ddl ColumnDDL
	if f, ddl, e = BuildField(in, o, snapshot, hasRecords); e != nil {
		return f, e
	}
	if e = GuardRollupReference(snapshot, o.Name, f); e != nil {
		return f, e
	}
	if e = checkDefaultFormula(snapshot, o.Name, f); e != nil {
		return f, e
	}
	col := pgx.Identifier{f.Column}.Sanitize()
	// The bin column takes the bare type; NOT NULL, DEFAULT and the
	// constraints stay on the live column.
	op := ColumnOp{Kind: "add", Column: f.Column}
	op.Type, op.Constraint, _ = strings.Cut(ddl.Type, " ")
	if ddl.Check != "" {
		op.Constraint += " CHECK(" + ddl.Check + ")"
	}
	if ddl.ForeignKey != "" {
		op.Constraint += ", ADD " + ddl.ForeignKey
	}
	if e = alterCustomColumn(ctx, tx, snapshot, o, op); e != nil {
		return f, e
	}
	if ddl.ForeignKey != "" {
		if _, e = tx.Exec(ctx, "CREATE INDEX "+pgx.Identifier{"ix_" + f.ID}.Sanitize()+" ON "+o.TableSQL()+"(tenant_id,"+col+")"); e != nil {
			return f, e
		}
	}
	if f.Unique || f.ExternalID {
		// Live table only: the bin table never gets a unique index.
		expr := col
		if k := f.Options.Kind; k == fieldtype.Text || k == fieldtype.Email || k == fieldtype.AutoNumber {
			expr = "lower(" + col + ")" // as UpsertBy matches; Salesforce's default is case-insensitive
		}
		unique := ""
		if f.Unique {
			unique = "UNIQUE "
		}
		if _, e = tx.Exec(ctx, "CREATE "+unique+"INDEX "+pgx.Identifier{"ux_" + f.ID}.Sanitize()+" ON "+o.TableSQL()+"(tenant_id,"+expr+")"); e != nil {
			return f, e
		}
	}
	if e = insertField(ctx, tx, tenant, o.ID, f, len(o.Fields)); e != nil {
		return f, e
	}
	if f.Options.Kind == fieldtype.AutoNumber {
		if e = startCounter(ctx, tx, tenant, o, f); e != nil {
			return f, e
		}
	}
	if e = indexSearchField(ctx, tx, tenant, o, f); e != nil {
		return f, e
	}
	if f.Options.Summary != nil {
		if _, e = QueueRollupJobTx(ctx, tx, tenant, f); e != nil {
			return f, e
		}
	}
	return f, nil
}

func parseStoredField(definition []byte) (StoredField, error) {
	var head struct {
		Name, Label, Type string
	}
	if e := json.Unmarshal(definition, &head); e != nil || !bytes.HasPrefix(bytes.TrimSpace(definition), []byte("{")) {
		return StoredField{}, errors.New("definition must be a JSON object")
	}
	k, err := fieldtype.ParseKind(head.Type)
	if err != nil || !k.Stored() {
		return StoredField{}, fmt.Errorf("type %q is not a stored-not-enforced type", head.Type)
	}
	if !ValidAPIName(head.Name) || !validLabel(head.Label) {
		return StoredField{}, errors.New("invalid stored definition name or label")
	}
	return StoredField{Name: head.Name, Label: head.Label, Kind: head.Type}, nil
}

func CreateStoredFieldTx(ctx context.Context, tx pgx.Tx, tenant, object string, definition []byte) (StoredField, error) {
	out, err := parseStoredField(definition)
	if err != nil {
		return out, err
	}
	return createStoredFieldTx(ctx, tx, tenant, object, definition, out)
}

// CreateMetadataStoredFieldTx retains metadata-only field definitions, including
// global-value-set picklists which the local column builder cannot enforce.
func CreateMetadataStoredFieldTx(ctx context.Context, tx pgx.Tx, tenant, object string, definition []byte) (StoredField, error) {
	var in struct{ Name, Label, Type string }
	if err := json.Unmarshal(definition, &in); err != nil {
		return StoredField{}, err
	}
	switch in.Type {
	case "Picklist", "MultiselectPicklist", "Hierarchy", "ExternalLookup", "IndirectLookup", "MetadataRelationship", "File", "Time":
		if !ValidAPIName(in.Name) || !validLabel(in.Label) {
			return StoredField{}, errors.New("invalid stored definition name or label")
		}
		return createStoredFieldTx(ctx, tx, tenant, object, definition, StoredField{Name: in.Name, Label: in.Label, Kind: in.Type})
	default:
		return CreateStoredFieldTx(ctx, tx, tenant, object, definition)
	}
}

func createStoredFieldTx(ctx context.Context, tx pgx.Tx, tenant, object string, definition []byte, out StoredField) (StoredField, error) {
	snapshot, e := Load(ctx, tx, tenant)
	if e != nil {
		return out, e
	}
	o, e := snapshot.Object(object)
	if e != nil {
		return out, e
	}
	if schemaFixed(o.Name) {
		return out, errSetupSchema
	}
	out.Object = o.Name
	for _, f := range o.Fields {
		if strings.EqualFold(f.Name, out.Name) {
			return out, errors.New("field already exists")
		}
	}
	if taken, e := storedNameTaken(ctx, tx, tenant, o.ID, out.Name); e != nil || taken {
		if e == nil {
			e = errors.New("field already exists as a stored definition")
		}
		return out, e
	}
	if _, e = tx.Exec(ctx, "INSERT INTO sc_catalog.artifacts(id,tenant_id,source,active,object_id,api_name,kind) VALUES($1,$2,$3,false,$4,$5,$6)", randomID(), tenant, definition, o.ID, out.Name, out.Kind); e != nil {
		return out, e
	}
	return out, nil
}

// DeleteFieldTx: callers that delete in production must call validation.GuardFieldDelete first (Plan 62).
func DeleteFieldTx(ctx context.Context, tx pgx.Tx, tenant, object, field string) error {
	snapshot, e := Load(ctx, tx, tenant)
	if e != nil {
		return e
	}
	f, e := snapshot.Field(object, field)
	if e != nil {
		return e
	}
	o, _ := snapshot.Object(object)
	if schemaFixed(o.Name) || f.NameField || !customColumn.MatchString(f.Column) {
		return errors.New("only custom fields can be deleted")
	}
	if e = GuardRollupFieldDelete(snapshot, o.Name, f.Name); e != nil {
		return e
	}
	if e = alterCustomColumn(ctx, tx, snapshot, o, ColumnOp{Kind: "drop", Column: f.Column}); e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, "DELETE FROM sc_catalog.fields WHERE tenant_id=$1 AND id=$2", tenant, f.ID); e != nil {
		return e
	}
	if e = repairReportsField(ctx, tx, tenant, o, f.Name); e != nil {
		return e
	}
	if e = repairListViews(ctx, tx, tenant, o, f.Name); e != nil {
		return e
	}
	if e = searchindex.DropField(ctx, tx, tenant, o.ID, f.ID); e != nil {
		return e
	}
	if e = dropGrants(ctx, tx, tenant, "field", o.Name+"."+f.Name, "field_permissions"); e != nil {
		return e
	}
	return nil
}

// DeleteObjectTx: callers that delete in production must call validation.GuardObjectDelete first (Plan 62).
func DeleteObjectTx(ctx context.Context, tx pgx.Tx, tenant, object string) error {
	snapshot, e := Load(ctx, tx, tenant)
	if e != nil {
		return e
	}
	o, e := snapshot.Object(object)
	if e != nil {
		return e
	}
	if o.Standard || o.Schema != "sc_records" || !customTable.MatchString(o.Table) {
		return errors.New("only custom objects can be deleted")
	}
	if e = GuardRollupObjectDelete(snapshot, o.Name); e != nil {
		return e
	}
	// Lock order: revision before table/report locks, as in DeleteField.
	// The revision lock serializes schema repair for this tenant.
	if e = repairReportsObject(ctx, tx, tenant, o); e != nil {
		return e
	}
	if e = DropRecordTable(ctx, tx, o); e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, "DELETE FROM sc_catalog.objects WHERE tenant_id=$1 AND id=$2", tenant, o.ID); e != nil {
		return e
	}
	// The object's record types and their profile and permission set
	// visibilities (cascade) go with it.
	if _, e = tx.Exec(ctx, "DELETE FROM sc_setup.record_types WHERE tenant_id=$1 AND sobject_type=$2", tenant, o.Name); e != nil {
		return e
	}
	if e = deleteWorkflowTx(ctx, tx, tenant, o.Name); e != nil {
		return e
	}
	// Its approval processes and their requests go too (Plan 75).
	for _, q := range []string{
		"DELETE FROM sc_setup.process_instance_rows WHERE tenant_id=$1 AND process_definition_id IN (SELECT id FROM sc_setup.approval_processes WHERE tenant_id=$1 AND lower(sobject_type)=lower($2))",
		"DELETE FROM sc_setup.approval_processes WHERE tenant_id=$1 AND lower(sobject_type)=lower($2)",
		"DELETE FROM sc_setup.metadata_components WHERE tenant_id=$1 AND type='ApprovalProcess' AND lower(split_part(full_name,'.',1))=lower($2)",
	} {
		if _, e = tx.Exec(ctx, q, tenant, o.Name); e != nil {
			return e
		}
	}
	if e = deleteProcessItemsTx(ctx, tx, tenant, o.Prefix); e != nil {
		return e
	}
	if e = dropSearchObject(ctx, tx, tenant, o.ID); e != nil {
		return e
	}
	if e = dropGrants(ctx, tx, tenant, "sobject_type", o.Name, "object_permissions", "field_permissions"); e != nil {
		return e
	}
	return nil
}

func UpdateObjectLabelsTx(ctx context.Context, tx pgx.Tx, tenant, object, label, plural, nameLabel string) (bool, error) {
	if schemaFixed(object) {
		return false, errSetupSchema
	}
	if nameLabel != "" && !validLabel(nameLabel) {
		return false, errors.New("invalid field label")
	}
	if !validLabel(label) || !validLabel(plural) {
		return false, errors.New("invalid object label")
	}
	s, err := Load(ctx, tx, tenant)
	if err != nil {
		return false, err
	}
	o, err := s.Object(object)
	if err != nil {
		return false, err
	}
	changed := o.Label != label || o.PluralLabel != plural
	if changed {
		if _, err = tx.Exec(ctx, "UPDATE sc_catalog.objects SET label=$3,plural_label=$4 WHERE tenant_id=$1 AND id=$2", tenant, o.ID, label, plural); err != nil {
			return false, err
		}
	}
	if nameLabel != "" {
		updated, err := UpdateFieldLabelTx(ctx, tx, tenant, object, "Name", nameLabel)
		if err != nil {
			return false, err
		}
		return changed || updated, nil
	}
	return changed, nil
}

func UpdateFieldLabelTx(ctx context.Context, tx pgx.Tx, tenant, object, field, label string) (bool, error) {
	if schemaFixed(object) {
		return false, errSetupSchema
	}
	if !validLabel(label) {
		return false, errors.New("invalid field label")
	}
	s, err := Load(ctx, tx, tenant)
	if err != nil {
		return false, err
	}
	f, err := s.Field(object, field)
	if err != nil || f.Label == label {
		return false, err
	}
	f.Label = label
	err = writeFieldDefinition(ctx, tx, tenant, f)
	return err == nil, err
}

func AddPicklistValuesTx(ctx context.Context, tx pgx.Tx, tenant, object, field string, values []PicklistValue) (int, error) {
	if schemaFixed(object) {
		return 0, errSetupSchema
	}
	s, err := Load(ctx, tx, tenant)
	if err != nil {
		return 0, err
	}
	f, err := s.Field(object, field)
	if err != nil {
		return 0, err
	}
	multi := f.Kind() == fieldtype.MultiselectPicklist
	if !multi && f.Kind() != fieldtype.Picklist {
		return 0, errors.New("field is not a picklist")
	}
	seen := map[string]bool{}
	for _, v := range f.PicklistValues {
		seen[strings.ToLower(v.Value)] = true
	}
	original := len(f.PicklistValues)
	for _, v := range values {
		key := strings.ToLower(v.Value)
		if seen[key] {
			continue
		}
		seen[key] = true
		f.PicklistValues = append(f.PicklistValues, v)
	}
	added := len(f.PicklistValues) - original
	if added == 0 {
		return 0, nil
	}
	if err := checkValues(f.PicklistValues, multi); err != nil {
		return 0, err
	}
	if err := writeFieldDefinition(ctx, tx, tenant, f); err != nil {
		return 0, err
	}
	return added, nil
}

func writeFieldDefinition(ctx context.Context, tx pgx.Tx, tenant string, f Field) error {
	raw, err := EncodeDefinition(f)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "UPDATE sc_catalog.fields SET definition=$3 WHERE tenant_id=$1 AND id=$2", tenant, f.ID, raw)
	return err
}

// ValidateObjectInput checks the definition without opening a catalog transaction.
func ValidateObjectInput(in ObjectInput) error { _, _, err := prepareObjectName(in); return err }
