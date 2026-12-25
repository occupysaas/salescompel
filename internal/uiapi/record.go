package uiapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

// RecordTypeRef is the record type of a record: its id and its
// recordTypeInfo. A nil *RecordTypeRef stands for an object without record
// types (D99-19).
type RecordTypeRef struct {
	ID   string
	Info map[string]any
}

// Record is the UI API's Record representation (D99-17).
type Record map[string]any

// Entry is one entry of a batch answer: the status of the entry and either
// its Record or its error.
type Entry struct {
	StatusCode int `json:"statusCode"`
	Result     any `json:"result"`
}

// stampLayouts are the forms a SystemModstamp string may take.
var stampLayouts = []string{"2006-01-02T15:04:05.000+0000", time.RFC3339Nano}

// RecordShape is what every Record of one object read with one set of paths
// shares: the caller's describe of the object and the paths that pass the
// check again. Build it once per object and query, not per row.
type RecordShape struct {
	root records.Object
	hops [][]string
	d    Describer
}

// NewRecordShape checks each path again (recheck), like RecordQuery, and
// keeps the hops of those that pass: a path of another object, one past the
// hop limit or one the walk refuses is left out, so a field the caller
// cannot see never appears in a Record, not even as null. ok is false for
// an object d does not describe.
func NewRecordShape(object string, paths []Path, d Describer) (RecordShape, bool) {
	root, ok := d(object)
	if !ok {
		return RecordShape{}, false
	}
	hops := make([][]string, 0, len(paths))
	for _, p := range paths {
		if h, ok := recheck(object, p, d); ok {
			hops = append(hops, h)
		}
	}
	return RecordShape{root: root, hops: hops, d: d}, true
}

// BuildRecord shapes one result row of RecordQuery into a Record (D99-17 to
// D99-20) with NewRecordShape. For an object d does not describe it returns
// nil.
func BuildRecord(object string, row map[string]any, paths []Path, d Describer, rt *RecordTypeRef) Record {
	shape, ok := NewRecordShape(object, paths, d)
	if !ok {
		return nil
	}
	return shape.Build(row, rt)
}

// Build shapes row into a Record. row is a record as the query engine
// returns it: root values under their field names, parent records as nested
// maps under their relationship names, nil for a missing parent. Values pass
// through unchanged.
func (s RecordShape) Build(row map[string]any, rt *RecordTypeRef) Record {
	root, hops, d := s.root, s.hops, s.d
	stamp := lookup(row, "SystemModstamp")
	rec := Record{
		"apiName":            root.Name,
		"childRelationships": map[string]any{},
		"fields":             recordFields(root, row, hops, d),
		"id":                 lookup(row, "Id"),
		"lastModifiedById":   lookup(row, "LastModifiedById"),
		"lastModifiedDate":   lookup(row, "LastModifiedDate"),
		"systemModstamp":     stamp,
		"recordTypeId":       nil,
		"recordTypeInfo":     nil,
		"weakEtag":           weakEtag(stamp),
	}
	if rt != nil {
		rec["recordTypeId"] = rt.ID
		if rt.Info != nil {
			rec["recordTypeInfo"] = rt.Info
		}
	}
	rec["eTag"] = recordETag(rec)
	return rec
}

// nestedRecord is the Record of a parent reached through a relationship. It
// carries no stamps and no record type: only its fields, id and tag.
func nestedRecord(apiName string, row map[string]any, hops [][]string, obj records.Object, d Describer) Record {
	rec := Record{
		"apiName":            apiName,
		"childRelationships": map[string]any{},
		"fields":             recordFields(obj, row, hops, d),
		"id":                 lookup(row, "Id"),
		"lastModifiedById":   nil,
		"lastModifiedDate":   nil,
		"systemModstamp":     nil,
		"recordTypeId":       nil,
		"recordTypeInfo":     nil,
		"weakEtag":           nil,
	}
	rec["eTag"] = recordETag(rec)
	return rec
}

// recordFields builds the fields map of one level: a single hop gives the
// field's value, several hops through one relationship give one nested
// Record under the relationship name.
func recordFields(obj records.Object, row map[string]any, hops [][]string, d Describer) map[string]any {
	out := map[string]any{}
	var rels []string
	rest := map[string][][]string{}
	for _, h := range hops {
		switch len(h) {
		case 0:
			continue
		case 1:
			f, found := fieldOf(obj, h[0])
			v := lookup(row, h[0])
			out[h[0]] = map[string]any{"displayValue": displayValue(f, found, v), "value": v}
		default:
			key := strings.ToLower(h[0])
			if _, seen := rest[key]; !seen {
				rels = append(rels, h[0])
			}
			rest[key] = append(rest[key], h[1:])
		}
	}
	for _, rel := range rels {
		out[rel] = map[string]any{"displayValue": nil, "value": parentValue(obj, row, rel, rest[strings.ToLower(rel)], d)}
	}
	return out
}

// parentValue is the nested Record for the relationship rel of obj, or nil
// when the row holds no parent or the relationship cannot be described.
func parentValue(obj records.Object, row map[string]any, rel string, hops [][]string, d Describer) any {
	nested, ok := lookup(row, rel).(map[string]any)
	if !ok {
		return nil
	}
	f, ok := relationship(obj, rel)
	if !ok {
		return nil
	}
	if metadata.NameTraversable(obj.Name, f.Name) {
		apiName := "Name"
		if s, ok := lookup(nested, "Type").(string); ok && s != "" {
			apiName = s
		}
		return nestedRecord(apiName, nested, hops, metadata.NameObject(f), d)
	}
	if len(f.ReferenceTo) == 0 {
		return nil
	}
	target, ok := d(f.ReferenceTo[0])
	if !ok {
		return nil
	}
	return nestedRecord(target.Name, nested, hops, target, d)
}

// displayValue is the label of a picklist value, the labels of a
// multi-select value joined with ";", and nil for every other type (D99-18).
// A value without an entry keeps the value itself.
func displayValue(f metadata.Field, found bool, v any) any {
	s, ok := v.(string)
	if !found || !ok {
		return nil
	}
	switch f.Kind() {
	case fieldtype.Picklist:
		return picklistLabel(f, s)
	case fieldtype.MultiselectPicklist:
		parts := strings.Split(s, ";")
		for i, part := range parts {
			parts[i] = picklistLabel(f, part)
		}
		return strings.Join(parts, ";")
	}
	return nil
}

func picklistLabel(f metadata.Field, value string) string {
	for _, pv := range f.PicklistValues {
		if pv.Value == value {
			return pv.Label
		}
	}
	return value
}

// weakEtag is SystemModstamp in milliseconds, or nil when it is absent or
// cannot be read (D99-20).
func weakEtag(v any) any {
	switch t := v.(type) {
	case time.Time:
		return t.UnixMilli()
	case string:
		for _, layout := range stampLayouts {
			if at, err := time.Parse(layout, t); err == nil {
				return at.UnixMilli()
			}
		}
	}
	return nil
}

// recordETag is the hex SHA-256 of the Record's JSON without its eTag. Map
// keys marshal in sorted order, so equal input gives an equal tag. A value
// that cannot be marshalled gives no tag.
func recordETag(rec Record) any {
	copied := make(map[string]any, len(rec))
	for k, v := range rec {
		if k != "eTag" {
			copied[k] = v
		}
	}
	body, err := json.Marshal(copied)
	if err != nil {
		return nil
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// lookup reads key from m; an absent key and a nil map give nil. The paths
// hold canonical names, which are the engine's result keys.
func lookup(m map[string]any, key string) any {
	return m[key]
}
