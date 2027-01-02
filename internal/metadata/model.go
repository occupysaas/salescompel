package metadata

import (
	"github.com/jackc/pgx/v5"
	"salescompel/internal/contract"
	"salescompel/internal/extsvc"
	"salescompel/internal/fieldtype"
	"strings"
)

// PicklistValue is a describe picklist entry. API values are tenant data.
type PicklistValue struct {
	Active       bool    `json:"active"`
	DefaultValue bool    `json:"defaultValue"`
	Label        string  `json:"label"`
	Value        string  `json:"value"`
	ValidFor     *string `json:"validFor"`
}

// Options are candidate-only field parameters, persisted with the definition
// but never part of describe output.
type Options struct {
	Kind                  fieldtype.Kind `json:"kind"`
	VisibleLines          int            `json:"visibleLines,omitempty"`
	DeleteBehavior        string         `json:"deleteBehavior,omitempty"` // SetNull, Restrict or Cascade
	Reparentable          bool           `json:"reparentable,omitempty"`
	DisplayFormat         string         `json:"displayFormat,omitempty"`
	StartingNumber        int64          `json:"startingNumber,omitempty"`
	Components            []string       `json:"components,omitempty"`            // compound field parts
	Generated             bool           `json:"generated,omitempty"`             // database-computed column
	ChildRelationshipName string         `json:"childRelationshipName,omitempty"` // parent-side name for this reference
	Summary               *Summary       `json:"summary,omitempty"`               // roll-up summary definition (Plan 63)
}

// Field is one field definition. JSON tags are the describe wire form.
type Field struct {
	Name               string          `json:"name"`
	Label              string          `json:"label"`
	Type               string          `json:"type"`
	SoapType           string          `json:"soapType"`
	Nillable           bool            `json:"nillable"`
	Createable         bool            `json:"createable"`
	Updateable         bool            `json:"updateable"`
	ExternalID         bool            `json:"externalId"`
	Length             int             `json:"length"`
	Precision          int             `json:"precision"`
	Scale              int             `json:"scale"`
	Digits             int             `json:"digits"`
	ReferenceTo        []string        `json:"referenceTo"`
	RelationshipName   *string         `json:"relationshipName"`
	RelationshipOrder  *int            `json:"relationshipOrder"`
	CascadeDelete      bool            `json:"cascadeDelete"`
	RestrictedDelete   bool            `json:"restrictedDelete"`
	PicklistValues     []PicklistValue `json:"picklistValues"`
	RestrictedPicklist bool            `json:"restrictedPicklist"`
	DependentPicklist  bool            `json:"dependentPicklist"`
	AutoNumber         bool            `json:"autoNumber"`
	Calculated         bool            `json:"calculated"`
	DefaultValue       any             `json:"defaultValue"`
	DefaultedOnCreate  bool            `json:"defaultedOnCreate"`
	NameField          bool            `json:"nameField"`
	CompoundFieldName  *string         `json:"compoundFieldName"`
	HTMLFormatted      bool            `json:"htmlFormatted"`
	Filterable         bool            `json:"filterable"`
	Sortable           bool            `json:"sortable"`
	Groupable          bool            `json:"groupable"`
	Unique             bool            `json:"unique"`
	Options            Options         `json:"-"`
	Column             string          `json:"-"`
	ID                 string          `json:"-"`
	// CalculatedFormula is a formula field's source, as describe reports it.
	// Formula is set for a live formula field (formula_fields.go).
	CalculatedFormula *string      `json:"calculatedFormula,omitempty"`
	Formula           *FormulaSpec `json:"-"`
	// DefaultValueFormula is the source of a default-value formula (Plan 64).
	// DefaultReason is why formula.Live keeps it stored and not applied, or
	// empty when the engine accepts it.
	DefaultValueFormula *string `json:"defaultValueFormula,omitempty"`
	DefaultReason       string  `json:"-"`
}

// Kind is the field's logical type.
func (f Field) Kind() fieldtype.Kind { return f.Options.Kind }

// NumericBounds returns precision and scale for numeric fields; int-described
// numbers use digits with scale zero.
func (f Field) NumericBounds() (int, int) {
	if f.Type == "int" {
		return f.Digits, 0
	}
	return f.Precision, f.Scale
}

// Compound reports a field with no physical column (computed from components).
func (f Field) Compound() bool { return f.Options.Kind == fieldtype.Address }

// StoredField is a stored-not-enforced definition (never described or served).
type StoredField struct {
	Object string `json:"object"`
	Name   string `json:"name"`
	Label  string `json:"label"`
	Kind   string `json:"type"`
	// Reason says why a formula field is not calculated. Live marks one that
	// is: it is also in its object's Fields. Definition is a formula field's
	// stored source.
	Reason     string `json:"reason,omitempty"`
	Live       bool   `json:"-"`
	Definition []byte `json:"-"`
}

// ChildRelationship is one parent-to-child relationship, surfaced in describe.
type ChildRelationship struct {
	ChildSObject        string `json:"childSObject"`
	Field               string `json:"field"`
	RelationshipName    string `json:"relationshipName"`
	CascadeDelete       bool   `json:"cascadeDelete"`
	RestrictedDelete    bool   `json:"restrictedDelete"`
	DeprecatedAndHidden bool   `json:"deprecatedAndHidden"`
}

const MasterRecordTypeID = "012000000000000AAA"

type RecordTypeInfo struct {
	Person        bool              `json:"-"`
	RecordTypeID  string            `json:"recordTypeId"`
	Name          string            `json:"name"`
	DeveloperName string            `json:"developerName"`
	Master        bool              `json:"master"`
	Active        bool              `json:"active"`
	Available     bool              `json:"available"`
	Default       bool              `json:"defaultRecordTypeMapping"`
	URLs          map[string]string `json:"urls"`
}
type Object struct {
	HasWorkflow                       bool                `json:"-"`
	HasActiveValidationRules          bool                `json:"-"`
	RecordTypeInfos                   []RecordTypeInfo    `json:"recordTypeInfos,omitempty"`
	ID, Tenant, Schema, Table, Prefix string              `json:"-"`
	PluralLabel                       string              `json:"labelPlural"`
	Standard                          bool                `json:"-"`
	Name                              string              `json:"name"`
	Label                             string              `json:"label"`
	Fields                            []Field             `json:"fields"`
	ChildRelationships                []ChildRelationship `json:"childRelationships"`
	Createable                        bool                `json:"createable"`
	Updateable                        bool                `json:"updateable"`
	Deletable                         bool                `json:"deletable"`
	Searchable                        bool                `json:"searchable"`
	Queryable                         bool                `json:"queryable"`
	Undeletable                       bool                `json:"undeletable"`
	Replicateable                     bool                `json:"replicateable"`
	Retrieveable                      *bool               `json:"retrieveable,omitempty"`
}

type Snapshot struct {
	Tenant         string
	Revision       int64
	Currency       string
	PersonAccounts bool
	// MultiCurrency is the tenant's multi-currency switch; Currencies holds
	// its CurrencyType rows when it is on (docs/compat D54-01 to D54-03).
	MultiCurrency bool
	Currencies    []Currency
	Objects       []Object
	Stored        []StoredField
	// ExternalServices holds the tenant's External Service registrations
	// whose models build, keyed by extsvc.FoldName of the name; nil when
	// there are none (D105-03).
	ExternalServices map[string]ExternalService
	// OutboundMessages holds the stored names of the outbound messages that
	// can be sent, by lower-case object name, then by lower-case message name;
	// nil when there are none. The switch isn't in it (D98-04), because a flow
	// that uses a message that is off still compiles.
	OutboundMessages map[string]map[string]string
	// rollups indexes RollupsOver by lower-cased detail name; LoadSnapshot
	// builds it and sets rollupsIndexed. A snapshot built by hand scans; a
	// loaded snapshot changed afterwards keeps the index of the catalog as loaded.
	rollups        map[string][]Rollup
	rollupsIndexed bool
}

func (o Object) TableSQL() string { return pgx.Identifier{o.Schema, o.Table}.Sanitize() }
func (s Snapshot) Object(name string) (Object, error) {
	for _, o := range s.Objects {
		if strings.EqualFold(o.Name, name) {
			return o, nil
		}
	}
	return Object{}, contract.Invalid("INVALID_TYPE", "Unsupported object")
}

// ExternalService finds the registration named name, matched as the
// registration table's unique index matches names (extsvc.FoldName).
func (s Snapshot) ExternalService(name string) (ExternalService, bool) {
	svc, ok := s.ExternalServices[extsvc.FoldName(name)]
	return svc, ok
}

// ObjectByPrefix finds the object whose record IDs start with prefix.
func (s Snapshot) ObjectByPrefix(prefix string) (Object, bool) {
	for _, o := range s.Objects {
		if o.Prefix != "" && o.Prefix == prefix {
			return o, true
		}
	}
	return Object{}, false
}
func (s Snapshot) Field(object, name string) (Field, error) {
	o, e := s.Object(object)
	if e != nil {
		return Field{}, e
	}
	for _, f := range o.Fields {
		if strings.EqualFold(f.Name, name) {
			return f, nil
		}
	}
	return Field{}, contract.FieldProblem("INVALID_FIELD", "Field is unavailable", name)
}

// asciiAlnum keeps only ASCII letters and digits, matching the PL/pgSQL
// strip in migration 0005 (non-ASCII removed first so collation-sensitive
// classes and case-folded ranges cannot keep accented or look-alike letters,
// then every other character).
func asciiAlnum(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// DefaultChildRelationshipName derives the parent-side name for a child
// object: its plural label with non-alphanumeric characters removed, plus
// "__r" on custom children. The result can be empty, start with a digit or
// exceed childRelNameMax; minting callers must fall back to
// FallbackChildRelationshipName when it is not a valid identifier.
// spec: child-01
func DefaultChildRelationshipName(child Object) string {
	b := asciiAlnum(child.PluralLabel)
	if strings.HasSuffix(child.Name, "__c") {
		b += "__r"
	}
	return b
}

// FallbackChildRelationshipName is the stable name migration 0005 mints when
// DefaultChildRelationshipName is not a valid identifier: "Rel" plus the
// reference field's api_name stripped to ASCII alphanumerics, truncated so
// the whole name fits childRelNameMax and always matches childRelNamePattern.
// spec: child-01
func FallbackChildRelationshipName(fieldAPIName string) string {
	stem := asciiAlnum(fieldAPIName)
	if len(stem) > childRelNameMax-3 {
		stem = stem[:childRelNameMax-3]
	}
	return "Rel" + stem
}

// MintChildRelationshipName is the name migration 0005 writes for a reference
// field that carries no explicit childRelationshipName: the derived default
// when it is a valid identifier, otherwise FallbackChildRelationshipName.
// The create path does not fall back; it rejects an invalid derived default
// and asks for --child-relationship-name.
// spec: child-01
func MintChildRelationshipName(child Object, fieldAPIName string) string {
	if nm := DefaultChildRelationshipName(child); childRelNamePattern.MatchString(nm) {
		return nm
	}
	return FallbackChildRelationshipName(fieldAPIName)
}

func childRelationshipName(o Object, f Field) string {
	// Person Account links have no reverse traversal, even by default name.
	if o.Name == "Account" && (f.Name == "PersonContactId" || strings.HasSuffix(f.Name, "__pc")) {
		return ""
	}
	// Sync pointers can be described as lookups but have no named reverse traversal.
	if IsActivityObject(o.Name) && (f.Name == "AccountId" || f.Name == "RecurrenceActivityId") || o.Name == "Opportunity" && f.Name == "SyncedQuoteId" || o.Name == "QuoteLineItem" && f.Name == "OpportunityLineItemId" ||
		o.Name == "ContentDocument" && f.Name == "LatestPublishedVersionId" || o.Name == "ContentVersion" && f.Name == "FirstPublishLocationId" || emailUnnamedLink(o.Name, f.Name) {
		return ""
	}
	if f.Options.ChildRelationshipName != "" {
		return f.Options.ChildRelationshipName
	}
	return DefaultChildRelationshipName(o)
}

// ChildRelationships lists every lookup and master-detail field that
// references object, in catalog order.
// spec: child-01
func (s Snapshot) ChildRelationships(object string) []ChildRelationship {
	if _, e := s.Object(object); e != nil {
		return nil
	}
	out := []ChildRelationship{}
	for _, o := range s.Objects {
		for _, f := range o.Fields {
			// OwnerId exposes no child relationship on User, and share
			// objects none on their parent (Plan 34, G34-14).
			if !f.Options.Kind.Reference() || !fieldReferences(f, object) || f.Name == "OwnerId" || IsShareObject(o.Name) {
				continue
			}
			name := childRelationshipName(o, f)
			if name == "" {
				continue
			}
			out = append(out, ChildRelationship{
				ChildSObject:     o.Name,
				Field:            f.Name,
				RelationshipName: name,
				CascadeDelete:    f.CascadeDelete,
				RestrictedDelete: f.RestrictedDelete,
			})
		}
	}
	return out
}

// ChildRelationship resolves a child relationship name against a parent
// object, case-insensitively.
// spec: child-01
func (s Snapshot) ChildRelationship(parent, name string) (Object, Field, error) {
	if _, e := s.Object(parent); e != nil {
		return Object{}, Field{}, e
	}
	for _, o := range s.Objects {
		for _, f := range o.Fields {
			if !f.Options.Kind.Reference() || !fieldReferences(f, parent) {
				continue
			}
			if rel := childRelationshipName(o, f); rel != "" && strings.EqualFold(rel, name) {
				return o, f, nil
			}
		}
	}
	return Object{}, Field{}, contract.FieldProblem("INVALID_FIELD", "Child relationship is unavailable", name)
}

func fieldReferences(f Field, parent string) bool {
	for _, r := range f.ReferenceTo {
		if strings.EqualFold(r, parent) {
			return true
		}
	}
	return false
}
