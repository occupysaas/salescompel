package platform

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"salescompel/internal/contract"
	"salescompel/internal/policy"
	"salescompel/internal/search"
	soqleng "salescompel/internal/soql"
)

func searchMalformed() error { return invalid("MALFORMED_SEARCH", "Malformed search") }

// serveSearch handles the two GET-only search resources through one executor.
func serveSearch(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, parts []string) {
	if len(parts) != 1 {
		writeError(w, problem(404, "NOT_FOUND", "Resource not found"))
		return
	}
	if !method(w, r, "GET") {
		return
	}
	values, e := url.ParseQuery(r.URL.RawQuery)
	if e != nil {
		writeError(w, searchMalformed())
		return
	}
	parameterized := parts[0] == "parameterizedSearch"
	var rows []map[string]any
	e = s.within(ctx, p, func(s *Store, p Principal) error {
		var req search.Request
		var e error
		if parameterized {
			req, e = parameterizedRequest(values, p)
		} else {
			req, e = soslRequest(values.Get("q"))
		}
		if e != nil {
			return e
		}
		exec, e := policy.ForAPI(p, "65.0")
		if e != nil {
			return e
		}
		rows, e = search.Execute(ctx, s.tx, exec, *p.Catalog, req)
		return e
	})
	if e != nil {
		writeError(w, searchWireError(e))
		return
	}
	if parameterized {
		ordered := make([]parameterizedRecord, len(rows))
		for i, row := range rows {
			ordered[i] = parameterizedRecord(row)
		}
		writeJSON(w, 200, map[string]any{"searchRecords": ordered})
	} else {
		writeJSON(w, 200, map[string]any{"searchRecords": rows})
	}
}
func soslRequest(text string) (search.Request, error) {
	s, e := soqleng.ParseSearch(text)
	if e != nil {
		return search.Request{}, e
	}
	terms, e := search.ParseTerms(s.Terms)
	if e != nil {
		return search.Request{}, e
	}
	req := search.Request{Terms: terms, In: searchScope(s.In)}
	if s.Limit != nil {
		req.Limit = *s.Limit
		req.LimitSet = true
	}
	for _, q := range s.Returning {
		req.Objects = append(req.Objects, search.ObjectSearch{Query: q})
	}
	return req, nil
}
func searchScope(scope string) search.FieldClass {
	if scope == "ALL" {
		return ""
	}
	return search.FieldClass(strings.ToLower(scope))
}

var searchAPIName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func parameterizedRequest(v url.Values, p Principal) (search.Request, error) {
	terms, e := search.ParseTerms(search.EscapeTerms(v.Get("q")))
	if e != nil {
		return search.Request{}, e
	}
	scope := strings.ToUpper(v.Get("in"))
	switch scope {
	case "", "ALL", "NAME", "EMAIL", "PHONE":
	default:
		return search.Request{}, searchMalformed()
	}
	req := search.Request{Terms: terms, In: searchScope(scope), RankAcrossObjects: true, LimitSet: true}
	overall, e := searchLimit(v, "overallLimit", 2000)
	if e != nil {
		return req, e
	}
	req.Limit = overall
	def, e := searchLimit(v, "defaultLimit", 200)
	if e != nil {
		return req, e
	}
	names := v["sobject"]
	if len(names) == 0 {
		for _, o := range p.Catalog.Objects {
			if o.Searchable && p.Perms.Object(o.Name).Read {
				names = append(names, o.Name)
			}
		}
	}
	seen := map[string]bool{}
	for _, name := range names {
		if !searchAPIName.MatchString(name) {
			return req, searchMalformed()
		}
		if seen[strings.ToLower(name)] {
			continue
		}
		seen[strings.ToLower(name)] = true
		canonical := name
		if object, e := p.Catalog.Object(name); e == nil {
			canonical = object.Name
		}
		// Execute gives unknown and inaccessible objects the same safe error.
		options, e := objectSearchOptions(v, canonical)
		if e != nil {
			return req, e
		}
		q := &soqleng.Query{From: soqleng.Name(canonical), Select: []soqleng.SelectItem{&soqleng.FieldRef{Path: []string{"Id"}}}}
		fields := options.Get("fields")
		if fields != "" {
			for _, field := range strings.Split(fields, ",") {
				field = strings.TrimSpace(field)
				for _, part := range strings.Split(field, ".") {
					if !searchAPIName.MatchString(part) {
						return req, searchMalformed()
					}
				}
				if !strings.EqualFold(field, "Id") {
					q.Select = append(q.Select, &soqleng.FieldRef{Path: strings.Split(field, ".")})
				}
			}
		}
		limit, e := searchLimit(options, "limit", def)
		if e != nil {
			return req, e
		}
		q.Limit = &limit
		req.Objects = append(req.Objects, search.ObjectSearch{Query: q})
	}
	return req, nil
}

// Object prefixes follow the catalog's case-insensitive name resolution. Refuse
// ambiguous case aliases rather than choosing a value by map iteration order.
func objectSearchOptions(v url.Values, object string) (url.Values, error) {
	options := url.Values{}
	for key, values := range v {
		prefix, suffix, ok := strings.Cut(key, ".")
		if !ok || !strings.EqualFold(prefix, object) || (suffix != "fields" && suffix != "limit") {
			continue
		}
		if options.Has(suffix) {
			return nil, searchMalformed()
		}
		options[suffix] = values
	}
	return options, nil
}

func searchLimit(v url.Values, key string, def int) (int, error) {
	if !v.Has(key) {
		return def, nil
	}
	n, e := strconv.Atoi(v.Get(key))
	if e != nil || n < 0 {
		return 0, searchMalformed()
	}
	if n > 2000 {
		n = 2000
	}
	return n, nil
}

// SOQL keeps its own error vocabulary; the search wire uses safe fixed messages.
func searchWireError(e error) error {
	var api *contract.APIError
	if !errors.As(e, &api) {
		return e
	}
	switch api.Code {
	case "INVALID_TYPE":
		return invalid("INVALID_TYPE", "Unsupported object")
	case "INVALID_FIELD":
		return invalid("INVALID_FIELD", "Field is unavailable")
	case "MALFORMED_QUERY", "INVALID_QUERY_FILTER_OPERATOR", "QUERY_TOO_COMPLICATED":
		return searchMalformed()
	}
	return e
}

// Id precedes every requested field on the parameterizedSearch wire, including
// fields such as Email that encoding/json would otherwise sort ahead of Id.
type parameterizedRecord map[string]any

func (row parameterizedRecord) MarshalJSON() ([]byte, error) {
	attributes, e := json.Marshal(row["attributes"])
	if e != nil {
		return nil, e
	}
	id, e := json.Marshal(row["Id"])
	if e != nil {
		return nil, e
	}
	rest := map[string]any{}
	for k, v := range row {
		if k != "attributes" && k != "Id" {
			rest[k] = v
		}
	}
	fields, e := json.Marshal(rest)
	if e != nil {
		return nil, e
	}
	out := append([]byte(`{"attributes":`), attributes...)
	out = append(out, `,"Id":`...)
	out = append(out, id...)
	if len(rest) > 0 {
		out = append(out, ',')
		out = append(out, fields[1:len(fields)-1]...)
	}
	return append(out, '}'), nil
}
