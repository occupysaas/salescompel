package formula

import (
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

type Type int

const (
	TNumber Type = iota
	TText
	TBool
	TDate
	TDateTime
	TPicklist
	TAny
	// TUnsupported marks flow resources without a scalar formula representation.
	TUnsupported
)

func (t Type) String() string {
	switch t {
	case TNumber:
		return "Number"
	case TText:
		return "Text"
	case TBool:
		return "Boolean"
	case TDate:
		return "Date"
	case TDateTime:
		return "Date/Time"
	case TPicklist:
		return "Picklist"
	default:
		return "Any"
	}
}

type Blanks int

const (
	BlankAsZero Blanks = iota
	BlankAsBlank
)

type Definition struct {
	Source string
	Type   Type
	Scale  int // The caller rounds the final value to the field scale.
	Blanks Blanks
}

// Context selects which functions Compile accepts.
type Context int

const (
	// ContextField checks a formula field expression.
	ContextField Context = iota
	// ContextValidation allows validation rules to inspect the current write.
	ContextValidation
	ContextFlow
)

type Options struct {
	Params  map[string]Type
	Context Context
	Type    Type
	Scale   int
	Blanks  Blanks
	Formula func(object, field string) (Definition, bool)
}
type FieldRef struct {
	Path  []metadata.Field
	Field metadata.Field
}
type Checked struct {
	Object   string
	Type     Type
	Reads    []FieldRef
	Prior    []metadata.Field // Root fields whose previous values the formula reads.
	Spans    []string
	Size     int
	Volatile bool
	params   []param
	flow     bool
	root     *typedNode
	blanks   Blanks
}
type typedNode struct {
	paramIndex int
	node       Node
	typ        Type
	children   []*typedNode
	ref        *FieldRef
	definition *Definition
}

var fieldTypes = map[fieldtype.Kind]Type{
	fieldtype.Number: TNumber, fieldtype.Currency: TNumber, fieldtype.Percent: TNumber,
	fieldtype.Text: TText, fieldtype.TextArea: TText, fieldtype.LongTextArea: TText, fieldtype.Email: TText, fieldtype.Phone: TText, fieldtype.Url: TText, fieldtype.Id: TText, fieldtype.Lookup: TText, fieldtype.MasterDetail: TText, fieldtype.AutoNumber: TText, fieldtype.PersonName: TText,
	fieldtype.Date: TDate, fieldtype.DateTime: TDateTime, fieldtype.Checkbox: TBool, fieldtype.Picklist: TPicklist,
}

func matches(a, b Type) bool { return a == b || a == TAny || b == TAny }
func unified(a, b Type) Type {
	if a == TAny {
		return b
	}
	return a
}
