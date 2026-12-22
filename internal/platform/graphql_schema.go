package platform

import (
	"strings"

	gql "salescompel/internal/graphql"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

// gqlAPIVersion is the one version the candidate serves, in GraphQL too.
const gqlAPIVersion = "65.0"

// gqlMaxPageSize bounds one connection page; gqlDefaultPageSize is the page
// when the caller gives no first argument.
const (
	gqlMaxPageSize     = 2000
	gqlDefaultPageSize = 10
	gqlMaxFieldDepth   = 5
	gqlMaxSelections   = 500
	// gqlMaxRecordQueries bounds the SOQL statements of one GraphQL request:
	// every top-level connection page, child subquery and aggregate counts.
	// It is assumed (no Salesforce page states it, G101-14).
	gqlMaxRecordQueries = 20
)

// gqlBuilder assembles one request's uiapi schema from the caller's catalog.
// The schema is built per request: it is already filtered to what the caller
// can read, so it needs no cross-user cache.
type gqlBuilder struct {
	store     *Store
	account   Principal
	schema    *gql.Schema
	types     *gqlTypes
	nodes     map[string]*gql.Object
	conns     map[string]*gql.Object
	edges     map[string]*gql.Object
	where     map[string]*gql.InputObject
	order     map[string]*gql.InputObject
	agg       map[string]*gql.Object
	describes map[string]Object
	// queries counts the SOQL statements this request has compiled, across
	// every connection, child subquery and aggregate.
	queries int
}

// newGraphQLSchema builds the uiapi schema the caller can use: only objects
// they can read, and only fields their field-level security allows.
func newGraphQLSchema(s *Store, p Principal) *gql.Schema {
	return newGraphQLBuilder(s, p).build()
}

// newGraphQLBuilder starts a schema builder for one request.
func newGraphQLBuilder(s *Store, p Principal) *gqlBuilder {
	schema := gql.NewSchema()
	types := newGQLTypes()
	types.add(schema)
	return &gqlBuilder{
		store: s, account: p, schema: schema, types: types,
		nodes: map[string]*gql.Object{}, conns: map[string]*gql.Object{},
		edges: map[string]*gql.Object{}, where: map[string]*gql.InputObject{},
		order: map[string]*gql.InputObject{}, agg: map[string]*gql.Object{},
		describes: map[string]Object{},
	}
}

// build assembles the uiapi schema.
func (b *gqlBuilder) build() *gql.Schema {
	p, schema := b.account, b.schema
	ui := &gql.Object{Named: "UIApi"}
	recordQuery := &gql.Object{Named: "RecordQuery"}
	apiInfo := &gql.Object{Named: "Api"}
	schema.AddType(ui)
	schema.AddType(recordQuery)
	schema.AddType(apiInfo)

	// Create every node shell before filling any of them: relationships are
	// cyclic (Account to Contact and back).
	for _, o := range p.Catalog.Objects {
		if records.Readable(p, o.Name) {
			b.nodeType(o)
		}
	}
	for _, o := range p.Catalog.Objects {
		if _, ok := b.nodes[o.Name]; !ok {
			continue
		}
		recordQuery.AddField(&gql.FieldDef{
			Name:    o.Name,
			Type:    gql.Named(b.connection(o)),
			Args:    b.connectionArgs(o),
			Resolve: b.connectionResolver(o),
		})
	}

	apiInfo.Fields = []*gql.FieldDef{
		{Name: "versions", Type: gql.NonNull(gql.ListOf(gql.NonNull(gql.Named(gql.StringScalar)))),
			Resolve: func(*gql.Context, any, map[string]any, []gql.Selection) (any, error) {
				return []any{gqlAPIVersion}, nil
			}},
		{Name: "version", Type: gql.NonNull(gql.Named(gql.StringScalar)),
			Resolve: func(*gql.Context, any, map[string]any, []gql.Selection) (any, error) {
				return gqlAPIVersion, nil
			}},
	}
	ui.AddField(&gql.FieldDef{Name: "api", Type: gql.NonNull(gql.Named(apiInfo)),
		Resolve: func(*gql.Context, any, map[string]any, []gql.Selection) (any, error) {
			return struct{}{}, nil
		}})
	ui.AddField(&gql.FieldDef{Name: "query", Type: gql.NonNull(gql.Named(recordQuery)),
		Resolve: func(*gql.Context, any, map[string]any, []gql.Selection) (any, error) {
			return nil, nil
		}})
	b.addObjectInfo(ui)

	root := &gql.Object{Named: "Query"}
	root.AddField(&gql.FieldDef{Name: "uiapi", Type: gql.NonNull(gql.Named(ui)),
		Resolve: func(*gql.Context, any, map[string]any, []gql.Selection) (any, error) {
			return struct{}{}, nil
		}})
	schema.SetQuery(root)
	return schema
}

// described returns the caller's describe of an object, cached for the request.
func (b *gqlBuilder) described(o metadata.Object) (Object, error) {
	if d, ok := b.describes[o.Name]; ok {
		return d, nil
	}
	d, err := records.Describe(b.account, o.Name)
	if err != nil {
		return Object{}, err
	}
	b.describes[o.Name] = d
	return d, nil
}

// nodeType is the record type of one object, created once and filled once.
func (b *gqlBuilder) nodeType(o metadata.Object) *gql.Object {
	if n, ok := b.nodes[o.Name]; ok {
		return n
	}
	d, err := b.described(o)
	if err != nil {
		d = o
	}
	node := &gql.Object{Named: gqlTypeName(o.Name, b.schema)}
	b.nodes[o.Name] = node
	b.schema.AddType(node)

	for _, f := range d.Fields {
		if f.Compound() {
			continue // no column of its own; the components are described instead
		}
		if f.Kind().Reference() {
			rel := f.Name
			if f.RelationshipName != nil && *f.RelationshipName != "" {
				rel = *f.RelationshipName
			}
			if len(f.ReferenceTo) == 0 {
				continue
			}
			target, lookupErr := b.account.Catalog.Object(f.ReferenceTo[0])
			if lookupErr != nil || !records.Readable(b.account, target.Name) {
				continue
			}
			relName := rel
			node.AddField(&gql.FieldDef{Name: relName, Type: gql.Named(b.nodeType(target)),
				Resolve: func(_ *gql.Context, src any, _ map[string]any, _ []gql.Selection) (any, error) {
					row, _ := src.(map[string]any)
					return row[relName], nil
				}})
			continue
		}
		valueType := gql.Named(b.types.valueFor(gqlScalarKind(f)))
		if f.Name == "Id" {
			valueType = gql.Named(gql.IDScalar)
		}
		name := f.Name
		node.AddField(&gql.FieldDef{Name: name, Type: valueType,
			Resolve: func(_ *gql.Context, src any, _ map[string]any, _ []gql.Selection) (any, error) {
				row, _ := src.(map[string]any)
				return row[name], nil
			}})
	}
	for _, rel := range d.ChildRelationships {
		if rel.RelationshipName == "" {
			continue
		}
		child, lookupErr := b.account.Catalog.Object(rel.ChildSObject)
		if lookupErr != nil || !records.Readable(b.account, child.Name) {
			continue
		}
		relationship := rel
		node.AddField(&gql.FieldDef{Name: rel.RelationshipName, Type: gql.Named(b.connection(child)),
			Args:    b.connectionArgs(child),
			Resolve: b.childConnectionResolver(relationship)})
	}
	return node
}

// gqlScalarKind buckets a field's describe type for the value wrapper.
func gqlScalarKind(f metadata.Field) string {
	switch f.Type {
	case "id", "reference":
		return "id"
	case "int":
		return "int"
	case "double", "currency", "percent":
		return "double"
	case "boolean":
		return "boolean"
	case "date":
		return "date"
	case "datetime":
		return "datetime"
	}
	if f.Kind().Reference() {
		return "reference"
	}
	return "string"
}

// gqlTypeName keeps a catalog name usable as a GraphQL type name.
func gqlTypeName(name string, schema *gql.Schema) string {
	if schema.Type(name) == nil && !strings.HasPrefix(name, "__") {
		return name
	}
	return "O_" + strings.TrimLeft(name, "_")
}

// connection is the page type of one object.
func (b *gqlBuilder) connection(o metadata.Object) *gql.Object {
	if c, ok := b.conns[o.Name]; ok {
		return c
	}
	conn := &gql.Object{Named: gqlTypeName(o.Name+"Connection", b.schema)}
	b.conns[o.Name] = conn
	b.schema.AddType(conn)
	edge := &gql.Object{Named: gqlTypeName(o.Name+"Edge", b.schema)}
	b.edges[o.Name] = edge
	b.schema.AddType(edge)
	node := b.nodeType(o)
	edge.AddField(&gql.FieldDef{Name: "node", Type: gql.NonNull(gql.Named(node)),
		Resolve: func(_ *gql.Context, src any, _ map[string]any, _ []gql.Selection) (any, error) {
			return src.(*gqlEdge).node, nil
		}})
	edge.AddField(&gql.FieldDef{Name: "cursor", Type: gql.NonNull(gql.Named(gql.StringScalar)),
		Resolve: func(_ *gql.Context, src any, _ map[string]any, _ []gql.Selection) (any, error) {
			return src.(*gqlEdge).cursor, nil
		}})
	conn.AddField(&gql.FieldDef{Name: "edges", Type: gql.NonNull(gql.ListOf(gql.NonNull(gql.Named(edge)))),
		Resolve: func(_ *gql.Context, src any, _ map[string]any, _ []gql.Selection) (any, error) {
			c := src.(*gqlConnection)
			out := make([]any, len(c.rows))
			for i, row := range c.rows {
				out[i] = &gqlEdge{node: row, cursor: gqlCursor(c.start + i + 1)}
			}
			return out, nil
		}})
	conn.AddField(&gql.FieldDef{Name: "pageInfo", Type: gql.NonNull(gql.Named(b.types.pageInfo)),
		Resolve: func(_ *gql.Context, src any, _ map[string]any, _ []gql.Selection) (any, error) {
			return src.(*gqlConnection), nil
		}})
	conn.AddField(&gql.FieldDef{Name: "totalCount", Type: gql.Named(gql.IntScalar),
		Resolve: func(_ *gql.Context, src any, _ map[string]any, _ []gql.Selection) (any, error) {
			c := src.(*gqlConnection)
			if c.total == nil {
				return nil, nil
			}
			return *c.total, nil
		}})
	conn.AddField(&gql.FieldDef{Name: "aggregate", Type: gql.Named(b.aggregateType(o)),
		Resolve: func(_ *gql.Context, src any, _ map[string]any, _ []gql.Selection) (any, error) {
			return src.(*gqlConnection).aggregate, nil
		}})
	b.types.pageInfo.Fields[0].Resolve = func(_ *gql.Context, src any, _ map[string]any, _ []gql.Selection) (any, error) {
		return src.(*gqlConnection).hasNext, nil
	}
	b.types.pageInfo.Fields[1].Resolve = func(_ *gql.Context, src any, _ map[string]any, _ []gql.Selection) (any, error) {
		return src.(*gqlConnection).start > 0, nil
	}
	b.types.pageInfo.Fields[2].Resolve = func(_ *gql.Context, src any, _ map[string]any, _ []gql.Selection) (any, error) {
		c := src.(*gqlConnection)
		if len(c.rows) == 0 {
			return nil, nil
		}
		return gqlCursor(c.start + 1), nil
	}
	b.types.pageInfo.Fields[3].Resolve = func(_ *gql.Context, src any, _ map[string]any, _ []gql.Selection) (any, error) {
		c := src.(*gqlConnection)
		if len(c.rows) == 0 {
			return nil, nil
		}
		return gqlCursor(c.start + len(c.rows)), nil
	}
	return conn
}

// aggregateType is the per-object aggregate shape: a count plus sum, average,
// minimum and maximum for each numeric field.
func (b *gqlBuilder) aggregateType(o metadata.Object) *gql.Object {
	if a, ok := b.agg[o.Name]; ok {
		return a
	}
	agg := &gql.Object{Named: gqlTypeName(o.Name+"Aggregate", b.schema)}
	b.agg[o.Name] = agg
	b.schema.AddType(agg)
	agg.AddField(&gql.FieldDef{Name: "count", Type: gql.Named(b.types.countAggregate)})
	d, err := b.described(o)
	if err != nil {
		return agg
	}
	for _, f := range d.Fields {
		if f.Type != "double" && f.Type != "currency" && f.Type != "percent" && f.Type != "int" {
			continue
		}
		agg.AddField(&gql.FieldDef{Name: f.Name, Type: gql.Named(b.types.doubleAggregate)})
	}
	return agg
}

// connectionArgs is the argument list every record connection takes.
func (b *gqlBuilder) connectionArgs(o metadata.Object) []*gql.InputValueDef {
	return []*gql.InputValueDef{
		{Name: "first", Type: gql.Named(gql.IntScalar)},
		{Name: "after", Type: gql.Named(gql.StringScalar)},
		{Name: "where", Type: gql.Named(b.whereInput(o))},
		{Name: "orderBy", Type: gql.ListOf(gql.NonNull(gql.Named(b.orderInput(o))))},
	}
}
