package platform

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"salescompel/internal/extsvc"
	"salescompel/internal/mdapi"
	"salescompel/internal/openapi"
)

// Building and checking a registration from a Setup body. The body becomes
// the ExternalServiceRegistration file a deploy would hold; it is parsed by
// extsvc.ParseMetadata and its schema converted and modelled here, with no
// transaction open for a write, so a refusal comes before anything is
// queued. Messages hold codes, JSON pointers and names only.

const (
	msgSchemaOrCallout = "Give schema or httpCallout, not both."
	msgCalloutOnly     = "This registration is an HTTP Callout: change it with httpCallout."
	msgNotCallout      = "Only an HTTP Callout registration takes httpCallout."
	msgServiceRename   = "An External Service cannot be renamed"
)

// externalServiceConvertHook, when set, runs once per conversion, after
// Convert and before Build. Tests use it to look at the connections held.
var externalServiceConvertHook func()

// externalServiceLimits are the counts validate checks (D105-10); tests
// lower them. A write leaves the counts to the deploy.
var externalServiceLimits = extsvc.DefaultLimits()

// serviceIssue is one reason a schema is not taken.
type serviceIssue struct {
	Code    string `json:"code"`
	Pointer string `json:"pointer"`
	Message string `json:"message"`
}

// serviceFile is a registration file built from a body and parsed. With
// inherit set, its operations are those of the new model, active as in
// inherit by name ignoring case (inheritOperations adds them).
type serviceFile struct {
	node    *mdapi.Node
	md      *extsvc.Metadata
	inherit *extsvc.Stored
}

// serviceName is the name a write saves under: the body's on POST; on PATCH
// the body's when it is the path's in another case, else "" (the stored
// one). Another name is a rename, which is refused.
func serviceName(pathName string, body *string) (string, error) {
	switch {
	case pathName == "" && body == nil:
		return "", nil
	case pathName == "":
		return *body, nil
	case body != nil && extsvc.FoldName(*body) != extsvc.FoldName(pathName):
		return "", invalid("FIELD_INTEGRITY_EXCEPTION", msgServiceRename)
	case body != nil:
		return *body, nil
	}
	return "", nil
}

func operationNode(name string, active bool) *mdapi.Node {
	return &mdapi.Node{Name: "operations", Children: []*mdapi.Node{textNode("name", name), textNode("active", boolText(active))}}
}

// calloutForm is the form of c for the registration service.
func calloutForm(service, named string, c *calloutBody) extsvc.CalloutForm {
	f := extsvc.CalloutForm{Service: service, Label: c.Label, NamedCredential: named, Method: c.Method, Path: c.Path,
		ResponseSample: []byte(c.ResponseSample), Overrides: c.Overrides}
	if c.RequestSample != nil {
		f.RequestSample = []byte(*c.RequestSample)
	}
	for _, q := range c.Query {
		f.Query = append(f.Query, extsvc.QueryParam{Name: q.Name, Type: q.Type, Required: q.Required})
	}
	return f
}

// serviceMetadata builds the file of b for the registration name. With
// stored set (an update) a field b omits takes the stored value, and the
// operations b omits keep their stored active flags. An HTTP Callout's
// schema is inferred (SchemaInferred); a schema is Custom on create. A
// refusal is an *APIError, an *extsvc.InferError or an *extsvc.MetadataError.
func serviceMetadata(name string, b *serviceBody, stored *extsvc.Stored) (*serviceFile, error) {
	if b.Schema != nil && b.HTTPCallout != nil {
		return nil, invalid("FIELD_INTEGRITY_EXCEPTION", msgSchemaOrCallout)
	}
	if stored != nil {
		inferred := stored.ProviderType == extsvc.ProviderSchemaInferred
		if b.Schema != nil && inferred {
			return nil, invalid("FIELD_INTEGRITY_EXCEPTION", msgCalloutOnly)
		}
		if b.HTTPCallout != nil && !inferred {
			return nil, invalid("FIELD_INTEGRITY_EXCEPTION", msgNotCallout)
		}
	}
	root := &mdapi.Node{Name: extsvc.MetadataType}
	add := func(element string, v *string, keep func(*extsvc.Stored) string) {
		switch {
		case v != nil:
			root.Children = append(root.Children, textNode(element, *v))
		case stored != nil && keep(stored) != "":
			root.Children = append(root.Children, textNode(element, keep(stored)))
		}
	}
	add("label", b.Label, func(s *extsvc.Stored) string { return s.Label })
	add("description", b.Description, func(s *extsvc.Stored) string { return s.Description })
	add("namedCredentialReference", b.NamedCredential, func(s *extsvc.Stored) string { return s.NamedCredential })
	named := ""
	if b.NamedCredential != nil {
		named = *b.NamedCredential
	} else if stored != nil {
		named = stored.NamedCredential
	}
	var schema, provider string
	switch {
	case b.HTTPCallout != nil:
		doc, err := extsvc.Infer(calloutForm(name, strings.TrimSpace(named), b.HTTPCallout))
		if err != nil {
			return nil, err
		}
		schema, provider = string(doc), extsvc.ProviderSchemaInferred
	case b.Schema != nil:
		schema, provider = *b.Schema, extsvc.ProviderCustom
		if stored != nil {
			provider = stored.ProviderType
		}
	case stored != nil:
		schema, provider = string(stored.Source), stored.ProviderType
	}
	if provider != "" {
		root.Children = append(root.Children, textNode("schema", schema), textNode("schemaType", "OpenApi"),
			textNode("registrationProviderType", provider))
	}
	add("serviceBinding", b.ServiceBinding, func(s *extsvc.Stored) string { return s.ServiceBinding })
	add("status", b.Status, func(s *extsvc.Stored) string { return s.Status })
	if stored != nil {
		root.Children = append(root.Children, textNode("systemVersion", strconv.Itoa(stored.SystemVersion)))
		keys := make([]string, 0, len(stored.StoredFields))
		for k := range stored.StoredFields {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			root.Children = append(root.Children, textNode(k, stored.StoredFields[k]))
		}
	}
	f := &serviceFile{node: root}
	switch {
	case b.Operations != nil:
		for _, o := range b.Operations {
			root.Children = append(root.Children, operationNode(o.Name, o.Active))
		}
	case b.HTTPCallout != nil:
		root.Children = append(root.Children, operationNode(extsvc.CalloutOperationName(b.HTTPCallout.Label), true))
	case stored != nil:
		f.inherit = stored
	}
	md, err := extsvc.ParseMetadata(name, root)
	if err != nil {
		return nil, err
	}
	f.md = md
	return f, nil
}

// inheritOperations lists every operation of model in the file, active as
// the stored row had it (by name, ignoring case), and sets the model's
// flags to match. An operation the model no longer has is dropped.
func (f *serviceFile) inheritOperations(model *extsvc.Model) {
	if f.inherit == nil {
		return
	}
	for i := range model.Operations {
		o := &model.Operations[i]
		o.Active = slices.ContainsFunc(f.inherit.Operations, func(s extsvc.OperationSetting) bool {
			return s.Active && strings.EqualFold(s.Name, o.Name)
		})
		f.md.Operations = append(f.md.Operations, extsvc.OperationSetting{Name: o.Name, Active: o.Active})
		f.node.Children = append(f.node.Children, operationNode(o.Name, o.Active))
	}
	f.inherit = nil
}

// pointerText names a JSON pointer for a message; the root is named.
func pointerText(pointer string) string {
	if pointer == "" {
		return "the document root"
	}
	return pointer
}

func blockerIssue(b openapi.Blocker) serviceIssue {
	where := "of the schema"
	if b.Document {
		where = "of the converted document"
	}
	return serviceIssue{Code: string(b.Code), Pointer: b.Pointer, Message: fmt.Sprintf("%s at %s %s", b.Code, pointerText(b.Pointer), where)}
}

// convertSetupService converts md's schema, models it and checks its
// operations entries, returning every issue. The result and the model are
// returned when they were made, also with issues, for validate to show.
func convertSetupService(md *extsvc.Metadata) (*openapi.Result, *extsvc.Model, []serviceIssue) {
	res, err := openapi.Convert(md.Schema, openapi.Options{ServiceBinding: md.Binding})
	if err != nil {
		var oe *openapi.Error
		if errors.As(err, &oe) {
			return nil, nil, []serviceIssue{{Code: string(oe.Code), Pointer: oe.Pointer, Message: fmt.Sprintf("%s at %s", oe.Code, pointerText(oe.Pointer))}}
		}
		return nil, nil, []serviceIssue{{Code: "schema", Message: "the schema could not be read"}}
	}
	if externalServiceConvertHook != nil {
		externalServiceConvertHook()
	}
	var issues []serviceIssue
	for _, b := range res.Blockers {
		issues = append(issues, blockerIssue(b))
	}
	model, blockers, err := extsvc.Build(md.Registration(res.SourceVersion), res.Document)
	if err != nil {
		return res, nil, append(issues, serviceIssue{Code: "model", Message: "the converted document could not be modelled"})
	}
	for _, b := range blockers {
		issues = append(issues, blockerIssue(b))
	}
	if len(issues) == 0 {
		if err := md.CheckOperations(model); err != nil {
			issues = append(issues, serviceIssue{Code: "field", Pointer: "operations", Message: err.Error()})
		}
	}
	return res, model, issues
}

// issuesRefusal is the 400 of a write whose schema has issues: the first,
// with the count of the others. An operations entry's message names its
// field already.
func issuesRefusal(issues []serviceIssue) error {
	text := issues[0].Message
	if issues[0].Code != "field" {
		text = "In field: schema - " + text
	}
	if n := len(issues) - 1; n > 0 {
		text += fmt.Sprintf(" (and %d more)", n)
	}
	return invalid("FIELD_INTEGRITY_EXCEPTION", text)
}

// serviceRefusal turns a refusal of serviceMetadata into the 400 of a write.
func serviceRefusal(err error) error {
	var me *extsvc.MetadataError
	if errors.As(err, &me) {
		return invalid("FIELD_INTEGRITY_EXCEPTION", me.Error())
	}
	var ie *extsvc.InferError
	if errors.As(err, &ie) {
		return invalid("FIELD_INTEGRITY_EXCEPTION", "In field: httpCallout - "+ie.Code+" at "+ie.Pointer)
	}
	return err
}

// metadataIssue is a refusal of serviceMetadata as a validate error; false
// for an error that is none of its refusals.
func metadataIssue(err error) (serviceIssue, bool) {
	var me *extsvc.MetadataError
	if errors.As(err, &me) {
		return serviceIssue{Code: "field", Pointer: me.Field, Message: me.Error()}, true
	}
	var ie *extsvc.InferError
	if errors.As(err, &ie) {
		return serviceIssue{Code: ie.Code, Pointer: ie.Pointer, Message: ie.Code + " at " + ie.Pointer}, true
	}
	var api *APIError
	if errors.As(err, &api) && api.Status == 400 {
		return serviceIssue{Code: "field", Message: api.Message}, true
	}
	return serviceIssue{}, false
}

// mediaTypes lists, sorted and once each, the media types that media-type
// blockers name: the last segment of their pointers, unescaped.
func mediaTypes(blockers []openapi.Blocker) []string {
	out := []string{}
	for _, b := range blockers {
		if b.Code != openapi.CodeMediaType {
			continue
		}
		last := b.Pointer[strings.LastIndexByte(b.Pointer, '/')+1:]
		last = strings.ReplaceAll(strings.ReplaceAll(last, "~1", "/"), "~0", "~")
		if !slices.Contains(out, last) {
			out = append(out, last)
		}
	}
	sort.Strings(out)
	return out
}
