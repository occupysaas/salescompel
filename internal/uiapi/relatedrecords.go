package uiapi

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
)

// RelatedBatchEntry is one entry of a POST related-list-records batch: the
// related list as asked and its checked parameters (D100-37).
type RelatedBatchEntry struct {
	ID     string
	Params ListParams
}

// DecodeRelatedBatchBody reads the body of a POST related-list-records
// batch (D100-37): one JSON object whose only member is
// relatedListParameters, a non-empty array of objects. Each object names its
// list in relatedListId, a non-empty string, and may hold the members of a
// single POST body, read as DecodeListBody reads them with pg and
// MaxRelatedSort; relatedListId is taken out first, so it is never a member
// of that body. A member given twice is refused, at the top and in an entry.
// Each entry's Params has Body set. The batch totals of D100-47 are checked
// here (CheckBatch with MaxRelatedBatchRows and MaxFieldEntries): a body over
// one is a bad member like any other. Malformed JSON, and a body that is not
// an object, answer JSON_PARSER_ERROR as DecodeListBody answers them; every
// other refusal is the one INVALID_INPUT body (D100-02).
func DecodeRelatedBatchBody(r io.Reader, pg Paging) ([]RelatedBatchEntry, error) {
	if r == nil {
		return nil, bodyNotObject()
	}
	members, repeated, err := readMemberSet(r)
	if err != nil {
		return nil, err
	}
	raw, ok := members["relatedListParameters"]
	if repeated || !ok || len(members) != 1 {
		return nil, bodyInvalid()
	}
	var elements []json.RawMessage
	if json.Unmarshal(raw, &elements) != nil || len(elements) == 0 {
		return nil, bodyInvalid()
	}
	out := make([]RelatedBatchEntry, 0, len(elements))
	for _, element := range elements {
		entry, ok := relatedBatchEntry(element, pg)
		if !ok {
			return nil, bodyInvalid()
		}
		out = append(out, entry)
	}
	params := make([]ListParams, len(out))
	for i, e := range out {
		params[i] = e.Params
	}
	if CheckBatch(params, MaxRelatedBatchRows, MaxFieldEntries) != nil {
		return nil, bodyInvalid()
	}
	return out, nil
}

// relatedBatchEntry reads one element of relatedListParameters; ok is false
// on any refusal.
func relatedBatchEntry(raw json.RawMessage, pg Paging) (RelatedBatchEntry, bool) {
	members, repeated, err := readMemberSet(bytes.NewReader(raw))
	if err != nil || repeated {
		return RelatedBatchEntry{}, false
	}
	var id string
	idRaw, has := members["relatedListId"]
	// A null or a non-string relatedListId is refused: null leaves id empty.
	if !has || json.Unmarshal(idRaw, &id) != nil || id == "" {
		return RelatedBatchEntry{}, false
	}
	delete(members, "relatedListId")
	lp, ok := listBody(members, pg, MaxRelatedSort)
	if !ok {
		return RelatedBatchEntry{}, false
	}
	lp.Body = true
	return RelatedBatchEntry{ID: id, Params: lp}, true
}

// RelatedRecordPaths are the paths of a related list's Records (D100-33):
// the displayColumns of info, the list's Related List Info as the caller
// sees it, then checked, the request's fields and optionalFields after
// CheckPaths, without repeats (case ignored). labels maps each column's
// fieldApiName to its label there, for columnLabels (D100-35). child is the
// list's child object; a column is a path relative to it in canonical case.
func RelatedRecordPaths(child string, info map[string]any, checked []Path) ([]Path, map[string]string) {
	seen := map[string]bool{}
	var out []Path
	add := func(p Path) {
		if key := strings.ToLower(p.String()); !seen[key] {
			seen[key] = true
			out = append(out, p)
		}
	}
	labels := map[string]string{}
	columns, _ := info["displayColumns"].([]any)
	for _, raw := range columns {
		column, _ := raw.(map[string]any)
		name, _ := column["fieldApiName"].(string)
		if name == "" {
			continue
		}
		label, _ := column["label"].(string)
		labels[name] = label
		add(Path{Object: child, Hops: strings.Split(name, ".")})
	}
	for _, p := range checked {
		add(p)
	}
	return out, labels
}
