package uiapi

import (
	"net/url"
	"strings"

	"salescompel/internal/records"
)

// ParseRecordUIParams reads the query parameters of record-ui/{ids}
// (D99-40): optionalFields, layoutTypes (Full by default; only Full is
// served), modes (View by default), formFactor (only Large) and updateMru.
// It takes no fields parameter: fields, like every parameter it does not
// know, is ignored. childRelationships and pageSize are refused as on a
// record read (D99-16); formFactor given twice is refused as on a layout
// read (D99-42).
func ParseRecordUIParams(q url.Values) (RecordParams, error) {
	for _, refused := range []string{"childRelationships", "pageSize"} {
		if _, ok := q[refused]; ok {
			return RecordParams{}, illegalValue()
		}
	}
	if v, ok := q["formFactor"]; ok && (len(v) > 1 || strings.ToLower(v[0]) != "large") {
		return RecordParams{}, illegalValue()
	}
	var p RecordParams
	var err error
	if p.Optional, err = ParseFieldList(q["optionalFields"]); err != nil {
		return RecordParams{}, err
	}
	if p.LayoutTypes, err = parseChoices(q["layoutTypes"], map[string]string{"full": "Full"}); err != nil {
		return RecordParams{}, err
	}
	if len(p.LayoutTypes) == 0 {
		p.LayoutTypes = []string{"Full"}
	}
	modes := map[string]string{"view": "View", "edit": "Edit", "create": "Create"}
	if p.Modes, err = parseChoices(q["modes"], modes); err != nil {
		return RecordParams{}, err
	}
	if len(p.Modes) == 0 {
		p.Modes = []string{"View"}
	}
	if p.UpdateMRU, err = parseUpdateMRU(q); err != nil {
		return RecordParams{}, err
	}
	return p, nil
}

// LookupTargets are the objects that the lookups of o point to, as the
// caller sees them (D99-40): only lookup fields in o (the caller's describe)
// count, and only targets that d describes, under the name d gives them.
// Each target is listed once, in field order, and o itself is left out.
func LookupTargets(o records.Object, d Describer) []string {
	var out []string
	seen := map[string]bool{strings.ToLower(o.Name): true}
	for _, f := range o.Fields {
		if f.Type != "reference" {
			continue
		}
		for _, target := range f.ReferenceTo {
			t, ok := d(target)
			if !ok || seen[strings.ToLower(t.Name)] {
				continue
			}
			seen[strings.ToLower(t.Name)] = true
			out = append(out, t.Name)
		}
	}
	return out
}

// RecordUI is the RecordUi body (D99-40): records by id, object infos by
// object name, layouts by object, record type id, layout type and mode, no
// layout user states (G99-13), and an eTag that hashes the rest.
func RecordUI(recs map[string]Record, objectInfos map[string]any, layouts map[string]any) map[string]any {
	body := Record{
		"layouts":          layouts,
		"layoutUserStates": map[string]any{},
		"objectInfos":      objectInfos,
		"records":          recs,
	}
	body["eTag"] = recordETag(body)
	return body
}
