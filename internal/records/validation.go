package records

import (
	"salescompel/internal/contract"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"sort"
	"strings"
)

type Principal = policy.Principal
type Field = metadata.Field
type Object = metadata.Object
type APIError = contract.APIError

var invalid = contract.Invalid
var problem = contract.Problem
var fieldProblem = contract.FieldProblem

// allowed looks the field up in the catalog and delegates to policy.Allowed;
// an unknown field is not readable.
func allowed(p Principal, object, name string) bool {
	if p.Catalog == nil {
		return false
	}
	f, e := p.Catalog.Field(object, name)
	return e == nil && policy.Allowed(p, object, f)
}

// Readable reports whether p can read the object: describe it, list it in
// the global describe and read its records.
func Readable(p Principal, object string) bool { return p.Perms.Object(object).Read }

func field(p Principal, object, name string) (Field, error) { return policy.Field(p, object, name) }
func Describe(p Principal, object string) (Object, error) {
	fields, ok := catalogFields(p, object)
	if !ok {
		return Object{}, invalid("INVALID_TYPE", "Unsupported object")
	}
	d, oErr := p.Catalog.Object(object)
	// A hidden object describes as an unknown one (D33-02, D33-09).
	if oErr != nil || !Readable(p, d.Name) {
		return Object{}, invalid("INVALID_TYPE", "Unsupported object")
	}
	access := p.Perms.Object(d.Name)
	setup := metadata.IsSetupObject(d.Name) && !metadata.IsShareObject(d.Name) && !metadata.IsForecastAdjustment(d.Name)
	if setup {
		access.Create, access.Edit, access.Delete = setupWriteAllowed(p), setupWriteAllowed(p), setupWriteAllowed(p)
	}
	d.Createable = d.Createable && access.Create
	d.Updateable = d.Updateable && access.Edit
	d.Deletable = d.Deletable && access.Delete
	d.Undeletable = d.Undeletable && access.Delete
	d.Fields = []Field{}
	for _, f := range fields {
		if policy.Allowed(p, d.Name, f) {
			editable := p.Perms.FieldEdit(d.Name, f)
			if setup {
				editable = setupWriteAllowed(p)
			}
			f.Createable = f.Createable && editable && access.Create
			f.Updateable = f.Updateable && editable && access.Edit
			if f.Label == "" {
				f.Label = f.Name
			}
			if f.ReferenceTo == nil {
				f.ReferenceTo = []string{}
			}
			d.Fields = append(d.Fields, f)
			if blob, ok := metadata.BlobField(d.Name); ok && (f.Name == "BodyLength" || f.Name == "ContentSize") {
				blob.Createable, blob.Updateable = blob.Createable && access.Create, blob.Updateable && access.Edit
				d.Fields = append(d.Fields, blob) // described, never a column
			}
		}
	}
	// spec: child-01
	d.ChildRelationships = []metadata.ChildRelationship{}
	for _, cr := range p.Catalog.ChildRelationships(d.Name) {
		if allowed(p, cr.ChildSObject, cr.Field) {
			d.ChildRelationships = append(d.ChildRelationships, cr)
		}
	}
	return d, nil
}
func Validate(p Principal, object string, data map[string]any, create bool) error {
	if _, ok := catalogFields(p, object); !ok {
		return invalid("INVALID_TYPE", "Unsupported object")
	}
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if err := refuseAuditFields(p, data, create); err != nil {
		return err
	}
	for _, k := range keys {
		v := data[k]
		f, err := field(p, object, k)
		if err != nil {
			return err
		}
		if f.Name == "Id" {
			return fieldProblem("INVALID_FIELD_FOR_INSERT_UPDATE", "Id is read only", "Id")
		}
		if ((create && !f.Createable) || (!create && !f.Updateable)) && !loadWritable(p, object, f.Name, create) {
			return fieldProblem("INVALID_FIELD_FOR_INSERT_UPDATE", "Unable to create/update fields: "+f.Name+". Please check the security settings of this field and verify that it is read/write for your profile or permission set.", f.Name)
		}
		if v == nil {
			if !f.Nillable && f.Kind() != fieldtype.Checkbox {
				return fieldProblem("REQUIRED_FIELD_MISSING", "Required value is missing", f.Name)
			}
			continue
		}
		if _, _, err := coerce(f, v); err != nil {
			return err
		}
	}
	if create {
		for _, f := range fieldsFor(p, object) {
			// The quote-line create hook supplies the entry price when omitted.
			if object == "QuoteLineItem" && f.Name == "UnitPrice" {
				continue
			}
			// OwnerId is defaulted by create; it is absent only when the
			// tenant has no user to own the record.
			if f.Name != "Id" && f.Name != "OwnerId" && !f.Nillable && f.Createable && f.Kind() != fieldtype.Checkbox {
				if v, ok := data[f.Name]; !ok || v == nil {
					return fieldProblem("REQUIRED_FIELD_MISSING", "Required value is missing", f.Name)
				}
			}
		}
	}
	return nil
}

func catalogFields(p Principal, object string) ([]Field, bool) {
	if p.Catalog != nil {
		o, e := p.Catalog.Object(object)
		return o.Fields, e == nil
	}
	return nil, false
}
func fieldsFor(p Principal, object string) []Field {
	f, ok := catalogFields(p, object)
	if !ok {
		return nil
	}
	return f
}
func canonicalObject(p Principal, input string) (string, bool) {
	if p.Catalog != nil {
		o, e := p.Catalog.Object(input)
		return o.Name, e == nil
	}
	return "", false
}

// readColumns gives the columns a record read selects: the requested fields,
// each resolved to its canonical name, or every described field.
func readColumns(p Principal, d Object, requested []string) ([]string, error) {
	var names []string
	seen := map[string]bool{}
	for _, name := range requested {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		f, err := field(p, d.Name, name)
		if blob, ok := metadata.BlobField(d.Name); ok && err != nil && strings.EqualFold(blob.Name, name) {
			f, err = blob, nil // read as the URL that serves the body
		}
		if err != nil {
			return nil, err
		}
		if !seen[f.Name] {
			seen[f.Name] = true
			names = append(names, f.Name)
		}
	}
	if len(names) > 0 {
		return names, nil
	}
	for _, f := range d.Fields {
		if _, blob := metadata.BlobField(d.Name); blob && f.Type == "base64" {
			continue // a body is served by its own URL
		}
		names = append(names, f.Name)
	}
	return names, nil
}
