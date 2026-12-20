package duplicates

import (
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/mdapi"
)

// Set holds a tenant's duplicate rules and matching rules: the deployed ones
// and the standard ones a deployed rule of the same name doesn't replace.
type Set struct {
	Duplicate []DuplicateRule // by object, then sort order, then name
	Matching  []MatchingRule
	byObject  map[string][]DuplicateRule
	matching  map[string]MatchingRule
}

// Stored is a deployed component as the metadata store keeps it.
type Stored struct {
	Type, FullName string
	Content        []byte
}

// Types lists the metadata types that hold these rules.
var Types = []string{"DuplicateRule", "MatchingRule", "MatchingRules"}

// Build merges the deployed components with the standard rules. A component
// that can't be read is left out: it was stored before these rules ran.
func Build(stored []Stored) *Set {
	s := &Set{byObject: map[string][]DuplicateRule{}, matching: map[string]MatchingRule{}}
	for _, c := range stored {
		n, err := mdapi.ParseTree(c.FullName, c.Content)
		if err != nil {
			continue
		}
		if c.Type == "DuplicateRule" {
			if r, err := ParseDuplicateRule(c.FullName, n); err == nil {
				s.Duplicate = append(s.Duplicate, r)
			}
			continue
		}
		rules, _ := ParseMatchingRules(c.FullName, n)
		for _, r := range rules {
			s.matching[strings.ToLower(r.FullName())] = r
		}
	}
	for _, r := range StandardMatchingRules() {
		key := strings.ToLower(r.FullName())
		if deployed, ok := s.matching[key]; ok {
			r.Active = deployed.Active // the criteria of a standard rule are fixed
		}
		s.matching[key] = r
	}
	for _, r := range StandardDuplicateRules() {
		if !slices.ContainsFunc(s.Duplicate, func(d DuplicateRule) bool { return strings.EqualFold(d.FullName(), r.FullName()) }) {
			s.Duplicate = append(s.Duplicate, r)
		}
	}
	slices.SortFunc(s.Duplicate, func(a, b DuplicateRule) int {
		if c := strings.Compare(strings.ToLower(a.Object), strings.ToLower(b.Object)); c != 0 {
			return c
		}
		if a.SortOrder != b.SortOrder {
			return a.SortOrder - b.SortOrder
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	for _, r := range s.Duplicate {
		if r.Runs() {
			key := strings.ToLower(r.Object)
			s.byObject[key] = append(s.byObject[key], r)
		}
	}
	for _, r := range s.matching {
		s.Matching = append(s.Matching, r)
	}
	slices.SortFunc(s.Matching, func(a, b MatchingRule) int {
		return strings.Compare(strings.ToLower(a.FullName()), strings.ToLower(b.FullName()))
	})
	return s
}

// For returns the duplicate rules that check saves of object, in order.
func (s *Set) For(object string) []DuplicateRule { return s.byObject[strings.ToLower(object)] }

// MatchingRule finds a matching rule by object and developer name.
func (s *Set) MatchingRule(object, name string) (MatchingRule, bool) {
	r, ok := s.matching[strings.ToLower(object+"."+name)]
	return r, ok
}

// DB reads the metadata store.
type DB interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// ReadStored reads a tenant's deployed rule components.
func ReadStored(ctx context.Context, db DB, tenant string) ([]Stored, error) {
	rows, err := db.Query(ctx, `select type,full_name,content from sc_setup.metadata_components where tenant_id=$1 and type=any($2) order by type,full_name`, tenant, Types)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (c Stored, err error) {
		return c, row.Scan(&c.Type, &c.FullName, &c.Content)
	})
}

// cache keeps each tenant's rules for its latest catalog revision. Every
// deploy raises the revision in the transaction that changes the rules.
var cache = struct {
	sync.Mutex
	entries map[string]cached
}{entries: map[string]cached{}}

type cached struct {
	revision int64
	set      *Set
}

const cacheTenants = 4096

// Load returns the tenant's rules for a catalog revision.
func Load(ctx context.Context, db DB, tenant string, revision int64) (*Set, error) {
	cache.Lock()
	entry, ok := cache.entries[tenant]
	cache.Unlock()
	if ok && entry.revision == revision {
		return entry.set, nil
	}
	stored, err := ReadStored(ctx, db, tenant)
	if err != nil {
		return nil, err
	}
	set := Build(stored)
	cache.Lock()
	defer cache.Unlock()
	if _, known := cache.entries[tenant]; !known && len(cache.entries) >= cacheTenants {
		for other := range cache.entries { // make room: drop one other tenant
			delete(cache.entries, other)
			break
		}
	}
	if current, ok := cache.entries[tenant]; !ok || current.revision <= revision {
		cache.entries[tenant] = cached{revision, set}
	}
	return set, nil
}
