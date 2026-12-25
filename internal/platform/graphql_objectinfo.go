package platform

import (
	gql "salescompel/internal/graphql"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

// addObjectInfo adds uiapi.objectInfos and the types it returns. Object info is
// the caller's describe: hidden objects and fields never appear.
func (b *gqlBuilder) addObjectInfo(ui *gql.Object) {
	s := b.schema
	objectInfo := &gql.Object{Named: "ObjectInfo"}
	fieldInfo := &gql.Object{Named: "FieldInfo"}
	childInfo := &gql.Object{Named: "ChildRelationshipInfo"}
	picklistEntry := &gql.Object{Named: "PicklistEntry"}
	for _, t := range []*gql.Object{objectInfo, fieldInfo, childInfo, picklistEntry} {
		s.AddType(t)
	}
	str := func() *gql.TypeRef { return gql.Named(gql.StringScalar) }
	boolean := func() *gql.TypeRef { return gql.NonNull(gql.Named(gql.BooleanScalar)) }
	listOf := func(t *gql.Object) *gql.TypeRef { return gql.NonNull(gql.ListOf(gql.NonNull(gql.Named(t)))) }
	field := func(name string, typ *gql.TypeRef, get func(any) any) *gql.FieldDef {
		return &gql.FieldDef{Name: name, Type: typ,
			Resolve: func(_ *gql.Context, src any, _ map[string]any, _ []gql.Selection) (any, error) {
				return get(src), nil
			}}
	}

	objectInfo.Fields = []*gql.FieldDef{
		field("ApiName", gql.NonNull(str()), func(src any) any { return src.(metadata.Object).Name }),
		field("Label", str(), func(src any) any { return src.(metadata.Object).Label }),
		field("LabelPlural", str(), func(src any) any { return src.(metadata.Object).PluralLabel }),
		field("KeyPrefix", str(), func(src any) any { return src.(metadata.Object).Prefix }),
		field("IsStandard", boolean(), func(src any) any { return src.(metadata.Object).Standard }),
		field("IsQueryable", boolean(), func(src any) any { return src.(metadata.Object).Queryable }),
		field("IsCreateable", boolean(), func(src any) any { return src.(metadata.Object).Createable }),
		field("IsUpdateable", boolean(), func(src any) any { return src.(metadata.Object).Updateable }),
		field("IsDeletable", boolean(), func(src any) any { return src.(metadata.Object).Deletable }),
		field("IsSearchable", boolean(), func(src any) any { return src.(metadata.Object).Searchable }),
		field("Fields", listOf(fieldInfo), func(src any) any {
			fields := src.(metadata.Object).Fields
			out := make([]any, len(fields))
			for i, f := range fields {
				out[i] = f
			}
			return out
		}),
		field("ChildRelationships", listOf(childInfo), func(src any) any {
			rels := src.(metadata.Object).ChildRelationships
			out := make([]any, len(rels))
			for i, rel := range rels {
				out[i] = rel
			}
			return out
		}),
	}

	fieldInfo.Fields = []*gql.FieldDef{
		field("ApiName", gql.NonNull(str()), func(src any) any { return src.(metadata.Field).Name }),
		field("Label", str(), func(src any) any { return src.(metadata.Field).Label }),
		field("DataType", str(), func(src any) any { return src.(metadata.Field).Type }),
		field("SoapType", str(), func(src any) any { return src.(metadata.Field).SoapType }),
		field("RelationshipName", str(), func(src any) any {
			if rel := src.(metadata.Field).RelationshipName; rel != nil {
				return *rel
			}
			return nil
		}),
		field("IsNillable", boolean(), func(src any) any { return src.(metadata.Field).Nillable }),
		field("IsCreateable", boolean(), func(src any) any { return src.(metadata.Field).Createable }),
		field("IsUpdateable", boolean(), func(src any) any { return src.(metadata.Field).Updateable }),
		field("IsFilterable", boolean(), func(src any) any { return src.(metadata.Field).Filterable }),
		field("IsSortable", boolean(), func(src any) any { return src.(metadata.Field).Sortable }),
		field("IsGroupable", boolean(), func(src any) any { return src.(metadata.Field).Groupable }),
		field("IsUnique", boolean(), func(src any) any { return src.(metadata.Field).Unique }),
		field("IsExternalId", boolean(), func(src any) any { return src.(metadata.Field).ExternalID }),
		field("IsCalculated", boolean(), func(src any) any { return src.(metadata.Field).Calculated }),
		field("Length", gql.Named(gql.IntScalar), func(src any) any { return src.(metadata.Field).Length }),
		field("Precision", gql.Named(gql.IntScalar), func(src any) any { return src.(metadata.Field).Precision }),
		field("Scale", gql.Named(gql.IntScalar), func(src any) any { return src.(metadata.Field).Scale }),
		field("ReferenceTo", gql.ListOf(gql.NonNull(str())), func(src any) any {
			refs := src.(metadata.Field).ReferenceTo
			out := make([]any, len(refs))
			for i, r := range refs {
				out[i] = r
			}
			return out
		}),
		field("PicklistValues", listOf(picklistEntry), func(src any) any {
			values := src.(metadata.Field).PicklistValues
			out := make([]any, len(values))
			for i, v := range values {
				out[i] = v
			}
			return out
		}),
	}

	childInfo.Fields = []*gql.FieldDef{
		field("ChildSObject", gql.NonNull(str()), func(src any) any { return src.(metadata.ChildRelationship).ChildSObject }),
		field("Field", gql.NonNull(str()), func(src any) any { return src.(metadata.ChildRelationship).Field }),
		field("RelationshipName", str(), func(src any) any { return src.(metadata.ChildRelationship).RelationshipName }),
		field("CascadeDelete", boolean(), func(src any) any { return src.(metadata.ChildRelationship).CascadeDelete }),
		field("RestrictedDelete", boolean(), func(src any) any { return src.(metadata.ChildRelationship).RestrictedDelete }),
	}

	picklistEntry.Fields = []*gql.FieldDef{
		field("Label", str(), func(src any) any { return src.(metadata.PicklistValue).Label }),
		field("Value", str(), func(src any) any { return src.(metadata.PicklistValue).Value }),
		field("IsActive", boolean(), func(src any) any { return src.(metadata.PicklistValue).Active }),
		field("IsDefault", boolean(), func(src any) any { return src.(metadata.PicklistValue).DefaultValue }),
	}

	ui.AddField(&gql.FieldDef{
		Name: "objectInfos",
		Type: listOf(objectInfo),
		Args: []*gql.InputValueDef{{Name: "objects", Type: gql.ListOf(gql.NonNull(str()))}},
		Resolve: func(_ *gql.Context, _ any, args map[string]any, _ []gql.Selection) (any, error) {
			var names []string
			if list, ok := args["objects"].([]any); ok {
				for _, n := range list {
					if name, ok := n.(string); ok {
						names = append(names, name)
					}
				}
			}
			var out []any
			if len(names) == 0 {
				for _, o := range b.account.Catalog.Objects {
					if !records.Readable(b.account, o.Name) {
						continue
					}
					d, err := b.described(o)
					if err != nil {
						continue
					}
					out = append(out, d)
				}
				return out, nil
			}
			for _, name := range names {
				o, err := b.account.Catalog.Object(name)
				if err != nil || !records.Readable(b.account, o.Name) {
					return nil, gqlErr("INVALID_TYPE", "Unsupported object")
				}
				d, err := b.described(o)
				if err != nil {
					return nil, gqlErr("INVALID_TYPE", "Unsupported object")
				}
				out = append(out, d)
			}
			return out, nil
		},
	})
}
