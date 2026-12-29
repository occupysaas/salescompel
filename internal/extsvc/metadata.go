package extsvc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"salescompel/internal/mdapi"
)

// MetadataType is the Metadata API type of a registration
// (externalServiceRegistrations/<Name>.externalServiceRegistration).
const MetadataType = "ExternalServiceRegistration"

// The statuses as stored (D105-02). A deploy accepts either in any case.
const (
	StatusComplete   = "Complete"
	StatusIncomplete = "Incomplete"
)

// The provider types this plan takes (S1); omitted means Custom.
const (
	ProviderCustom         = "Custom"
	ProviderStandard       = "Standard"
	ProviderSchemaInferred = "SchemaInferred"
)

// DefaultSystemVersion is the systemVersion of a file that names none.
const DefaultSystemVersion = 9

// maxText is the most characters of a name, a label or a Named Credential
// name, as the table's columns hold.
const maxText = 255

// bindingTargets are the media types a service binding may map to (S1).
var bindingTargets = []string{"application/json", "application/x-www-form-urlencoded", "text/plain"}

// StoredFields are the elements kept with no effect (the table's stored
// column): retrieve returns them as deployed.
var StoredFields = []string{"schemaUploadFileName", "schemaUploadFileExtension", "schemaUrl", "schemaAbsoluteUrl"}

// refusedFields are refused when they hold anything (the spec, "Fields
// refused").
var refusedFields = []string{"registrationProvider", "registrationProviderAsset", "catalogedApiVersion", "serviceName", "providerAssetEndpoint", "serviceDescriptor"}

// scalarFields are the elements read as text, besides StoredFields.
var scalarFields = []string{"fullName", "label", "description", "namedCredential", "namedCredentialReference", "schema", "schemaType",
	"serviceBinding", "status", "registrationProviderType", "systemVersion"}

// nameRule is the rule of a developer name: a letter first, then letters,
// digits and underscores.
var nameRule = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)

// Metadata is one ExternalServiceRegistration file, parsed and checked on
// its own. The Named Credential's existence and the operation names are
// checked by the caller (CheckOperations), which knows the tenant and the
// model.
type Metadata struct {
	Name, Label, Description string
	// NamedCredential is namedCredentialReference when given, else
	// namedCredential, as a name (S1; assumed: resolved as a name).
	NamedCredential string
	// Schema is the schema element's text as deployed.
	Schema []byte
	// ServiceBinding is the serviceBinding text as deployed, "" when
	// absent; Binding its compatibleMediaTypes.
	ServiceBinding string
	Binding        map[string]string
	// Status is StatusComplete or StatusIncomplete.
	Status        string
	ProviderType  string
	SystemVersion int
	// Operations are the operations entries, in file order.
	Operations []OperationSetting
	// Stored holds the StoredFields that are given and not empty.
	Stored map[string]string
	// Ignored names, once each, the elements SalesCompel does not read.
	Ignored []string
}

// OperationSetting is one operation of a registration and whether flows
// may call it.
type OperationSetting struct {
	Name   string
	Active bool
}

// MetadataError is a refusal of a registration file. It names the element
// and the rule, and never quotes the schema.
type MetadataError struct {
	Field, Reason string
}

// Error is "In field: <field> - <reason>", or the reason alone.
func (e *MetadataError) Error() string {
	if e.Field == "" {
		return e.Reason
	}
	return "In field: " + e.Field + " - " + e.Reason
}

func refuseField(field, reason string) *MetadataError {
	return &MetadataError{Field: field, Reason: reason}
}

// ValidName reports a registration name SalesCompel takes: a developer name
// of at most 255 characters with no double or trailing underscore (assumed:
// the rule of the other setup names).
func ValidName(name string) bool {
	return nameRule.MatchString(name) && !strings.Contains(name, "__") && !strings.HasSuffix(name, "_") && len(name) <= maxText
}

// FoldName folds a registration name as the table's unique index does
// (lower(name COLLATE "C"): A to Z only).
func FoldName(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}

// ParseMetadata parses the registration file root named name. It checks
// what the file alone decides: label and schema required; a Named
// Credential named (namedCredentialReference wins over namedCredential);
// schemaType OpenApi or absent; serviceBinding as ParseServiceBinding takes
// it; registrationProviderType Custom, Standard, SchemaInferred or absent;
// the refused fields empty; systemVersion 1 to 9, default 9; status
// Complete or Incomplete in any case, default Complete (assumed); each
// operation named once, active true or false. A refusal is a
// *MetadataError.
func ParseMetadata(name string, root *mdapi.Node) (*Metadata, error) {
	if root == nil || root.Name != MetadataType {
		return nil, refuseField("", "The file's root element must be "+MetadataType)
	}
	if !ValidName(name) {
		return nil, refuseField("fullName", "use letters, digits and single underscores, starting with a letter, not ending with an underscore, at most 255 characters")
	}
	md := &Metadata{Name: name, Stored: map[string]string{}}
	text := map[string]string{}
	var ops []*mdapi.Node
	for _, c := range root.Children {
		switch {
		case c.Name == "operations":
			ops = append(ops, c)
		case slices.Contains(refusedFields, c.Name):
			if strings.TrimSpace(c.Text) != "" || len(c.Children) > 0 {
				return nil, refuseField(c.Name, "is not supported")
			}
		case slices.Contains(scalarFields, c.Name) || slices.Contains(StoredFields, c.Name):
			if _, dup := text[c.Name]; dup {
				return nil, refuseField(c.Name, "is given more than once")
			}
			if len(c.Children) > 0 {
				return nil, refuseField(c.Name, "must hold text only")
			}
			text[c.Name] = c.Text
		default:
			if !slices.Contains(md.Ignored, c.Name) {
				md.Ignored = append(md.Ignored, c.Name)
			}
		}
	}
	trimmed := func(field string) string { return strings.TrimSpace(text[field]) }

	md.Label = trimmed("label")
	switch {
	case md.Label == "":
		return nil, refuseField("label", "Required field label is missing")
	case utf8.RuneCountInString(md.Label) > maxText:
		return nil, refuseField("label", "is longer than 255 characters")
	}
	md.Description = trimmed("description")

	md.NamedCredential = trimmed("namedCredentialReference")
	if md.NamedCredential == "" {
		md.NamedCredential = trimmed("namedCredential")
	}
	switch {
	case md.NamedCredential == "":
		return nil, refuseField("namedCredential", "Required field namedCredential or namedCredentialReference is missing")
	case utf8.RuneCountInString(md.NamedCredential) > maxText:
		return nil, refuseField("namedCredential", "is longer than 255 characters")
	}

	if trimmed("schema") == "" {
		return nil, refuseField("schema", "Required field schema is missing")
	}
	md.Schema = []byte(text["schema"])
	if st := trimmed("schemaType"); st != "" && !strings.EqualFold(st, "OpenApi") {
		return nil, refuseField("schemaType", "use OpenApi")
	}
	for _, field := range StoredFields {
		if v := trimmed(field); v != "" {
			md.Stored[field] = v
		}
	}

	if md.ServiceBinding = trimmed("serviceBinding"); md.ServiceBinding != "" {
		binding, err := ParseServiceBinding(md.ServiceBinding)
		if err != nil {
			return nil, err
		}
		md.Binding = binding
	}

	switch status := trimmed("status"); {
	case status == "" || strings.EqualFold(status, StatusComplete):
		md.Status = StatusComplete
	case strings.EqualFold(status, StatusIncomplete):
		md.Status = StatusIncomplete
	default:
		return nil, refuseField("status", "use Complete or Incomplete")
	}

	md.ProviderType = ProviderCustom
	if pt := trimmed("registrationProviderType"); pt != "" {
		i := slices.IndexFunc([]string{ProviderCustom, ProviderStandard, ProviderSchemaInferred}, func(p string) bool { return strings.EqualFold(p, pt) })
		if i < 0 {
			return nil, refuseField("registrationProviderType", "use Custom, Standard or SchemaInferred")
		}
		md.ProviderType = []string{ProviderCustom, ProviderStandard, ProviderSchemaInferred}[i]
	}

	md.SystemVersion = DefaultSystemVersion
	if sv := trimmed("systemVersion"); sv != "" {
		n, err := strconv.Atoi(sv)
		if err != nil || n < 1 || n > 9 {
			return nil, refuseField("systemVersion", "use a whole number from 1 to 9")
		}
		md.SystemVersion = n
	}

	settings, err := parseOperations(ops)
	if err != nil {
		return nil, err
	}
	md.Operations = settings
	return md, nil
}

// parseOperations reads the operations entries: a name, given once ignoring
// case, and active true or false (absent: false).
func parseOperations(ops []*mdapi.Node) ([]OperationSetting, error) {
	var out []OperationSetting
	seen := map[string]bool{}
	for _, n := range ops {
		var name, active string
		var hasName, hasActive bool
		for _, c := range n.Children {
			switch c.Name {
			case "name", "active":
				if (c.Name == "name" && hasName) || (c.Name == "active" && hasActive) {
					return nil, refuseField("operations", c.Name+" is given more than once in an entry")
				}
				if len(c.Children) > 0 {
					return nil, refuseField("operations", c.Name+" must hold text only")
				}
				if c.Name == "name" {
					name, hasName = strings.TrimSpace(c.Text), true
				} else {
					active, hasActive = strings.TrimSpace(c.Text), true
				}
			}
		}
		if name == "" {
			return nil, refuseField("operations", "Required field name is missing in an entry")
		}
		if utf8.RuneCountInString(name) > maxText {
			return nil, refuseField("operations", "an operation name is longer than 255 characters")
		}
		if seen[strings.ToLower(name)] {
			return nil, refuseField("operations", "the operation "+name+" is listed more than once")
		}
		seen[strings.ToLower(name)] = true
		s := OperationSetting{Name: name}
		switch active {
		case "true":
			s.Active = true
		case "", "false":
		default:
			return nil, refuseField("operations", "use true or false for active")
		}
		out = append(out, s)
	}
	return out, nil
}

// bindingText is the rule a service binding breaks; it quotes none of it.
const bindingText = `use JSON of the form {"compatibleMediaTypes":{...}} mapping media types to application/json, application/x-www-form-urlencoded or text/plain`

// ParseServiceBinding reads a serviceBinding: a JSON object whose only member
// is compatibleMediaTypes, an object mapping a media type to
// application/json, application/x-www-form-urlencoded or text/plain (in any
// case; returned in lower case). Anything else is refused.
func ParseServiceBinding(text string) (map[string]string, error) {
	dec := json.NewDecoder(strings.NewReader(text))
	var top map[string]json.RawMessage
	if err := dec.Decode(&top); err != nil || top == nil {
		return nil, refuseField("serviceBinding", bindingText)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, refuseField("serviceBinding", bindingText)
	}
	raw, ok := top["compatibleMediaTypes"]
	if !ok || len(top) != 1 {
		return nil, refuseField("serviceBinding", bindingText)
	}
	var types map[string]string
	if err := json.Unmarshal(raw, &types); err != nil || types == nil || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, refuseField("serviceBinding", bindingText)
	}
	out := make(map[string]string, len(types))
	for from, to := range types {
		target := strings.ToLower(strings.TrimSpace(to))
		if strings.TrimSpace(from) == "" || !slices.Contains(bindingTargets, target) {
			return nil, refuseField("serviceBinding", bindingText)
		}
		out[strings.TrimSpace(from)] = target
	}
	return out, nil
}

// Registration is what Build needs of md, with the source version Convert
// read.
func (md *Metadata) Registration(sourceVersion string) Registration {
	active := map[string]bool{}
	for _, o := range md.Operations {
		if o.Active {
			active[o.Name] = true
		}
	}
	return Registration{Name: md.Name, NamedCredential: md.NamedCredential, ProviderType: md.ProviderType,
		SourceVersion: sourceVersion, Active: active, ServiceBinding: md.Binding}
}

// CheckOperations refuses an operations entry that names no operation of m,
// ignoring case (assumed: the spec, "Rules").
func (md *Metadata) CheckOperations(m *Model) error {
	for _, s := range md.Operations {
		if !slices.ContainsFunc(m.Operations, func(o Operation) bool { return strings.EqualFold(o.Name, s.Name) }) {
			return refuseField("operations", fmt.Sprintf("no operation named %s in the schema", s.Name))
		}
	}
	return nil
}
