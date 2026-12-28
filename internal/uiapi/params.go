package uiapi

import (
	"net/http"
	"net/url"
	"strings"

	"salescompel/internal/contract"
)

// Fixed limits (D99-08), checked before any query is built.
const (
	MaxRecordIDs    = 200  // record ids per records/batch and record-ui (assumed)
	MaxObjectNames  = 2000 // object names per object-info/batch (documented)
	MaxFieldEntries = 1000 // entries across fields and optionalFields (assumed)
	MaxHops         = 5    // relationship hops per path, as in SOQL
)

const badParameter = "ILLEGAL_QUERY_PARAMETER_VALUE"

// The refusals below never repeat request text (D99-04): every message is a
// fixed constant, so a hidden and an unknown name answer byte for byte alike.
func illegalValue() error { return contract.Invalid(badParameter, "Invalid query parameter value") }
func malformedID() error  { return contract.Invalid(badParameter, "Invalid record ID") }
func tooMany() error      { return contract.Invalid(badParameter, "Too many values in a query parameter") }
func invalidField() error {
	return contract.Problem(http.StatusBadRequest, "INVALID_FIELD", "Field is unavailable")
}
func missingSelection() error {
	return contract.Invalid("INVALID_INPUT", "Specify fields, optionalFields or layoutTypes")
}

// InvalidField is the one refusal of a field path, for an unknown and a
// hidden field alike (D99-11), also where the query engine refuses a query
// built from checked paths (D99-10).
func InvalidField() error { return invalidField() }

// TooMany is the refusal of more values than a fixed limit allows (D99-08).
func TooMany() error { return tooMany() }

// MalformedID is the one refusal of an id that is not a well-formed id of
// the kind the path names (D99-07). Its message never repeats the id.
func MalformedID() error { return malformedID() }

// NotFound is the one answer for an object, record or id the caller can't
// see or that doesn't exist (D99-05, D99-06). Its message never repeats the
// request (D99-04).
func NotFound() error {
	return contract.Problem(http.StatusNotFound, "NOT_FOUND", "The requested resource does not exist")
}

// RecordParams are the query parameters of a record read.
type RecordParams struct {
	Fields, Optional   []string
	LayoutTypes, Modes []string
	UpdateMRU          bool
}

// ParseFieldList splits the values of a repeated fields or optionalFields
// parameter on commas and checks each name's syntax. An empty value adds
// nothing; an empty element inside a value is refused. Order and duplicates
// are kept. It returns nil when there are no names.
func ParseFieldList(values []string) ([]string, error) {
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
			if _, err := nameSegments(name); err != nil {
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

// ParseRecordParams reads fields, optionalFields, layoutTypes, modes and
// updateMru. Parameters it does not know are ignored; childRelationships and
// pageSize are refused so that a client never takes a missing list for an
// empty one (D99-16).
func ParseRecordParams(q url.Values) (RecordParams, error) {
	var p RecordParams
	for _, refused := range []string{"childRelationships", "pageSize"} {
		if _, ok := q[refused]; ok {
			return RecordParams{}, illegalValue()
		}
	}
	var err error
	if p.Fields, err = ParseFieldList(q["fields"]); err != nil {
		return RecordParams{}, err
	}
	if p.Optional, err = ParseFieldList(q["optionalFields"]); err != nil {
		return RecordParams{}, err
	}
	if len(p.Fields)+len(p.Optional) > MaxFieldEntries {
		return RecordParams{}, tooMany()
	}
	if p.LayoutTypes, err = parseChoices(q["layoutTypes"], map[string]string{"full": "Full"}); err != nil {
		return RecordParams{}, err
	}
	if len(p.LayoutTypes) > 0 { // modes without layoutTypes is ignored (D99-15)
		modes := map[string]string{"view": "View", "edit": "Edit", "create": "Create"}
		if p.Modes, err = parseChoices(q["modes"], modes); err != nil {
			return RecordParams{}, err
		}
		if len(p.Modes) == 0 {
			p.Modes = []string{"View"}
		}
	}
	if p.UpdateMRU, err = parseUpdateMRU(q); err != nil {
		return RecordParams{}, err
	}
	if len(p.Fields) == 0 && len(p.Optional) == 0 && len(p.LayoutTypes) == 0 {
		return RecordParams{}, missingSelection()
	}
	return p, nil
}

// parseUpdateMRU reads updateMru as parseFlag does.
func parseUpdateMRU(q url.Values) (bool, error) { return parseFlag(q, "updateMru") }

// parseFlag reads the flag name: true or false in any case, the last value
// counting; false when absent; any other value is refused.
func parseFlag(q url.Values, name string) (bool, error) {
	on := false
	for _, v := range q[name] {
		switch strings.ToLower(v) {
		case "true":
			on = true
		case "false":
			on = false
		default:
			return false, illegalValue()
		}
	}
	return on, nil
}

// ParseObjectNames splits the object names of object-info/batch. The names
// are returned as given; the lookups decide which ones are unknown.
func ParseObjectNames(raw string) ([]string, error) {
	if raw == "" {
		return nil, illegalValue()
	}
	if strings.Count(raw, ",")+1 > MaxObjectNames {
		return nil, tooMany()
	}
	names := strings.Split(raw, ",")
	for _, name := range names {
		if name == "" {
			return nil, illegalValue()
		}
	}
	return names, nil
}

// parseChoices reads comma lists of case-insensitive keywords into their
// canonical spelling, deduplicated in first-seen order. An empty value adds
// nothing; an empty element or an unknown keyword is refused.
func parseChoices(values []string, allowed map[string]string) ([]string, error) {
	var out []string
	for _, v := range values {
		if v == "" {
			continue
		}
		err := eachElement(v, func(element string) error {
			canonical, ok := allowed[strings.ToLower(element)]
			if !ok {
				return illegalValue()
			}
			for _, have := range out {
				if have == canonical {
					return nil
				}
			}
			out = append(out, canonical)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// eachElement calls fn for every comma-separated element of v without
// building a slice of them. An empty element is refused.
func eachElement(v string, fn func(string) error) error {
	for {
		element, rest, more := strings.Cut(v, ",")
		if element == "" {
			return illegalValue()
		}
		if err := fn(element); err != nil {
			return err
		}
		if !more {
			return nil
		}
		v = rest
	}
}

// nameSegments checks a requested name against the grammar
// Object(.Relationship)*.Field, each segment a letter followed by letters,
// digits or underscores, and returns its number of segments. A name with
// more than MaxHops relationship hops is refused as too many.
func nameSegments(name string) (int, error) {
	segments, atStart := 1, true
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c == '.':
			if atStart {
				return 0, illegalValue()
			}
			segments++
			atStart = true
		case c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z':
			atStart = false
		case c >= '0' && c <= '9' || c == '_':
			if atStart {
				return 0, illegalValue()
			}
		default:
			return 0, illegalValue()
		}
	}
	if atStart || segments < 2 {
		return 0, illegalValue()
	}
	if segments > MaxHops+2 {
		return 0, tooMany()
	}
	return segments, nil
}
