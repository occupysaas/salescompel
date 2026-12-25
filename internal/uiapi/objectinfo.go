package uiapi

import (
	"strings"

	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

// objectInfoBase is the path of an object's object info.
const objectInfoBase = "/services/data/v65.0/ui-api/object-info/"

// ObjectInfo is the UI API's ObjectInfo for d, the caller's describe of an
// object (D99-31): hidden fields are already left out of d, so they are
// absent from fields and nameFields; each referenceToInfos entry takes its
// nameFields from describe of the target, so a field hidden there, or a
// target hidden altogether, adds no name. rts are the object's record types
// as records.RecordTypeInfos gives them, the master first (D99-35). Keys
// SalesCompel has no data for are false, null or empty; childRelationships
// is empty (G99-07), dependentFields is empty (D99-37) and themeInfo is null.
func ObjectInfo(d records.Object, rts []metadata.RecordTypeInfo, describe Describer) map[string]any {
	fields := make(map[string]any, len(d.Fields))
	for _, f := range d.Fields {
		fields[f.Name] = fieldInfo(f, describe)
	}
	types := make(map[string]any, len(rts))
	defaultID := metadata.MasterRecordTypeID
	for _, rt := range rts {
		types[rt.RecordTypeID] = RecordTypeInfo(rt)
		if rt.Default && !rt.Master {
			defaultID = rt.RecordTypeID
		}
	}
	info := map[string]any{
		"apiName":               d.Name,
		"associateEntityType":   nil,
		"associateParentEntity": nil,
		"childRelationships":    []any{},
		"compactLayoutable":     false,
		"createable":            d.Createable,
		"custom":                isCustom(d.Name),
		"defaultRecordTypeId":   defaultID,
		"deletable":             d.Deletable,
		"deleteable":            d.Deletable,
		"dependentFields":       map[string]any{},
		"feedEnabled":           false,
		"fields":                fields,
		"keyPrefix":             keyPrefix(d.Prefix),
		"label":                 d.Label,
		"labelPlural":           d.PluralLabel,
		"layoutable":            true,
		"mruEnabled":            false,
		"nameFields":            nameFields(d),
		"queryable":             d.Queryable,
		"recordTypeInfos":       types,
		"searchable":            d.Searchable,
		"searchLayoutable":      false,
		"themeInfo":             nil,
		"updateable":            d.Updateable,
	}
	info["eTag"] = recordETag(Record(info))
	return info
}

// Directory is the object-info directory (D99-32): one entry per object of
// objects, keyed by its name. The caller passes only the objects it may
// read, each as its own describe.
func Directory(objects []records.Object) map[string]any {
	out := make(map[string]any, len(objects))
	for _, d := range objects {
		out[d.Name] = map[string]any{
			"apiName":       d.Name,
			"keyPrefix":     keyPrefix(d.Prefix),
			"label":         d.Label,
			"labelPlural":   d.PluralLabel,
			"nameFields":    nameFields(d),
			"objectInfoUrl": objectInfoBase + d.Name,
		}
	}
	return map[string]any{"objects": out}
}

// RecordTypeInfo is one entry of recordTypeInfos, and a Record's
// recordTypeInfo (D99-19, D99-35).
func RecordTypeInfo(rt metadata.RecordTypeInfo) map[string]any {
	return map[string]any{
		"available":                rt.Available,
		"defaultRecordTypeMapping": rt.Default,
		"master":                   rt.Master,
		"name":                     rt.Name,
		"recordTypeId":             rt.RecordTypeID,
	}
}

// fieldInfo is one Field of ObjectInfo, from the caller's describe of the
// field: createable and updateable are already masked by the caller's
// permissions (records.Describe).
func fieldInfo(f metadata.Field, describe Describer) map[string]any {
	var dataType any
	if t := DataType(f.Type); t != "" {
		dataType = t
	}
	reference := f.Type == "reference"
	targets := []any{}
	if reference {
		for _, target := range f.ReferenceTo {
			targets = append(targets, referenceToInfo(target, describe))
		}
	}
	return map[string]any{
		"apiName":               f.Name,
		"calculated":            f.Calculated,
		"compound":              f.Compound(),
		"compoundComponentName": nil,
		"compoundFieldName":     f.CompoundFieldName,
		"controllerName":        nil,
		"controllingFields":     []any{},
		"createable":            f.Createable,
		"custom":                isCustom(f.Name),
		"dataType":              dataType,
		"defaultedOnCreate":     f.DefaultedOnCreate,
		"defaultValue":          f.DefaultValue,
		"digits":                f.Digits,
		"externalId":            f.ExternalID,
		"extraTypeInfo":         nil,
		"filterable":            f.Filterable,
		"filteredLookupInfo":    nil,
		"highScaleNumber":       false,
		"htmlFormatted":         f.HTMLFormatted,
		"inlineHelpText":        nil,
		"label":                 f.Label,
		"length":                f.Length,
		"maskType":              nil,
		"nameField":             f.NameField,
		"polymorphicForeignKey": reference && len(f.ReferenceTo) > 1,
		"precision":             f.Precision,
		"reference":             reference,
		"referenceTargetField":  nil,
		"referenceToInfos":      targets,
		"relationshipName":      f.RelationshipName,
		"required":              !f.Nillable && !f.DefaultedOnCreate && f.Createable,
		"scale":                 f.Scale,
		"searchPrefilterable":   false,
		"sortable":              f.Sortable,
		"unique":                f.Unique,
		"updateable":            f.Updateable,
	}
}

// referenceToInfo is one target of a lookup with the name fields the caller
// can read on it; a target the caller can't describe lists none, so a
// hidden target answers as one without readable names.
func referenceToInfo(target string, describe Describer) map[string]any {
	names := []string{}
	if d, ok := describe(target); ok {
		names = nameFields(d)
	}
	return map[string]any{"apiName": target, "nameFields": names}
}

// nameFields are the name fields of the caller's describe d, in describe
// order: a hidden one is already left out of d.
func nameFields(d records.Object) []string {
	names := []string{}
	for _, f := range d.Fields {
		if f.NameField {
			names = append(names, f.Name)
		}
	}
	return names
}

// isCustom reports a custom object or field by its name.
func isCustom(name string) bool { return strings.HasSuffix(name, "__c") }

// keyPrefix is p, or null for an object without one.
func keyPrefix(p string) any {
	if p == "" {
		return nil
	}
	return p
}
