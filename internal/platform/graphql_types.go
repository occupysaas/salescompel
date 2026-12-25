package platform

import (
	gql "salescompel/internal/graphql"
)

// gqlTypes holds the GraphQL types every SalesCompel uiapi schema shares:
// field-value wrappers, filter inputs, ordering enums and paging info. They are
// built once per request schema and reused by every object type.
type gqlTypes struct {
	stringValue   *gql.Object
	intValue      *gql.Object
	doubleValue   *gql.Object
	booleanValue  *gql.Object
	dateValue     *gql.Object
	dateTimeValue *gql.Object
	idValue       *gql.Object

	stringInput   *gql.InputObject
	doubleInput   *gql.InputObject
	booleanInput  *gql.InputObject
	dateInput     *gql.InputObject
	dateTimeInput *gql.InputObject
	idInput       *gql.InputObject

	orderBy   *gql.InputObject
	orderEnum *gql.Enum
	nullsEnum *gql.Enum

	pageInfo        *gql.Object
	countAggregate  *gql.Object
	doubleAggregate *gql.Object
}

// gqlFieldValueType maps a field to the value wrapper its selection uses.
func (t *gqlTypes) valueFor(kind string) *gql.Object {
	switch kind {
	case "id":
		return t.idValue
	case "double", "currency", "percent":
		return t.doubleValue
	case "int":
		return t.intValue
	case "boolean":
		return t.booleanValue
	case "date":
		return t.dateValue
	case "datetime":
		return t.dateTimeValue
	}
	return t.stringValue
}

// gqlInputFor maps a field's describe type to its filter input.
func (t *gqlTypes) inputFor(kind string) *gql.InputObject {
	switch kind {
	case "id", "reference":
		return t.idInput
	case "double", "currency", "percent", "int":
		return t.doubleInput
	case "boolean":
		return t.booleanInput
	case "date":
		return t.dateInput
	case "datetime":
		return t.dateTimeInput
	}
	return t.stringInput
}

// gqlInputArgs builds a comparison input: eq/ne always, then the range and set
// operators when ordered is set.
func gqlComparisonInput(name string, scalar *gql.Scalar, ordered bool) *gql.InputObject {
	field := func(n string, ref *gql.TypeRef) *gql.InputValueDef {
		return &gql.InputValueDef{Name: n, Type: ref}
	}
	list := func() *gql.TypeRef { return gql.ListOf(gql.NonNull(gql.Named(scalar))) }
	fields := []*gql.InputValueDef{
		field("eq", gql.Named(scalar)),
		field("ne", gql.Named(scalar)),
	}
	if ordered {
		fields = append(fields,
			field("lt", gql.Named(scalar)),
			field("lte", gql.Named(scalar)),
			field("gt", gql.Named(scalar)),
			field("gte", gql.Named(scalar)),
			field("in", list()),
			field("nin", list()),
		)
	}
	if scalar == gql.StringScalar {
		fields = append(fields,
			field("like", gql.Named(scalar)),
			field("includes", gql.Named(scalar)),
			field("excludes", gql.Named(scalar)),
		)
	}
	return &gql.InputObject{Named: name, Fields: fields}
}

// gqlValueType builds a wrapper such as StringValue { value displayValue }.
// The resolver receives the raw field value as its source.
func gqlValueType(name string, scalar *gql.Scalar) *gql.Object {
	read := func(_ *gql.Context, src any, _ map[string]any, _ []gql.Selection) (any, error) {
		return src, nil
	}
	return &gql.Object{Named: name, Fields: []*gql.FieldDef{
		{Name: "value", Type: gql.Named(scalar), Resolve: read},
		{Name: "displayValue", Type: gql.Named(scalar), Resolve: read},
	}}
}

func newGQLTypes() *gqlTypes {
	t := &gqlTypes{
		stringValue:   gqlValueType("StringValue", gql.StringScalar),
		intValue:      gqlValueType("IntValue", gql.IntScalar),
		doubleValue:   gqlValueType("DoubleValue", gql.FloatScalar),
		booleanValue:  gqlValueType("BooleanValue", gql.BooleanScalar),
		dateValue:     gqlValueType("DateValue", gql.StringScalar),
		dateTimeValue: gqlValueType("DateTimeValue", gql.StringScalar),
		idValue:       gqlValueType("IdValue", gql.IDScalar),

		stringInput:   gqlComparisonInput("StringInput", gql.StringScalar, true),
		doubleInput:   gqlComparisonInput("DoubleInput", gql.FloatScalar, true),
		booleanInput:  gqlComparisonInput("BooleanInput", gql.BooleanScalar, false),
		dateInput:     gqlComparisonInput("DateInput", gql.StringScalar, true),
		dateTimeInput: gqlComparisonInput("DateTimeInput", gql.StringScalar, true),
		idInput:       gqlComparisonInput("IdInput", gql.IDScalar, true),

		orderEnum: &gql.Enum{Named: "OrderEnum", Values: []*gql.EnumValueDef{{Name: "ASC"}, {Name: "DESC"}}},
		nullsEnum: &gql.Enum{Named: "NullsEnum", Values: []*gql.EnumValueDef{{Name: "FIRST"}, {Name: "LAST"}}},

		pageInfo: &gql.Object{Named: "PageInfo"},
	}
	t.orderBy = &gql.InputObject{Named: "OrderByInput", Fields: []*gql.InputValueDef{
		{Name: "order", Type: gql.Named(t.orderEnum)},
		{Name: "nulls", Type: gql.Named(t.nullsEnum)},
	}}
	t.pageInfo.Fields = []*gql.FieldDef{
		{Name: "hasNextPage", Type: gql.NonNull(gql.Named(gql.BooleanScalar))},
		{Name: "hasPreviousPage", Type: gql.NonNull(gql.Named(gql.BooleanScalar))},
		{Name: "startCursor", Type: gql.Named(gql.StringScalar)},
		{Name: "endCursor", Type: gql.Named(gql.StringScalar)},
	}
	t.countAggregate = &gql.Object{Named: "CountAggregate", Fields: []*gql.FieldDef{
		{Name: "value", Type: gql.Named(gql.IntScalar)},
	}}
	sumLike := func(name string) *gql.Object {
		ref := gql.Named(t.doubleValue)
		return &gql.Object{Named: name, Fields: []*gql.FieldDef{
			{Name: "sum", Type: ref}, {Name: "avg", Type: ref},
			{Name: "min", Type: ref}, {Name: "max", Type: ref},
		}}
	}
	t.doubleAggregate = sumLike("DoubleAggregate")
	return t
}

// add registers every shared type with the schema so introspection lists it.
func (t *gqlTypes) add(s *gql.Schema) {
	for _, typ := range []gql.Type{
		t.stringValue, t.intValue, t.doubleValue, t.booleanValue, t.dateValue, t.dateTimeValue, t.idValue,
		t.stringInput, t.doubleInput, t.booleanInput, t.dateInput, t.dateTimeInput, t.idInput,
		t.orderBy, t.orderEnum, t.nullsEnum, t.pageInfo, t.countAggregate, t.doubleAggregate,
	} {
		s.AddType(typ)
	}
}
