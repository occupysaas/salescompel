package dryrun

import (
	"strings"
	"unicode/utf8"

	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

type valueResult int

const (
	valueOK valueResult = iota
	valueRejected
	valueUnlisted
)

// valueRule checks one column's cells. An empty cell is null and always passes.
type valueRule struct {
	kind                     fieldtype.Kind
	length, precision, scale int
	values                   map[string]bool
	restricted               bool
}

// catalogRule builds the rule for a tenant catalog field. It returns nil for
// kinds that are not value-checked.
func catalogRule(f metadata.Field) *valueRule {
	r := &valueRule{kind: f.Kind(), length: f.Length, restricted: f.RestrictedPicklist}
	r.precision, r.scale = f.NumericBounds()
	if len(f.PicklistValues) > 0 {
		r.values = map[string]bool{}
		for _, v := range f.PicklistValues {
			r.values[v.Value] = true
		}
	}
	return r.usable()
}

// overlay applies what the metadata says about the field on top of the
// catalog rule (which may be nil when the field exists only in the metadata).
func (r *valueRule) overlay(d FieldDef) *valueRule {
	out := valueRule{}
	if r != nil {
		out = *r
	}
	if d.Type != "" {
		out.kind = fieldtype.Kind(d.Type)
		out.length, out.precision, out.scale = d.Length, d.Precision, d.Scale
	}
	if len(d.Values) > 0 {
		out.values = map[string]bool{}
		for _, v := range d.Values {
			out.values[v] = true
		}
		out.restricted = d.Restricted
	}
	return out.usable()
}

func (r *valueRule) usable() *valueRule {
	switch r.kind {
	case fieldtype.Id, fieldtype.Lookup, fieldtype.MasterDetail, fieldtype.Checkbox, fieldtype.Date, fieldtype.DateTime,
		fieldtype.Picklist, fieldtype.MultiselectPicklist:
		return r
	case fieldtype.Number, fieldtype.Currency, fieldtype.Percent:
		if r.precision > 0 {
			return r
		}
	case fieldtype.Text, fieldtype.TextArea, fieldtype.LongTextArea, fieldtype.Email, fieldtype.Phone, fieldtype.Url:
		if r.length > 0 {
			return r
		}
	}
	return nil
}

func (r *valueRule) check(v string) valueResult {
	if v == "" {
		return valueOK
	}
	ok := true
	switch r.kind {
	case fieldtype.Id, fieldtype.Lookup, fieldtype.MasterDetail:
		ok = validID(v)
	case fieldtype.Checkbox:
		switch strings.ToLower(v) {
		case "true", "false", "1", "0":
		default:
			ok = false
		}
	case fieldtype.Number, fieldtype.Currency, fieldtype.Percent:
		_, err := fieldtype.Decimal(v, r.precision, r.scale)
		ok = err == nil
	case fieldtype.Date:
		_, err := fieldtype.ParseDate(v)
		ok = err == nil
	case fieldtype.DateTime:
		_, err := fieldtype.ParseDateTime(v)
		ok = err == nil
	case fieldtype.Picklist:
		return r.listed(v)
	case fieldtype.MultiselectPicklist:
		out := valueOK
		for _, part := range strings.Split(v, ";") {
			if part = strings.TrimSpace(part); part == "" {
				continue
			}
			if res := r.listed(part); res > out {
				out = res
			}
		}
		return out
	default:
		ok = utf8.RuneCountInString(v) <= r.length
	}
	if ok {
		return valueOK
	}
	return valueRejected
}

// listed checks picklist membership. A list the field doesn't carry checks
// nothing.
func (r *valueRule) listed(v string) valueResult {
	if len(r.values) == 0 || r.values[v] {
		return valueOK
	}
	if r.restricted {
		return valueRejected
	}
	return valueUnlisted
}

func validID(s string) bool {
	if len(s) != 15 && len(s) != 18 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			return false
		}
	}
	return true
}
