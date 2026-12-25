package graphql

import (
	"context"
	"errors"
	"fmt"
	"reflect"
)

// Context is the execution state handed to resolvers.
type Context struct {
	context.Context
	Schema    *Schema
	Variables map[string]any
	Fragments map[string]*FragmentDefinition
}

// CollectFields flattens a selection set against a type name the way the
// executor does: fragments expand when their condition applies, @skip and
// @include are honored, and fields with the same response key merge. The API
// layer uses it to read the selections under a field from its resolver.
func (c *Context) CollectFields(selections []Selection, typeName string) ([]*CollectedField, error) {
	ex := newExecutor(c, c.Fragments)
	return ex.collectFieldsNamed(typeName, selections)
}

// newExecutor starts one execution state.
func newExecutor(ctx *Context, fragments map[string]*FragmentDefinition) *executor {
	return &executor{ctx: ctx, fragments: fragments, usedFrags: map[string]bool{},
		fragFields: map[string][]*CollectedField{}, limit: gqlMaxCollectedNodes}
}

// gqlMaxCollectedNodes bounds one flattened selection set. Field collection
// runs again for every object instance in a page, so this ceiling is per call,
// not per request.
const gqlMaxCollectedNodes = 10000

type executor struct {
	ctx       *Context
	fragments map[string]*FragmentDefinition
	errors    []*Error
	path      []any
	usedFrags map[string]bool
	// fragFields memoizes a fragment's flattened fields per type.
	fragFields map[string][]*CollectedField
	// nodes counts the selections and merged fields of the current collect
	// call; limit is its ceiling (gqlMaxCollectedNodes unless a test lowers it).
	nodes int
	limit int
	// cycleHit records that a fragment on the current path was skipped. A
	// memo built during such a walk can be incomplete, so the memo is dropped.
	cycleHit bool
}

// Execute runs one operation of doc. operationName picks it when the document
// has several. variables are the request's JSON variable values.
func Execute(ctx context.Context, schema *Schema, doc *Document, operationName string, variables map[string]any) *Response {
	schema.ensureIntrospection()
	op, err := selectOperation(doc, operationName)
	if err != nil {
		return &Response{Errors: []*Error{{Message: err.Error()}}}
	}
	ex := newExecutor(&Context{Context: ctx, Schema: schema, Fragments: doc.Fragments}, doc.Fragments)
	vars, err := ex.coerceVariables(op, variables)
	if err != nil {
		return &Response{Errors: []*Error{{Message: err.Error()}}}
	}
	ex.ctx.Variables = vars
	if op.Type != Query {
		return &Response{Errors: []*Error{{Message: fmt.Sprintf("%s operations are not supported", op.Type)}}}
	}
	if verr := validateSelections(schema, schema.Query, op.Selections, doc); verr != nil {
		return &Response{Errors: []*Error{verr}}
	}
	data, err := ex.executeSelectionSet(schema.Query, nil, op.Selections)
	if err != nil && len(ex.errors) == 0 {
		// A failure before any field ran (collecting the root selection set):
		// report it instead of answering with neither data nor errors.
		e := &Error{Message: err.Error()}
		var coded Coded
		if errors.As(err, &coded) {
			e.Extensions = coded.Extensions()
		}
		ex.errors = append(ex.errors, e)
	}
	return &Response{Data: data, Errors: ex.errors}
}

func selectOperation(doc *Document, name string) (*Operation, error) {
	if name == "" {
		if len(doc.Operations) != 1 {
			return nil, fmt.Errorf("a document with several operations must name one")
		}
		return doc.Operations[0], nil
	}
	for _, op := range doc.Operations {
		if op.Name == name {
			return op, nil
		}
	}
	return nil, fmt.Errorf("unknown operation %q", name)
}

// resolveRef turns a written type into a schema reference.
func (s *Schema) resolveRef(n *TypeNode) (*TypeRef, error) {
	if n == nil {
		return nil, fmt.Errorf("missing type")
	}
	var ref *TypeRef
	if n.Elem != nil {
		elem, err := s.resolveRef(n.Elem)
		if err != nil {
			return nil, err
		}
		ref = ListOf(elem)
	} else {
		t := s.Type(n.Name)
		if t == nil {
			return nil, fmt.Errorf("unknown type %q", n.Name)
		}
		ref = Named(t)
	}
	if n.NonNull {
		ref = NonNull(ref)
	}
	return ref, nil
}

func (ex *executor) coerceVariables(op *Operation, provided map[string]any) (map[string]any, error) {
	out := make(map[string]any, len(op.Variables))
	for _, def := range op.Variables {
		ref, err := ex.ctx.Schema.resolveRef(def.Type)
		if err != nil {
			return nil, fmt.Errorf("variable $%s: %w", def.Name, err)
		}
		raw, ok := provided[def.Name]
		if !ok {
			if def.Default != nil {
				v, _, err := literalValue(def.Default, nil)
				if err != nil {
					return nil, fmt.Errorf("variable $%s: %w", def.Name, err)
				}
				raw, ok = v, true
			}
		}
		if !ok {
			if ref.NonNull {
				return nil, fmt.Errorf("variable $%s is required", def.Name)
			}
			continue
		}
		coerced, err := coerceInput(ref, raw)
		if err != nil {
			return nil, fmt.Errorf("variable $%s: %w", def.Name, err)
		}
		out[def.Name] = coerced
	}
	return out, nil
}

// CollectedField is one field of a flattened selection set: its response
// key, the field node, and the merged sub-selections of every occurrence.
type CollectedField struct {
	Key        string
	Field      *Field
	Selections []Selection
}

// collectFields flattens a selection set for an object type.
func (ex *executor) collectFields(object *Object, selections []Selection) ([]*CollectedField, error) {
	return ex.collectFieldsNamed(object.Name(), selections)
}

// collectFieldsNamed flattens a selection set for a named type: fragments are
// expanded when their type condition applies, @skip and @include are honored,
// and fields with the same response key merge their sub-selections.
func (ex *executor) collectFieldsNamed(typeName string, selections []Selection) ([]*CollectedField, error) {
	ex.nodes, ex.cycleHit = 0, false
	fields, err := ex.flatten(typeName, selections)
	if ex.cycleHit {
		// A memo built while a fragment was skipped may be incomplete.
		ex.fragFields = map[string][]*CollectedField{}
	}
	return fields, err
}

// charge counts one expanded selection or merged field against the call's
// ceiling, so a pathological document fails instead of running forever.
func (ex *executor) charge() error {
	ex.nodes++
	if ex.nodes > ex.limit {
		return &codedError{message: "The query is too complex", ext: map[string]any{"code": "QUERY_TOO_COMPLEX"}}
	}
	return nil
}

// flatten returns the collected fields of one selection list. A fragment's
// result is memoized per type: spreading it again merges the memo instead of
// walking its selections again.
func (ex *executor) flatten(typeName string, selections []Selection) ([]*CollectedField, error) {
	var out []*CollectedField
	index := map[string]*CollectedField{}
	merge := func(fields []*CollectedField) error {
		for _, cf := range fields {
			if err := ex.charge(); err != nil {
				return err
			}
			if existing, ok := index[cf.Key]; ok {
				existing.Selections = append(existing.Selections, cf.Selections...)
				continue
			}
			merged := &CollectedField{Key: cf.Key, Field: cf.Field, Selections: append([]Selection(nil), cf.Selections...)}
			index[cf.Key] = merged
			out = append(out, merged)
		}
		return nil
	}
	add := func(f *Field) error {
		return merge([]*CollectedField{{Key: f.ResponseKey(), Field: f, Selections: f.Selections}})
	}
	for _, sel := range selections {
		if err := ex.charge(); err != nil {
			return nil, err
		}
		switch x := sel.(type) {
		case *Field:
			skip, err := ex.skip(x.Directives)
			if err != nil {
				return nil, err
			}
			if !skip {
				if err := add(x); err != nil {
					return nil, err
				}
			}
		case *InlineFragment:
			if !ex.typeConditionApplies(typeName, x.TypeCondition) {
				continue
			}
			skip, err := ex.skip(x.Directives)
			if err != nil {
				return nil, err
			}
			if skip {
				continue
			}
			fields, err := ex.flatten(typeName, x.Selections)
			if err != nil {
				return nil, err
			}
			if err := merge(fields); err != nil {
				return nil, err
			}
		case *FragmentSpread:
			frag, ok := ex.fragments[x.Name]
			if !ok {
				return nil, fmt.Errorf("unknown fragment %q", x.Name)
			}
			if !ex.typeConditionApplies(typeName, frag.TypeCondition) {
				continue
			}
			skip, err := ex.skip(x.Directives)
			if err != nil {
				return nil, err
			}
			if skip {
				continue
			}
			if ex.usedFrags[x.Name] {
				ex.cycleHit = true
				continue
			}
			key := typeName + "\x00" + x.Name
			if fields, ok := ex.fragFields[key]; ok {
				if err := merge(fields); err != nil {
					return nil, err
				}
				continue
			}
			ex.usedFrags[x.Name] = true
			fields, err := ex.flatten(typeName, frag.Selections)
			delete(ex.usedFrags, x.Name)
			if err != nil {
				return nil, err
			}
			ex.fragFields[key] = fields
			if err := merge(fields); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

func (ex *executor) typeConditionApplies(typeName, condition string) bool {
	if condition == "" {
		return true
	}
	return condition == typeName
}

// skip reports whether a field is skipped by @skip or @include.
func (ex *executor) skip(directives []*Directive) (bool, error) {
	for _, d := range directives {
		if d.Name != "skip" && d.Name != "include" {
			continue
		}
		args, err := coerceArgument([]*InputValueDef{argDef("if", NonNull(Named(BooleanScalar)))}, d.Arguments, ex.ctx.Variables)
		if err != nil {
			return false, err
		}
		cond, _ := args["if"].(bool)
		if d.Name == "skip" && cond || d.Name == "include" && !cond {
			return true, nil
		}
	}
	return false, nil
}

func (ex *executor) executeSelectionSet(object *Object, source any, selections []Selection) (map[string]any, error) {
	fields, err := ex.collectFields(object, selections)
	if err != nil {
		return nil, err
	}
	out := make(map[string]any, len(fields))
	for _, cf := range fields {
		value, err := ex.executeField(object, source, cf)
		if err != nil {
			ex.errors = append(ex.errors, ex.fieldError(cf.Field, err))
			if fieldNonNull(object, cf.Field.Name) {
				return nil, errNull
			}
			out[cf.Key] = nil
			continue
		}
		out[cf.Key] = value
	}
	return out, nil
}

// errNull marks a non-null field failure that must bubble to its parent.
var errNull = fmt.Errorf("non-null field failed")

func fieldNonNull(object *Object, name string) bool {
	if name == "__typename" {
		return true
	}
	if f := object.Field(name); f != nil {
		return f.Type.NonNull
	}
	return false
}

func (ex *executor) executeField(object *Object, source any, cf *CollectedField) (any, error) {
	f := cf.Field
	ex.path = append(ex.path, cf.Key)
	defer func() { ex.path = ex.path[:len(ex.path)-1] }()
	if f.Name == "__typename" {
		return object.Name(), nil
	}
	def := object.Field(f.Name)
	if def == nil {
		return nil, fmt.Errorf("the field %q does not exist on %s", f.Name, object.Name())
	}
	args, err := coerceArgument(def.Args, f.Arguments, ex.ctx.Variables)
	if err != nil {
		return nil, fmt.Errorf("field %q: %w", f.Name, err)
	}
	var value any
	if def.Resolve != nil {
		value, err = def.Resolve(ex.ctx, source, args, cf.Selections)
		if err != nil {
			return nil, err
		}
	} else if row, ok := source.(map[string]any); ok {
		value = row[f.Name]
	}
	completed, err := ex.completeValue(def.Type, value, cf.Selections)
	if err != nil {
		return nil, err
	}
	return completed, nil
}

func (ex *executor) completeValue(ref *TypeRef, value any, selections []Selection) (any, error) {
	if ref.NonNull {
		v, err := ex.completeValue(ref.nullable(), value, selections)
		if err != nil {
			return nil, err
		}
		if v == nil {
			return nil, fmt.Errorf("expected a non-null value")
		}
		return v, nil
	}
	if value == nil {
		return nil, nil
	}
	if ref.Elem != nil {
		var items []any
		rv := reflect.ValueOf(value)
		if rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
			items = make([]any, rv.Len())
			for i := range items {
				items[i] = rv.Index(i).Interface()
			}
		} else {
			items = []any{value}
		}
		out := make([]any, len(items))
		for i, item := range items {
			ex.path = append(ex.path, i)
			v, err := ex.completeValue(ref.Elem, item, selections)
			ex.path = ex.path[:len(ex.path)-1]
			if err != nil {
				return nil, err
			}
			out[i] = v
		}
		return out, nil
	}
	switch t := ref.Named.(type) {
	case *Scalar:
		return t.Serialize(value), nil
	case *Enum:
		name, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("%s cannot represent %v", t.Name(), value)
		}
		for _, v := range t.Values {
			if v.Name == name {
				return name, nil
			}
		}
		return nil, fmt.Errorf("%s has no value %q", t.Name(), name)
	case *Object:
		return ex.executeSelectionSet(t, value, selections)
	}
	return nil, fmt.Errorf("cannot complete %s", ref.String())
}

func (ex *executor) fieldError(f *Field, err error) *Error {
	e := &Error{Message: err.Error(), Locations: []Location{{Line: f.Pos.Line, Column: f.Pos.Column}}}
	var coded Coded
	if errors.As(err, &coded) {
		e.Extensions = coded.Extensions()
	}
	e.Path = append(e.Path, ex.path...)
	return e
}

// codedError is an engine error carrying GraphQL extensions such as a
// Salesforce error code; the executor copies them into the response error.
type codedError struct {
	message string
	ext     map[string]any
}

func (e *codedError) Error() string              { return e.message }
func (e *codedError) Extensions() map[string]any { return e.ext }
