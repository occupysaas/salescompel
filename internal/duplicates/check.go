package duplicates

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"salescompel/internal/contract"
	"salescompel/internal/metadata"
)

// Options are the settings of a request's Duplicate Rule Header.
type Options struct{ AllowSave, IncludeRecordDetails, RunAsCurrentUser bool }

// ParseHeader reads "allowSave=true; includeRecordDetails=true". Every
// setting is false unless it is given as true.
func ParseHeader(value string) (o Options) {
	for _, part := range strings.FieldsFunc(value, func(r rune) bool { return r == ';' || r == ',' }) {
		name, v, _ := strings.Cut(part, "=")
		on := strings.EqualFold(strings.TrimSpace(v), "true")
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "allowsave":
			o.AllowSave = on
		case "includerecorddetails":
			o.IncludeRecordDetails = on
		case "runascurrentuser":
			o.RunAsCurrentUser = on
		}
	}
	return o
}

type optionsKey struct{}

// WithOptions carries a request's settings to the saves it makes.
func WithOptions(ctx context.Context, o Options) context.Context {
	return context.WithValue(ctx, optionsKey{}, o)
}

func options(ctx context.Context) Options {
	o, _ := ctx.Value(optionsKey{}).(Options)
	return o
}

// Code is the error code of a save that duplicate rules refuse.
const Code = "DUPLICATES_DETECTED"

// Result is the duplicateResult member of that error.
type Result struct {
	AllowSave     bool          `json:"allowSave"`
	DuplicateRule string        `json:"duplicateRule"`
	EntityType    string        `json:"duplicateRuleEntityType"`
	ErrorMessage  string        `json:"errorMessage"`
	MatchResults  []MatchResult `json:"matchResults"`
}

// MatchResult holds what one matching rule found.
type MatchResult struct {
	EntityType   string        `json:"entityType"`
	Errors       []any         `json:"errors"`
	MatchEngine  string        `json:"matchEngine"`
	MatchRecords []MatchRecord `json:"matchRecords"`
	Rule         string        `json:"rule"`
	Size         int           `json:"size"`
	Success      bool          `json:"success"`
}

// MatchRecord is one existing record the saved record duplicates.
type MatchRecord struct {
	AdditionalInformation []any          `json:"additionalInformation"`
	FieldDiffs            []FieldDiff    `json:"fieldDiffs"`
	MatchConfidence       float64        `json:"matchConfidence"`
	Record                map[string]any `json:"record"`
}

// FieldDiff says how a field of the matching rule compares.
type FieldDiff struct {
	Difference string `json:"difference"`
	Name       string `json:"name"`
}

// Row gives the values of the record being saved.
type Row interface {
	New(field string) any
	Old(field string) any
}

// Env is what a check needs from the save. Query runs a SOQL statement as
// the saving user, or without sharing and field permissions when system is
// set.
type Env struct {
	Catalog *metadata.Snapshot
	Query   func(ctx context.Context, system bool, soql string) ([]map[string]any, error)
}

const (
	candidatePage  = 200   // candidates read by one query
	candidateLimit = 10000 // candidates compared for one group of a matching rule
	matchLimit     = 100   // duplicates reported for one matching rule
)

// Check runs the duplicate rules of object for a create or an update. It
// returns nil when the save may go on, and a DUPLICATES_DETECTED error with
// its Result when a rule blocks the save or its alert was not accepted.
func (s *Set) Check(ctx context.Context, env Env, object, op, id string, row Row) error {
	opts := options(ctx)
	accepted := false
	for _, rule := range s.For(object) {
		act := rule.OnInsert
		if op != "create" {
			act = rule.OnUpdate
		}
		if !act.Block && (!act.Alert || accepted) {
			// Only the report, which is not built; or an alert after one
			// the caller already accepted for this record.
			continue
		}
		result := Result{AllowSave: !act.Block, DuplicateRule: rule.Name, EntityType: rule.Object, ErrorMessage: rule.AlertText, MatchResults: []MatchResult{}}
		if result.ErrorMessage == "" {
			result.ErrorMessage = DefaultAlert
		}
		for _, link := range rule.Matches {
			matching, ok := s.MatchingRule(link.Object, link.Rule)
			if !ok || !matching.Active {
				continue
			}
			found, err := s.find(ctx, env, rule, link, matching, op, id, row, opts)
			if err != nil {
				return err
			}
			if len(found) > 0 {
				engine := "ExactMatchEngine"
				if slices.ContainsFunc(matching.Items, func(i Item) bool { return i.Method.Fuzzy() }) {
					engine = "FuzzyMatchEngine"
				}
				result.MatchResults = append(result.MatchResults, MatchResult{
					EntityType: matching.Object, Errors: []any{}, MatchEngine: engine, MatchRecords: found, Rule: matching.Name, Size: len(found), Success: true,
				})
			}
		}
		if len(result.MatchResults) == 0 {
			continue
		}
		if !act.Block && opts.AllowSave {
			// The alert was accepted. Later alerts skip the record, but a
			// rule that blocks is still checked: accepting an alert must
			// not be a way past a block.
			accepted = true
			continue
		}
		return &contract.APIError{Status: 400, Code: Code, Message: result.ErrorMessage, DuplicateResult: result}
	}
	return nil
}

func (s *Set) find(ctx context.Context, env Env, rule DuplicateRule, link RuleMatch, matching MatchingRule, op, id string, row Row, opts Options) ([]MatchRecord, error) {
	target, err := env.Catalog.Object(matching.Object)
	if err != nil {
		return nil, nil
	}
	source, err := env.Catalog.Object(rule.Object)
	if err != nil {
		return nil, nil
	}
	same := strings.EqualFold(source.Name, target.Name)
	// Use the catalog's spelling of every field, and leave out a rule that
	// names a field the catalog no longer has: nothing unchecked reaches a
	// query.
	items := make([]Item, len(matching.Items))
	for i, item := range matching.Items {
		name, ok := resolve(env.Catalog, target, item.Field)
		if !ok {
			return nil, nil
		}
		items[i] = item
		items[i].Field = name
	}
	system := rule.BypassSharing && !opts.RunAsCurrentUser
	in := input{ctx: ctx, env: env, source: source, row: row, system: system, values: make([]string, len(items))}
	changed := op == "create"
	for i, item := range matching.Items {
		field := item.Field
		if mapped := link.Mapping[strings.ToLower(field)]; mapped != "" {
			field = mapped
		}
		field, ok := resolve(env.Catalog, source, field)
		if !ok {
			continue // the saved record has no such field: blank
		}
		var moved bool
		if in.values[i], moved, err = in.value(field); err != nil {
			return nil, err
		}
		changed = changed || moved
	}
	if !changed {
		return nil, nil // an edit runs a rule only when it changes one of its fields
	}
	matching.Items = items
	groups := candidates(target, matching, in.values)
	if len(groups) == 0 {
		return nil, nil
	}
	fields := []string{"Id"}
	add := func(name string) {
		if !slices.ContainsFunc(fields, func(f string) bool { return strings.EqualFold(f, name) }) {
			fields = append(fields, name)
		}
	}
	for _, f := range target.Fields {
		if f.NameField {
			add(f.Name)
		}
	}
	for _, item := range matching.Items {
		add(item.Field)
	}
	search := "SELECT " + strings.Join(fields, ", ") + " FROM " + target.Name + " WHERE "
	seen := map[string]bool{}
	var out []MatchRecord
	for _, where := range groups {
		if strings.EqualFold(target.Name, "Lead") {
			where = "(" + where + ") AND IsConverted = false"
		}
		if same && id != "" {
			where = "(" + where + ") AND Id != '" + quote(id) + "'"
		}
		after := ""
		for read := 0; ; {
			page := where
			if after != "" {
				page = "(" + where + ") AND Id > '" + quote(after) + "'"
			}
			records, err := env.Query(ctx, system, fmt.Sprintf("%s%s ORDER BY Id LIMIT %d", search, page, candidatePage))
			if err != nil {
				var api *contract.APIError
				if !system && errors.As(err, &api) && slices.Contains(accessCodes, api.Code) {
					// A user who can't read the object or a field of the matching
					// rule gets no duplicates from it, as documented.
					return nil, nil
				}
				return nil, err
			}
			for _, record := range records {
				after, _ = record["Id"].(string)
				if seen[after] {
					continue
				}
				seen[after] = true
				existing := make([]string, len(matching.Items))
				for i, item := range matching.Items {
					existing[i] = canonical(env.Catalog, target, item.Field, str(lookup(record, item.Field)))
				}
				diffs, confidence, ok := matching.match(in.values, existing)
				if !ok {
					continue
				}
				view := map[string]any{"attributes": record["attributes"], "Id": record["Id"]}
				if system {
					// A search without sharing names the record and nothing else:
					// no field values and no field-by-field comparison of a record
					// the saving user may not be able to read.
					diffs = []FieldDiff{}
				} else if opts.IncludeRecordDetails {
					view = record
				}
				out = append(out, MatchRecord{AdditionalInformation: []any{}, FieldDiffs: diffs, MatchConfidence: confidence, Record: view})
				if len(out) == matchLimit {
					return out, nil
				}
			}
			read += len(records)
			if len(records) < candidatePage || after == "" {
				break
			}
			if read >= candidateLimit {
				slog.WarnContext(ctx, "duplicate search stopped at its candidate limit", "object", target.Name, "rule", matching.Name, "compared", read)
				break
			}
		}
	}
	return out, nil
}

// accessCodes are the errors of a query on an object or field the user can't
// read.
var accessCodes = []string{"INVALID_FIELD", "INVALID_TYPE", "INSUFFICIENT_ACCESS", "INSUFFICIENT_ACCESS_OR_READONLY"}

// resolve returns the catalog's spelling of a field of o, or of a parent
// path such as "Account.Name", and whether it exists.
func resolve(catalog *metadata.Snapshot, o metadata.Object, path string) (string, bool) {
	relation, rest, isPath := strings.Cut(path, ".")
	for _, f := range o.Fields {
		if !isPath {
			if strings.EqualFold(f.Name, path) {
				return f.Name, true
			}
			continue
		}
		if f.RelationshipName == nil || !strings.EqualFold(*f.RelationshipName, relation) || len(f.ReferenceTo) != 1 {
			continue
		}
		if parent, err := catalog.Field(f.ReferenceTo[0], rest); err == nil {
			return *f.RelationshipName + "." + parent.Name, true
		}
	}
	return "", false
}

// Actionable reports whether a rule of object blocks or alerts on op, so the
// save has something to check.
func (s *Set) Actionable(object, op string) bool {
	return slices.ContainsFunc(s.For(object), func(r DuplicateRule) bool {
		act := r.OnInsert
		if op != "create" {
			act = r.OnUpdate
		}
		return act.Block || act.Alert
	})
}

// match compares the saved record's values with an existing record's, item
// by item, and reports whether any AND group of the rule holds.
func (r MatchingRule) match(saved, existing []string) ([]FieldDiff, float64, bool) {
	if diffs, confidence, ok := r.matchOnce(saved, existing); ok || !r.Standard {
		return diffs, confidence, ok
	}
	// A standard person rule also tries the first and last name swapped.
	first, last := -1, -1
	for i, item := range r.Items {
		switch item.Method {
		case FirstName:
			first = i
		case LastName:
			last = i
		}
	}
	if first < 0 || last < 0 || saved[first] == "" || saved[last] == "" {
		return nil, 0, false
	}
	swapped := slices.Clone(saved)
	swapped[first], swapped[last] = saved[last], saved[first]
	return r.matchOnce(swapped, existing)
}

func (r MatchingRule) matchOnce(saved, existing []string) ([]FieldDiff, float64, bool) {
	matched := make([]bool, len(r.Items))
	diffs := make([]FieldDiff, len(r.Items))
	for i, item := range r.Items {
		var diff string
		matched[i], diff = compare(item.Method, saved[i], existing[i], item.MatchBlanks)
		diffs[i] = FieldDiff{Difference: diff, Name: item.Field}
	}
	best, found := 0.0, false
	for _, group := range r.groups {
		lenient := r.Standard && slices.ContainsFunc(group, func(n int) bool { return r.Items[n-1].Method == email })
		total, ok := 0, true
		for _, n := range group {
			item := r.Items[n-1]
			name := item.Method == FirstName || item.Method == LastName
			switch {
			case matched[n-1]:
				if saved[n-1] == "" {
					total += 100
				} else {
					total += score(item.Method, saved[n-1], existing[n-1])
				}
			case lenient && name && (saved[n-1] == "" || existing[n-1] == ""):
				total += 100 // a blank name is ignored next to a matching email
			default:
				ok = false
			}
		}
		if ok {
			found = true
			best = max(best, float64(total)/float64(len(group)))
		}
	}
	return diffs, best, found
}

// input reads the saved record's values for a matching rule.
type input struct {
	ctx    context.Context
	env    Env
	source metadata.Object
	row    Row
	system bool // read parents without sharing, as the rule's search does
	values []string
}

// value returns a field of the saved record as text and whether the save
// changes it. "Account.Name" reads the parent the record points to.
func (in *input) value(field string) (string, bool, error) {
	relation, rest, path := strings.Cut(field, ".")
	if !path {
		of := func(v any) string { return canonical(in.env.Catalog, in.source, field, str(v)) }
		v := of(in.row.New(field))
		return v, v != of(in.row.Old(field)), nil
	}
	for _, f := range in.source.Fields {
		if f.RelationshipName == nil || !strings.EqualFold(*f.RelationshipName, relation) || len(f.ReferenceTo) != 1 {
			continue
		}
		id := str(in.row.New(f.Name))
		moved := id != str(in.row.Old(f.Name))
		if id == "" {
			return "", moved, nil
		}
		records, err := in.env.Query(in.ctx, in.system, fmt.Sprintf("SELECT %s FROM %s WHERE Id = '%s'", rest, f.ReferenceTo[0], quote(id)))
		var api *contract.APIError
		if !in.system && errors.As(err, &api) && slices.Contains(accessCodes, api.Code) {
			return "", moved, nil // a parent the user can't read compares as blank
		}
		if err != nil || len(records) == 0 {
			return "", moved, err
		}
		return canonical(in.env.Catalog, in.source, field, str(lookup(records[0], rest))), moved, nil
	}
	return "", false, nil
}

// lookup reads a field or a parent path from a query record.
func lookup(record map[string]any, path string) any {
	var v any = record
	for _, part := range strings.Split(path, ".") {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = nil
		for key, value := range m {
			if strings.EqualFold(key, part) {
				v = value
				break
			}
		}
	}
	return v
}

func str(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return v
	case float64:
		return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%f", v), "0"), ".")
	}
	return fmt.Sprint(v)
}
