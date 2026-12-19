package formula

import (
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

// vlookupKinds are the field types VLOOKUP may return (S1, Tips): auto
// number, lookup, master-detail, checkbox, date, date/time, email, number,
// percent, phone, text, text area and URL. A roll-up summary field is
// accepted whatever its result type (vlookupReturn).
var vlookupKinds = map[fieldtype.Kind]bool{
	fieldtype.AutoNumber: true, fieldtype.Lookup: true, fieldtype.MasterDetail: true, fieldtype.Checkbox: true,
	fieldtype.Date: true, fieldtype.DateTime: true, fieldtype.Email: true, fieldtype.Number: true,
	fieldtype.Percent: true, fieldtype.Phone: true, fieldtype.Text: true, fieldtype.TextArea: true, fieldtype.Url: true,
}

// vlookupRef is what emit needs for a VLOOKUP call: every identifier is
// sanitized at check time, so emit does not need the snapshot.
type vlookupRef struct {
	field  metadata.Field // the returned field
	column string         // its column
	name   string         // the Name column
	table  string         // the lookup object's table
}

// objectTypeField resolves a $ObjectType.Obj.Fields.F argument of VLOOKUP.
func (f *frame) objectTypeField(n Node) (metadata.Object, metadata.Field, bool) {
	g, ok := n.(*Global)
	if !ok || !strings.EqualFold(g.Parts[0], "ObjectType") || len(g.Parts) != 4 || !strings.EqualFold(g.Parts[2], "Fields") {
		f.fail(n.Pos(), CodeWrongArgType, "Incorrect parameter type for function 'VLOOKUP()'. Expected a field written as $ObjectType.Object.Fields.Field")
		return metadata.Object{}, metadata.Field{}, false
	}
	obj, err := f.snap.Object(g.Parts[1])
	if err != nil {
		f.fail(n.Pos(), CodeUnknownField, "Object %s does not exist. Check spelling.", g.Parts[1])
		return metadata.Object{}, metadata.Field{}, false
	}
	if obj.Standard || !strings.HasSuffix(strings.ToLower(obj.Name), "__c") {
		f.fail(n.Pos(), CodeWrongArgType, "VLOOKUP can only look up a custom object, not %s", obj.Name)
		return metadata.Object{}, metadata.Field{}, false
	}
	field, err := f.snap.Field(obj.Name, g.Parts[3])
	if err != nil {
		f.missing(n.Pos(), g.Parts[3])
		return metadata.Object{}, metadata.Field{}, false
	}
	return obj, field, true
}

// vlookup checks VLOOKUP(field_to_return, field_on_lookup_object,
// lookup_value). Only lookup_value is an operand; the two fields are names.
func (f *frame) vlookup(x *Call, t *typedNode, depth int) {
	if len(x.Args) != 3 {
		f.fail(x.Pos(), CodeWrongArgCount, "%s", countError("VLOOKUP", 3, len(x.Args)))
		return
	}
	obj, ret, ok := f.objectTypeField(x.Args[0])
	if !ok {
		return
	}
	other, name, ok := f.objectTypeField(x.Args[1])
	if !ok {
		return
	}
	if other.Name != obj.Name {
		f.fail(x.Args[1].Pos(), CodeWrongArgType, "VLOOKUP's fields must be on the same object, not %s and %s", obj.Name, other.Name)
		return
	}
	if !name.NameField || name.Column == "" || fieldTypes[name.Kind()] != TText {
		f.fail(x.Args[1].Pos(), CodeWrongArgType, "VLOOKUP's lookup field must be the Name field of %s, not %s", obj.Name, name.Name)
		return
	}
	typ, ok := f.vlookupReturn(x.Args[0].Pos(), ret)
	if !ok {
		return
	}
	value := f.visit(x.Args[2], depth+1, false)
	if value == nil {
		return
	}
	if err := requireType("VLOOKUP", []Type{TAny, TAny, value.typ}, 2, TText); err != nil {
		f.fail(x.Args[2].Pos(), CodeWrongArgType, "%s", err)
		return
	}
	t.children = []*typedNode{value}
	t.typ = typ
	t.lookup = &vlookupRef{field: ret, column: pgx.Identifier{ret.Column}.Sanitize(), name: pgx.Identifier{name.Column}.Sanitize(), table: obj.TableSQL()}
	// Its value depends on the evaluating tenant's rows, not only on the
	// record: like a global, it needs a bound evaluation.
	f.out.ReadsUser = true
	f.out.Lookups = append(f.out.Lookups, LookupRead{obj.Name, ret}, LookupRead{obj.Name, name})
}

// vlookupReturn checks the returned field and gives its formula type.
func (f *frame) vlookupReturn(pos Pos, ret metadata.Field) (Type, bool) {
	if ret.Column == "" || ret.Formula != nil || ret.Compound() {
		f.fail(pos, CodeUnsupportedFieldType, "Field %s has no stored value, so VLOOKUP can't return it", ret.Name)
		return TAny, false
	}
	typ, known := fieldTypes[ret.Kind()]
	if !known || !vlookupKinds[ret.Kind()] && ret.Options.Summary == nil {
		f.fail(pos, CodeUnsupportedFieldType, "VLOOKUP can't return a field of type %s", ret.Kind())
		return TAny, false
	}
	if f.snap.MultiCurrency && ret.Kind() == fieldtype.Currency {
		// A currency roll-up is in the looked-up record's currency.
		f.fail(pos, CodeCurrencyCrossObject, "Cross-object currency fields are not supported yet")
		return TAny, false
	}
	return typ, true
}

// sql reads the returned field of the first record, by Id, whose Name equals
// the value, in the bound tenant and without sharing, as a cross-object
// formula reads. No match, or a blank value, reads NULL.
func (l *vlookupRef) sql(value, failed string, r Resolver, typ Type, blanks Blanks) (string, string) {
	row := "(SELECT sc_vl." + l.column + " FROM " + l.table + " sc_vl WHERE sc_vl.tenant_id=" + r.Tenant() +
		" AND sc_vl." + l.name + "=" + value + " ORDER BY sc_vl.id LIMIT 1)"
	v, e := fieldValue(row, l.field.Kind(), typ, blanks)
	if e == "false" {
		return v, failed
	}
	return v, failed + " OR " + e
}
