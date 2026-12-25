package platform

import (
	"strings"

	gql "salescompel/internal/graphql"
	"salescompel/internal/metadata"
)

// whereInput is one object's filter input: AND/OR plus a comparison input per
// field the caller can read. Reference fields appear under both their field
// name and their relationship name, so AccountId and Account both filter.
func (b *gqlBuilder) whereInput(o metadata.Object) *gql.InputObject {
	if in, ok := b.where[o.Name]; ok {
		return in
	}
	in := &gql.InputObject{Named: gqlTypeName(o.Name+"WhereInput", b.schema)}
	b.where[o.Name] = in
	b.schema.AddType(in)
	self := gql.NonNull(gql.Named(in))
	in.Fields = append(in.Fields,
		&gql.InputValueDef{Name: "AND", Type: gql.ListOf(self)},
		&gql.InputValueDef{Name: "OR", Type: gql.ListOf(self)},
	)
	d, err := b.described(o)
	if err != nil {
		d = o
	}
	seen := map[string]bool{"AND": true, "OR": true}
	add := func(name string, f metadata.Field) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		in.Fields = append(in.Fields, &gql.InputValueDef{Name: name, Type: gql.Named(b.types.inputFor(gqlScalarKind(f)))})
	}
	for _, f := range d.Fields {
		add(f.Name, f)
		if f.Kind().Reference() && f.RelationshipName != nil {
			add(*f.RelationshipName, f)
		}
	}
	return in
}

// orderInput is one object's ordering input: each sortable field maps to an
// order (and nulls placement).
func (b *gqlBuilder) orderInput(o metadata.Object) *gql.InputObject {
	if in, ok := b.order[o.Name]; ok {
		return in
	}
	in := &gql.InputObject{Named: gqlTypeName(o.Name+"OrderByInput", b.schema)}
	b.order[o.Name] = in
	b.schema.AddType(in)
	d, err := b.described(o)
	if err != nil {
		d = o
	}
	for _, f := range d.Fields {
		if !f.Sortable {
			continue
		}
		in.Fields = append(in.Fields, &gql.InputValueDef{Name: f.Name, Type: gql.Named(b.types.orderBy)})
	}
	return in
}

// fieldNamed resolves a filter or order key to a field: exact name first,
// then a relationship name, then case-insensitive name.
func fieldNamed(o metadata.Object, name string) (metadata.Field, bool) {
	for _, f := range o.Fields {
		if f.Name == name {
			return f, true
		}
	}
	for _, f := range o.Fields {
		if f.Kind().Reference() && f.RelationshipName != nil && *f.RelationshipName == name {
			return f, true
		}
	}
	for _, f := range o.Fields {
		if strings.EqualFold(f.Name, name) {
			return f, true
		}
	}
	return metadata.Field{}, false
}
