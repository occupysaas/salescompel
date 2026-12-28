package extsvc

import (
	"errors"
	"net/url"
	"sort"
	"strings"

	"salescompel/internal/openapi"
)

// Registration is what Build needs of an External Service registration.
type Registration struct {
	Name, NamedCredential, ProviderType string
	// SourceVersion is the version of the source document as Convert read
	// it (Result.SourceVersion): one starting with "2." applies S10's 2.0
	// default rule, anything else the 3.0 rule.
	SourceVersion string
	// Active holds the active operations by name, matched ignoring case;
	// an operation it doesn't name is inactive.
	Active map[string]bool
	// ServiceBinding maps a media type of the document to the one it is sent
	// and read as (compatibleMediaTypes, S1, S9).
	ServiceBinding map[string]string
}

// Model is what a registration offers flows: its operations and their
// Apex-defined types.
type Model struct {
	Operations []Operation
	Types      map[string]*Type
	// Server is the path of the first server URL, without a trailing "/";
	// "" when there is none.
	Server string
	// Properties counts the fields of every type, a map field as one (S4).
	Properties int
	// ProviderType is the registration's provider type: MapResponse faults
	// every status of 300 or more of a SchemaInferred one (S14).
	ProviderType string
	// Warnings name the places the model leaves out.
	Warnings []openapi.Note
}

// Operation is one invocable action.
type Operation struct {
	Name, Method, Path string
	// Label is the operationId as the document gives it, empty when it gives
	// none: for an HTTP Callout, its action label (Name encodes it).
	Label   string
	Inputs  []Param
	Outputs []Output
	Active  bool

	// RequestMedia and ResponseMedia are the media types of the request body
	// and of the responses, mapped by the service binding.
	RequestMedia, ResponseMedia []string
	// RequestMediaSource and ResponseMediaSource are the document's own media
	// types, parallel to RequestMedia and ResponseMedia: the headers name
	// them (S1).
	RequestMediaSource, ResponseMediaSource []string
}

// Param is one input of an operation.
type Param struct {
	// Name is the wire name, FlowName the encoded name (S8); the request
	// body is "body".
	Name, FlowName string
	// In is path, query, header, body or form.
	In       string
	Type     DataType
	Required bool
	// Default is a string, a *big.Rat, a bool or nil (S10).
	Default any
	// Style and Explode say how a path, query, header or form value is
	// written (OpenAPI 3 "style" and "explode"; a form input's from its
	// media type's "encoding"). An empty Style means the default of In: form
	// with explode for query and form, simple without explode otherwise.
	Style   string
	Explode bool
}

// Output is one output of an operation: responseCode, a status, a range
// such as 2XX, or default (S6).
type Output struct {
	Name string
	Type DataType
}

// methods are the HTTP methods that become operations (S5).
var methods = map[string]string{
	"get": "GET", "put": "PUT", "post": "POST", "delete": "DELETE", "patch": "PATCH",
}

// otherMethods are the other operations of a path item, ignored with a
// warning (assumed).
var otherMethods = map[string]bool{"head": true, "options": true, "trace": true}

// warningTexts holds the text of each warning code of the model.
var warningTexts = map[string]string{
	"method":                "Only GET, PATCH, PUT, POST and DELETE operations can be used; this one is left out.",
	"additional-properties": "additionalProperties without a type is ignored.",
}

// builder builds one model.
type builder struct {
	reg      Registration
	root     *node
	res      *openapi.Resolver
	m        *Model
	blockers []openapi.Blocker
	v2       bool
	active   map[string]bool
	binding  [][2]string
	visiting map[*node]bool
	// named holds the name of each entry of components/schemas.
	named map[*node]string
	// owners holds the schema of each type name, in lower case; clashed the
	// schemas blocked for a name another schema owns.
	owners  map[string]*node
	clashed map[*node]bool
	// inputs holds the flow names, in lower case, of the inputs of the
	// operation being built.
	inputs map[string]bool
	// budget bounds the schemas dataType visits, so a damaged document whose
	// references fan out can't cost more than a multiple of its size.
	budget    int
	exhausted bool
}

// errComplex is the error of a document whose schemas cost more than the
// budget to type. Convert never writes one: its reference check refuses the
// loops that could.
var errComplex = errors.New("extsvc: the document's schemas refer to each other too often")

// Build returns the model of doc, the canonical 3.2 JSON of openapi.Convert,
// registered as reg, and the places it blocks: operation names equal
// ignoring case (operation-name), type names over 255 characters
// (type-name-length), type names of two schemas equal ignoring case
// (type-name), and properties of one object (property-name) or inputs of one
// operation (input-name) whose flow names are equal ignoring case. A document that is not a JSON object is an error.
func Build(reg Registration, doc []byte) (*Model, []openapi.Blocker, error) {
	root, nodes, err := decode(doc)
	if err != nil {
		return nil, nil, err
	}
	b := &builder{
		reg:      reg,
		root:     root,
		res:      openapi.NewResolver(root),
		m:        &Model{Types: make(map[string]*Type), ProviderType: reg.ProviderType},
		v2:       strings.HasPrefix(reg.SourceVersion, "2."),
		active:   make(map[string]bool),
		visiting: make(map[*node]bool),
		named:    make(map[*node]string),
		owners:   make(map[string]*node),
		clashed:  make(map[*node]bool),
		budget:   64*nodes + 1<<16,
	}
	for name, on := range reg.Active {
		if on {
			b.active[strings.ToLower(name)] = true
		}
	}
	keys := make([]string, 0, len(reg.ServiceBinding))
	for k := range reg.ServiceBinding {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		b.binding = append(b.binding, [2]string{mediaBase(k), reg.ServiceBinding[k]})
	}
	b.m.Server = serverPath(root)
	schemas := get(get(root, "components"), "schemas")
	if isMap(schemas) {
		for i, x := range schemas.Keys {
			if _, ok := b.named[schemas.Values[i]]; !ok {
				b.named[schemas.Values[i]] = x
			}
		}
		for i, x := range schemas.Keys {
			if s := schemas.Values[i]; isMap(s) && schemaType(s) == "object" {
				b.namedType(x, s)
			}
		}
	}
	b.operations()
	if b.exhausted {
		return nil, nil, errComplex
	}
	for _, ty := range b.m.Types {
		b.m.Properties += len(ty.Fields)
		if ty.Map != nil {
			b.m.Properties++
		}
	}
	return b.m, b.blockers, nil
}

// block adds a blocker at n.
func (b *builder) block(code openapi.Code, n *node) {
	b.blockers = append(b.blockers, openapi.Blocker{Code: code, Pointer: pointer(n), Document: true})
}

// warn adds a warning at n.
func (b *builder) warn(code string, n *node) {
	b.m.Warnings = append(b.m.Warnings, openapi.Note{
		Code: code, Pointer: pointer(n), Text: warningTexts[code], Document: true,
	})
}

// serverPath returns the path of the first server URL without a trailing
// "/": the Named Credential's URL is followed by it (S12).
func serverPath(root *node) string {
	servers := get(root, "servers")
	if !isArray(servers) || len(servers.Items) == 0 {
		return ""
	}
	raw, ok := str(servers.Items[0], "url")
	if !ok {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.TrimRight(u.EscapedPath(), "/")
}

// mediaBase returns a media type's type and subtype in lower case.
func mediaBase(mt string) string {
	mt, _, _ = strings.Cut(mt, ";")
	return strings.ToLower(strings.TrimSpace(mt))
}

// mapMedia returns the media type the service binding maps mt to, else mt.
func (b *builder) mapMedia(mt string) string {
	base := mediaBase(mt)
	for _, pair := range b.binding {
		if pair[0] == base {
			return pair[1]
		}
	}
	return mt
}

// operations adds the operations of every path item, in document order.
func (b *builder) operations() {
	paths := get(b.root, "paths")
	if !isMap(paths) {
		return
	}
	seen := make(map[string]bool)
	for i, path := range paths.Keys {
		item := paths.Values[i]
		if ref, ok := str(item, "$ref"); ok {
			item = b.res.Resolve(ref)
		}
		if !isMap(item) {
			continue
		}
		for j, key := range item.Keys {
			opNode := item.Values[j]
			if otherMethods[key] {
				b.warn("method", opNode)
				continue
			}
			method, ok := methods[key]
			if !ok || !isMap(opNode) {
				continue
			}
			name := operationName(opNode, method, path)
			lower := strings.ToLower(name)
			if seen[lower] {
				b.block(openapi.CodeOperationName, opNode)
				continue
			}
			seen[lower] = true
			b.m.Operations = append(b.m.Operations, b.operation(item, opNode, name, method, path))
		}
	}
}

// operation builds one operation.
func (b *builder) operation(item, opNode *node, name, method, path string) Operation {
	o := Operation{Name: name, Method: method, Path: path, Active: b.active[strings.ToLower(name)]}
	if id, ok := str(opNode, "operationId"); ok {
		o.Label = id
	}
	b.inputs = make(map[string]bool)
	o.Inputs = b.parameters(item, opNode, name)
	b.requestBody(&o, opNode)
	b.responses(&o, opNode)
	return o
}
