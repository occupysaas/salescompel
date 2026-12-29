package uiapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"salescompel/internal/metadata"
	"salescompel/internal/records"
	"salescompel/internal/search"
	"salescompel/internal/soql"
)

// The lookup search types (D100-39 to D100-41), matched exactly, case
// included.
const (
	LookupRecent    = "Recent"
	LookupTypeAhead = "TypeAhead"
	LookupSearch    = "Search"
)

// The fewest characters of q per search type (D100-40, D100-41).
const (
	minTypeAhead = 3
	minSearch    = 2
	// minSearchWord is the fewest characters, * aside, of a word the search
	// parser takes (search.ParseTerms); SearchTerms drops shorter ones.
	minSearchWord = 2
)

// LookupRequest is a checked lookup: the search type, q as given, the one
// targetApiName asked for ("" for every target), the search terms of a
// Search, and the page.
type LookupRequest struct {
	Type, Q, Target string
	Terms           search.Terms
	Page            Page
}

// ParseLookup reads the query parameters and the body of POST
// lookups/{object}/{field} (D100-38 to D100-44, D100-46) before anything is
// read. Each parameter counts by its last value (D99-45). searchType is
// Recent (when absent), TypeAhead or Search; q is at most MaxLookupQuery
// characters for every type, at least 3 for TypeAhead and 2 for Search; a
// non-empty orderBy is refused (G100-12); page and pageSize are checked with
// pg (ParseLookupPage). A searchType, targetApiName, page or pageSize given
// empty is refused. Other parameters are ignored (D100-48). The body is
// checked by checkLookupBody. Every refusal is a fixed body that never
// repeats the request.
func ParseLookup(q url.Values, body io.Reader, pg Paging) (LookupRequest, error) {
	req := LookupRequest{Type: LookupRecent}
	typ, has, err := lookupParam(q, "searchType")
	if err != nil {
		return LookupRequest{}, err
	}
	if has {
		switch typ {
		case LookupRecent, LookupTypeAhead, LookupSearch:
			req.Type = typ
		default:
			return LookupRequest{}, illegalValue()
		}
	}
	req.Q = lastValue(q["q"])
	if err = CheckLookupQuery(req.Q); err != nil {
		return LookupRequest{}, err
	}
	// The tree is built directly, so the lexers' refusal of such text never
	// runs: invalid UTF-8 or a NUL byte would reach the database (and answer
	// 500) instead of the client's 400.
	if !utf8.ValidString(req.Q) || strings.ContainsRune(req.Q, 0) {
		return LookupRequest{}, illegalValue()
	}
	n := utf8.RuneCountInString(req.Q)
	switch req.Type {
	case LookupTypeAhead:
		if n < minTypeAhead {
			return LookupRequest{}, illegalValue()
		}
	case LookupSearch:
		if n < minSearch {
			return LookupRequest{}, illegalValue()
		}
		if req.Terms, err = SearchTerms(req.Q); err != nil {
			return LookupRequest{}, err
		}
	}
	// G100-12: no lookup orderBy, so a client never takes our order for the
	// one it asked for (D100-46).
	if lastValue(q["orderBy"]) != "" {
		return LookupRequest{}, illegalValue()
	}
	if req.Target, _, err = lookupParam(q, "targetApiName"); err != nil {
		return LookupRequest{}, err
	}
	page, err := PageValue(q, "page")
	if err != nil {
		return LookupRequest{}, err
	}
	size, err := PageValue(q, "pageSize")
	if err != nil {
		return LookupRequest{}, err
	}
	if req.Page, err = ParseLookupPage(page, size, pg); err != nil {
		return LookupRequest{}, err
	}
	if err = checkLookupBody(body); err != nil {
		return LookupRequest{}, err
	}
	return req, nil
}

// lookupParam is the last value of the parameter name and whether it was
// given; a present but empty last value is refused.
func lookupParam(q url.Values, name string) (string, bool, error) {
	values, has := q[name]
	if !has {
		return "", false, nil
	}
	v := lastValue(values)
	if v == "" {
		return "", false, illegalValue()
	}
	return v, true, nil
}

// checkLookupBody checks the body of a lookup (D100-42), read as
// DecodeListBody reads its object: anything but one JSON object is
// JSON_PARSER_ERROR, a member given twice is refused. sourceRecord is the
// only member; absent or null, there is no source record. Otherwise it is an
// object whose members are fields (required, an object holding the key Id)
// and optionally apiName and allowSaveOnDuplicate, whose values are ignored.
// Id is null or a well-formed id; it is never looked up, so a hidden or
// another tenant's id answers as null does. Other keys of fields are unused
// (no lookup filters, G100-13). A member given twice inside sourceRecord or
// fields is refused as well. Every other refusal is the one INVALID_INPUT
// body.
func checkLookupBody(body io.Reader) error {
	if body == nil {
		return bodyNotObject()
	}
	members, repeated, err := readMemberSet(body)
	if err != nil {
		return err
	}
	if repeated {
		return bodyInvalid()
	}
	for name := range members {
		if name != "sourceRecord" {
			return bodyInvalid()
		}
	}
	raw, has := members["sourceRecord"]
	if !has || isNull(raw) {
		return nil
	}
	if !validSourceRecord(raw) {
		return bodyInvalid()
	}
	return nil
}

// validSourceRecord reports whether raw is a sourceRecord checkLookupBody
// accepts.
func validSourceRecord(raw json.RawMessage) bool {
	members, ok := objectMembers(raw)
	if !ok {
		return false
	}
	for name := range members {
		switch name {
		case "fields", "apiName", "allowSaveOnDuplicate":
		default:
			return false
		}
	}
	fields, ok := objectMembers(members["fields"])
	if !ok {
		return false
	}
	id, has := fields["Id"]
	if !has {
		return false
	}
	if isNull(id) {
		return true
	}
	var s string
	if json.Unmarshal(id, &s) != nil {
		return false
	}
	_, err := ParseIDs(s, 1)
	return err == nil
}

// objectMembers decodes raw as one JSON object with no member given twice.
func objectMembers(raw json.RawMessage) (map[string]json.RawMessage, bool) {
	members, repeated, err := readMemberSet(bytes.NewReader(raw))
	return members, err == nil && !repeated
}

// SearchTerms are the search terms of a lookup Search (D100-41): the words
// of q (split at white space) that hold at least two characters besides *,
// each made literal (search.EscapeTerms: wildcards, operators and keywords
// are data), with the implied wildcard put back on the last one, so it
// matches as a prefix. A shorter word, which the search parser refuses, is
// dropped, so "Acme C" searches as "Acme" while the caller types. A q with
// no such word has no terms: the zero search.Terms, which a searched target
// answers with no record. Terms the parser still refuses answer the fixed
// ILLEGAL_QUERY_PARAMETER_VALUE.
func SearchTerms(q string) (search.Terms, error) {
	var words []string
	for _, w := range strings.FieldsFunc(q, unicode.IsSpace) {
		if utf8.RuneCountInString(strings.ReplaceAll(w, "*", "")) >= minSearchWord {
			words = append(words, search.EscapeTerms(w))
		}
	}
	if len(words) == 0 {
		return search.Terms{}, nil
	}
	terms, err := search.ParseTerms(strings.Join(words, " ") + "*")
	if err != nil {
		return search.Terms{}, illegalValue()
	}
	return terms, nil
}

// FieldTargets are the lookup field of o called field, matched without
// regard to case among o's fields (the caller's describe), and the objects
// it points to as the caller sees them (D100-38): the real objects of its
// ReferenceTo, in order, each that d describes under the name d gives, each
// once. The source object itself is kept (Account.ParentId points to
// Account); a name-traversable field gives its real targets, never the
// generic Name object. ok is false for a field o lacks and for one that is
// not a reference, so a hidden, an unknown and a non-reference field answer
// alike. A field with no visible target has none.
func FieldTargets(o records.Object, field string, d Describer) (metadata.Field, []string, bool) {
	f, ok := fieldOf(o, field)
	if !ok || f.Type != "reference" {
		return metadata.Field{}, nil, false
	}
	out := []string{}
	seen := map[string]bool{}
	for _, target := range f.ReferenceTo {
		t, ok := d(target)
		if !ok || seen[strings.ToLower(t.Name)] {
			continue
		}
		seen[strings.ToLower(t.Name)] = true
		out = append(out, t.Name)
	}
	return f, out, true
}

// NarrowTargets is the one target of targets that target names, matched
// without regard to case, or every target when target is "". A name that
// is not a visible target, a hidden one included, answers the fixed
// ILLEGAL_QUERY_PARAMETER_VALUE (D100-38).
func NarrowTargets(targets []string, target string) ([]string, error) {
	if target == "" {
		return targets, nil
	}
	for _, t := range targets {
		if strings.EqualFold(t, target) {
			return []string{t}, nil
		}
	}
	return nil, illegalValue()
}

// LookupNameField is the first name field of the caller's describe td
// (D100-40, D100-43); ok is false when td has none the caller can read.
func LookupNameField(td records.Object) (string, bool) {
	names := nameFields(td)
	if len(names) == 0 {
		return "", false
	}
	return names[0], true
}

// LookupPaths are the paths a lookup record holds: Id and the target's name
// field (D100-43).
func LookupPaths(object, name string) []Path {
	return []Path{{Object: object, Hops: []string{"Id"}}, {Object: object, Hops: []string{name}}}
}

// likeEscaper encodes a LIKE pattern: a backslash, % and _ are matched
// literally.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// likePrefix is the LIKE literal that matches values starting with q: q is
// its only content, every wildcard in it escaped (D100-40).
func likePrefix(q string) soql.Literal {
	return soql.Literal{Kind: soql.LitString, Text: q + "%", Pattern: likeEscaper.Replace(q) + "%"}
}

// TypeAheadQuery builds the tree of a TypeAhead page of object (D100-40):
// RecordQuery's selection of paths, WHERE name LIKE q with q a literal
// prefix, ORDER BY name, then Id, so pages are stable, LIMIT one row more
// than the page to tell whether another follows, and the page's OFFSET. q
// enters the tree only as that literal. It is nil for an object d does not
// describe or a name field its describe lacks.
func TypeAheadQuery(object, name, q string, p Page, paths []Path, d Describer) *soql.Query {
	base := RecordQuery(object, nil, paths, d, false)
	if base == nil {
		return nil
	}
	root, _ := d(object)
	f, ok := fieldOf(root, name)
	if !ok {
		return nil
	}
	base.Where = &soql.Compare{Left: &soql.FieldRef{Path: []string{f.Name}}, Op: "LIKE", Right: likePrefix(q)}
	base.OrderBy = []soql.OrderItem{
		{Value: &soql.FieldRef{Path: []string{f.Name}}},
		{Value: &soql.FieldRef{Path: []string{"Id"}}},
	}
	limit, offset := p.Size+1, p.Offset
	base.Limit, base.Offset = &limit, &offset
	return base
}

// SearchQuery builds the tree a Search hands to search.Execute for object
// (D100-41): RecordQuery's selection of paths, no WHERE, LIMIT one row more
// than the page and the page's OFFSET, which search counts in rows the
// caller can see. It is nil for an object d does not describe.
func SearchQuery(object string, p Page, paths []Path, d Describer) *soql.Query {
	base := RecordQuery(object, nil, paths, d, false)
	if base == nil {
		return nil
	}
	base.Where = nil
	limit, offset := p.Size+1, p.Offset
	base.Limit, base.Offset = &limit, &offset
	return base
}

// LookupCollection is one target's results (Shapes, "Lookup results"): the
// keys of a List Record Collection, its tokens page numbers. currentPageToken
// is the page's number, nextPageToken the next one's when more is set and
// its first row is within MaxOffset, previousPageToken the previous one's or
// null on page 1. searchTerm is q, or nil for Recent. fields and
// optionalFields are empty; the URLs, listInfoETag, listReference, sortBy and
// where are null.
func LookupCollection(p Page, recs []Record, more bool, searchTerm any) map[string]any {
	if recs == nil {
		recs = []Record{}
	}
	page := 1
	if p.Size > 0 {
		page = p.Offset/p.Size + 1
	}
	out := map[string]any{
		"count":             len(recs),
		"currentPageToken":  strconv.Itoa(page),
		"currentPageUrl":    nil,
		"fields":            []string{},
		"listInfoETag":      nil,
		"listReference":     nil,
		"nextPageToken":     nil,
		"nextPageUrl":       nil,
		"optionalFields":    []string{},
		"pageSize":          p.Size,
		"previousPageToken": nil,
		"previousPageUrl":   nil,
		"records":           recs,
		"searchTerm":        searchTerm,
		"sortBy":            nil,
		"where":             nil,
	}
	if more && p.Offset+p.Size <= MaxOffset {
		out["nextPageToken"] = strconv.Itoa(page + 1)
	}
	if page > 1 {
		out["previousPageToken"] = strconv.Itoa(page - 1)
	}
	return out
}

// Lookup is the answer of a lookup (Shapes, "Lookup results"): results by
// target, and the field's metadata, keyed by its name, with targetInfo for
// each target. Names are those of the caller's describe. No lookup filter,
// layout or secondary field is served (G100-13, G100-21).
func Lookup(results map[string]map[string]any, objectName string, f metadata.Field, targets []string) map[string]any {
	if results == nil {
		results = map[string]map[string]any{}
	}
	info := map[string]any{}
	for _, t := range targets {
		info[t] = map[string]any{
			"advancedLookupInfo": nil,
			"errorMessages":      []any{},
			"fullSearchInfo":     nil,
			"objectApiName":      t,
			"suggestionsInfo":    nil,
		}
	}
	return map[string]any{
		"lookupResults": results,
		"metadata": map[string]any{
			f.Name: map[string]any{
				"fieldApiName":   f.Name,
				"objectApiName":  objectName,
				"secondaryField": nil,
				"targetInfo":     info,
			},
		},
	}
}
