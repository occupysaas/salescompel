package uiapi

import "salescompel/internal/metadata"

// IsPicklist reports a field whose values the picklist-values resources
// list: a picklist or a multi-select picklist.
func IsPicklist(f metadata.Field) bool {
	return f.Type == "picklist" || f.Type == "multipicklist"
}

// PicklistValues is the UI API's PicklistValues of f for one record type
// (D99-36): its active values in stored order, and the first active default
// as defaultValue. SalesCompel keeps no values per record type, so every
// record type of the object lists the same values. controllerValues is empty
// and every validFor is empty, also for a dependent picklist (D99-37).
func PicklistValues(object, recordTypeID string, f metadata.Field) map[string]any {
	values := []any{}
	var defaultValue any
	for _, v := range f.PicklistValues {
		if !v.Active {
			continue
		}
		entry := map[string]any{
			"attributes": nil,
			"label":      v.Label,
			"validFor":   []any{},
			"value":      v.Value,
		}
		if v.DefaultValue && defaultValue == nil {
			defaultValue = entry
		}
		values = append(values, entry)
	}
	out := map[string]any{
		"controllerValues": map[string]any{},
		"defaultValue":     defaultValue,
		"url":              objectInfoBase + object + "/picklist-values/" + recordTypeID + "/" + f.Name,
		"values":           values,
	}
	out["eTag"] = recordETag(Record(out))
	return out
}

// PicklistFieldValues is the UI API's PicklistValuesCollection for one
// record type (D99-36): the PicklistValues of every picklist of fields,
// keyed by field name. fields is the caller's describe, so a hidden field is
// already absent.
func PicklistFieldValues(object, recordTypeID string, fields []metadata.Field) map[string]any {
	byField := map[string]any{}
	for _, f := range fields {
		if IsPicklist(f) {
			byField[f.Name] = PicklistValues(object, recordTypeID, f)
		}
	}
	out := map[string]any{"picklistFieldValues": byField}
	out["eTag"] = recordETag(Record(out))
	return out
}
