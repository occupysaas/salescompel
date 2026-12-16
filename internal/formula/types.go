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
	// ContextDefault checks a default-value formula: it reads no field of the
	// record, which does not exist yet.
	ContextDefault
)

type Options struct {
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
	// ReadsUser marks a formula that reads $User, $Profile, $UserRole or
	// $Organization: its value depends on the running user or the tenant,
	// not only on the row. A user global needs TableResolver.BindUser.
	ReadsUser bool
	root      *typedNode
	blanks    Blanks
}
type typedNode struct {
	node       Node
	typ        Type
	children   []*typedNode
	ref        *FieldRef
	definition *Definition
	global     *globalRef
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
