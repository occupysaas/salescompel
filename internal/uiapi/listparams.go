package uiapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/url"
	"strings"
)

// SortKey is one sortBy name: a field name and its direction.
type SortKey struct {
	Field string
	Desc  bool
}

// String is the key as a client writes it: "-" in front when descending.
func (k SortKey) String() string {
	if k.Desc {
		return "-" + k.Field
	}
	return k.Field
}

// ListParams are the checked parameters of a list, related list or lookup
// read. Names are as the request gave them (D100-11); Qualify puts the
// list's object in front.
type ListParams struct {
	Fields, Optional []string
	Page             Page
	SortBy           []SortKey
	ColumnLabels     bool
	// Body is set when the parameters came from a POST body, whose refusals
	// are the one INVALID_INPUT body (D100-02); see QualifyList.
	Body bool
}

// checkListName checks a name of fields, optionalFields or sortBy. It may be
// bare (Name, relative to the list's object) or start with an object
// (Contact.Name) (D100-11), so it follows nameSegments' grammar with a single
// segment allowed: at most MaxHops+2 segments. A bare name gets one segment
// in front so that nameSegments, which wants two, checks its grammar; a
// dotted name is checked as it stands, and Qualify checks the limit again
// once the object is in front.
func checkListName(name string) error {
	if !strings.Contains(name, ".") {
		name = "x." + name
	}
	_, err := nameSegments(name)
	return err
}

// parseNameList is ParseFieldList for list names: repeated values split on
// commas, an empty value adding nothing, an empty element refused, at most
// MaxFieldEntries entries. It returns nil when there are no names.
func parseNameList(values []string) ([]string, error) {
	count := 0
	for _, v := range values {
		if v != "" {
			count += strings.Count(v, ",") + 1
		}
		if count > MaxFieldEntries {
			return nil, tooMany()
		}
	}
	if count == 0 {
		return nil, nil
	}
	names := make([]string, 0, count)
	for _, v := range values {
		if v == "" {
			continue
		}
		err := eachElement(v, func(name string) error {
			if err := checkListName(name); err != nil {
				return err
			}
			names = append(names, name)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return names, nil
}

// sortKey reads one sortBy element: an optional "-", then a list name.
func sortKey(element string) (SortKey, error) {
	k := SortKey{Field: element}
	if rest, ok := strings.CutPrefix(element, "-"); ok {
		k = SortKey{Field: rest, Desc: true}
	}
	if err := checkListName(k.Field); err != nil {
		return SortKey{}, err
	}
	return k, nil
}

// parseSortList reads the values of sortBy: comma lists of sort keys, an
// empty value adding nothing, at most maxSort keys in all.
func parseSortList(values []string, maxSort int) ([]SortKey, error) {
	count := 0
	for _, v := range values {
		if v != "" {
			count += strings.Count(v, ",") + 1
		}
		if count > maxSort {
			return nil, tooMany()
		}
	}
	if count == 0 {
		return nil, nil
	}
	keys := make([]SortKey, 0, count)
	for _, v := range values {
		if v == "" {
			continue
		}
		err := eachElement(v, func(element string) error {
			k, err := sortKey(element)
			if err != nil {
				return err
			}
			keys = append(keys, k)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return keys, nil
}

// lastValue is the last value of a repeated parameter, which counts (D99-45).
func lastValue(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[len(values)-1]
}

// ListQuery parses the raw query of a list, related list or lookup read. A
// query that doesn't parse (a bad escape, a ";") is refused with the fixed
// ILLEGAL_QUERY_PARAMETER_VALUE: url.URL.Query drops such a pair, so a
// where, searchTerm or sortBy in it would go unseen and the list be served
// as if it hadn't been asked for (D100-46).
func ListQuery(raw string) (url.Values, error) {
	q, err := url.ParseQuery(raw)
	if err != nil {
		return nil, illegalValue()
	}
	return q, nil
}

// ParseListParams reads the query parameters of a list read: fields,
// optionalFields, pageSize, pageToken and sortBy (at most maxSort keys).
// A pageSize or pageToken whose last value is empty is refused (PageValue).
// where and searchTerm are refused, also empty, so a client never takes an
// unfiltered list for a filtered one (D100-46). includeColumnLabels is read
// from a POST body only (D100-35); it and every other parameter are ignored
// here (D100-48).
func ParseListParams(q url.Values, pg Paging, maxSort int) (ListParams, error) {
	for _, refused := range []string{"where", "searchTerm"} {
		if _, ok := q[refused]; ok {
			return ListParams{}, illegalValue()
		}
	}
	var lp ListParams
	var err error
	if lp.Fields, err = parseNameList(q["fields"]); err != nil {
		return ListParams{}, err
	}
	if lp.Optional, err = parseNameList(q["optionalFields"]); err != nil {
		return ListParams{}, err
	}
	if len(lp.Fields)+len(lp.Optional) > MaxFieldEntries {
		return ListParams{}, tooMany()
	}
	size, err := PageValue(q, "pageSize")
	if err != nil {
		return ListParams{}, err
	}
	token, err := PageValue(q, "pageToken")
	if err != nil {
		return ListParams{}, err
	}
	if lp.Page, err = ParsePage(size, token, pg); err != nil {
		return ListParams{}, err
	}
	if lp.SortBy, err = parseSortList(q["sortBy"], maxSort); err != nil {
		return ListParams{}, err
	}
	return lp, nil
}

// listBodyMembers are the members of a list body, matched exactly (D99-43).
var listBodyMembers = map[string]bool{
	"fields": true, "optionalFields": true, "sortBy": true, "pageSize": true,
	"pageToken": true, "includeColumnLabels": true, "where": true, "searchTerm": true,
}

// DecodeListBody reads the POST form of a list read: one JSON object whose
// members are fields, optionalFields and sortBy (arrays of strings, one name
// each), pageSize (an integer), pageToken (a string) and includeColumnLabels
// (a boolean), checked as ParseListParams checks the query. A member whose
// value is null counts as absent; where and searchTerm are accepted only
// absent or null; a member given twice is refused. This differs on purpose
// from Plan 99's refusal of a null allowSaveOnDuplicate: a null here asks for
// nothing. An empty pageToken is refused, never taken as the first page.
// Malformed JSON answers JSON_PARSER_ERROR; every other refusal is the one
// INVALID_INPUT body (D100-02).
func DecodeListBody(r io.Reader, pg Paging, maxSort int) (ListParams, error) {
	if r == nil {
		return ListParams{}, bodyNotObject()
	}
	members, repeated, err := readMemberSet(r)
	if err != nil {
		return ListParams{}, err
	}
	// A repeated member is refused: with the last one counting,
	// {"where":"x","where":null} would read as no where at all (D100-46).
	lp, ok := listBody(members, pg, maxSort)
	if repeated || !ok {
		return ListParams{}, bodyInvalid()
	}
	lp.Body = true
	return lp, nil
}

// listBody checks the members of a list body; ok is false on any refusal.
func listBody(members map[string]json.RawMessage, pg Paging, maxSort int) (ListParams, bool) {
	for name, raw := range members {
		if !listBodyMembers[name] {
			return ListParams{}, false
		}
		if isNull(raw) {
			delete(members, name)
		}
	}
	if _, ok := members["where"]; ok {
		return ListParams{}, false
	}
	if _, ok := members["searchTerm"]; ok {
		return ListParams{}, false
	}
	var lp ListParams
	var ok bool
	if lp.Fields, ok = bodyNames(members["fields"]); !ok {
		return ListParams{}, false
	}
	if lp.Optional, ok = bodyNames(members["optionalFields"]); !ok {
		return ListParams{}, false
	}
	if len(lp.Fields)+len(lp.Optional) > MaxFieldEntries {
		return ListParams{}, false
	}
	var size, token string
	if raw, has := members["pageSize"]; has {
		size = string(bytes.TrimSpace(raw))
		if _, digits := parseDecimal(size); !digits { // a JSON integer, never a string
			return ListParams{}, false
		}
	}
	if raw, has := members["pageToken"]; has && (json.Unmarshal(raw, &token) != nil || token == "") {
		return ListParams{}, false // an empty token is not a decimal (D100-17)
	}
	var err error
	if lp.Page, err = ParsePage(size, token, pg); err != nil {
		return ListParams{}, false
	}
	sortNames, ok := bodyStrings(members["sortBy"])
	if !ok || len(sortNames) > maxSort {
		return ListParams{}, false
	}
	for _, element := range sortNames {
		k, err := sortKey(element)
		if err != nil {
			return ListParams{}, false
		}
		lp.SortBy = append(lp.SortBy, k)
	}
	if raw, has := members["includeColumnLabels"]; has && json.Unmarshal(raw, &lp.ColumnLabels) != nil {
		return ListParams{}, false
	}
	return lp, true
}

// isNull reports whether a raw JSON value is null.
func isNull(raw json.RawMessage) bool {
	return string(bytes.TrimSpace(raw)) == "null"
}

// bodyStrings decodes an absent member to nil and an array of strings to
// its elements (nil when empty); anything else is refused.
func bodyStrings(raw json.RawMessage) ([]string, bool) {
	if raw == nil {
		return nil, true
	}
	var out []string
	if json.Unmarshal(raw, &out) != nil {
		return nil, false
	}
	if len(out) == 0 {
		return nil, true
	}
	return out, true
}

// bodyNames is bodyStrings with each element a checked list name.
func bodyNames(raw json.RawMessage) ([]string, bool) {
	names, ok := bodyStrings(raw)
	if !ok || len(names) > MaxFieldEntries {
		return nil, false
	}
	for _, name := range names {
		if checkListName(name) != nil {
			return nil, false
		}
	}
	return names, true
}

// Qualify puts object in front of each name (D100-11): a name with more
// than one segment whose first segment is object, in any case, is kept as
// given; any other gets "object." in front (Name on Contact becomes
// Contact.Name, Account.Name becomes Contact.Account.Name). A qualified name
// of more than MaxHops+2 segments is refused as too many: a relative name
// that passed the parse with MaxHops+2 segments has one hop too many once
// the object is in front. It returns a new slice, nil for nil.
func Qualify(object string, names []string) ([]string, error) {
	if names == nil {
		return nil, nil
	}
	out := make([]string, len(names))
	for i, name := range names {
		q, err := qualify(object, name)
		if err != nil {
			return nil, err
		}
		out[i] = q
	}
	return out, nil
}

// QualifyList is lp with object in front of its fields, optionalFields and
// sortBy names, as Qualify and QualifySort put it there. A name that is one
// hop too many once qualified is refused as Qualify refuses it, or with the
// one INVALID_INPUT body when lp came from a POST body (D100-02).
func QualifyList(object string, lp ListParams) (ListParams, error) {
	out := lp
	var err error
	if out.Fields, err = Qualify(object, lp.Fields); err == nil {
		if out.Optional, err = Qualify(object, lp.Optional); err == nil {
			out.SortBy, err = QualifySort(object, lp.SortBy)
		}
	}
	if err != nil && lp.Body {
		return ListParams{}, bodyInvalid()
	}
	if err != nil {
		return ListParams{}, err
	}
	return out, nil
}

// QualifySort is Qualify for sort keys; each key keeps its direction.
func QualifySort(object string, keys []SortKey) ([]SortKey, error) {
	if keys == nil {
		return nil, nil
	}
	out := make([]SortKey, len(keys))
	for i, k := range keys {
		q, err := qualify(object, k.Field)
		if err != nil {
			return nil, err
		}
		out[i] = SortKey{Field: q, Desc: k.Desc}
	}
	return out, nil
}

// qualify is name with object in front (see Qualify), refused as too many
// past MaxHops+2 segments.
func qualify(object, name string) (string, error) {
	if first, _, dotted := strings.Cut(name, "."); !dotted || !strings.EqualFold(first, object) {
		name = object + "." + name
	}
	if strings.Count(name, ".")+1 > MaxHops+2 {
		return "", tooMany()
	}
	return name, nil
}

// CheckBatch checks the totals of a batch before any query (D100-47): at
// most MaxBatchLists entries, their page sizes summing to at most rows, and
// their fields and optionalFields entries together at most fields.
func CheckBatch(entries []ListParams, rows, fields int) error {
	if len(entries) > MaxBatchLists {
		return tooMany()
	}
	sumRows, sumFields := 0, 0
	for _, e := range entries {
		sumRows += e.Page.Size
		sumFields += len(e.Fields) + len(e.Optional)
	}
	if sumRows > rows || sumFields > fields {
		return tooMany()
	}
	return nil
}
