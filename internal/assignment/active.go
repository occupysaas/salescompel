package assignment

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"

	"salescompel/internal/formula"
	"salescompel/internal/metadata"
)

type cacheKey struct {
	tenant, object string
	revision       int64
}

// cached holds the rule as read and the parsed filter of each entry, nil
// where the filter does not parse.
type cached struct {
	rule    Rule
	filters []*Expr
}

var cache = struct {
	sync.Mutex
	entries map[cacheKey]cached
}{entries: make(map[cacheKey]cached)}

// Active returns the object's active rule, nil when it has none, with each
// entry's boolean filter parsed (Entry.Filter). The rule is read through the
// caller's transaction every time, even on a cache hit, because two
// transactions can see different rows for a revision that hasn't committed;
// only the parsed filters are cached per tenant, object and snap.Revision,
// and only for the very rule just read.
func Active(ctx context.Context, q formula.Querier, snap *metadata.Snapshot, object string) (*Rule, error) {
	obj, err := snap.Object(object)
	if err != nil {
		return nil, err
	}
	rules, err := load(ctx, q, `r.tenant_id=$1 AND lower(r.sobject_type)=lower($2) AND r.active`, snap.Tenant, obj.Name)
	if err != nil {
		return nil, err
	}
	switch len(rules) {
	case 0:
		return nil, nil
	case 1:
	default:
		return nil, fmt.Errorf("%w for %s", ErrTwoActive, obj.Name)
	}
	rule := rules[0]
	key := cacheKey{snap.Tenant, strings.ToLower(obj.Name), snap.Revision}
	cache.Lock()
	c, ok := cache.entries[key]
	cache.Unlock()
	if !ok || !reflect.DeepEqual(c.rule, rule) {
		c = cached{rule: rule, filters: make([]*Expr, len(rule.Entries))}
		for i, e := range rule.Entries {
			if x, err := ParseBooleanFilter(e.BooleanFilter, len(e.Criteria)); err == nil {
				c.filters[i] = &x
			}
		}
		cache.Lock()
		for existing := range cache.entries {
			if existing.tenant == key.tenant && existing.revision < key.revision {
				delete(cache.entries, existing)
			}
		}
		if len(cache.entries) >= 1000 {
			clear(cache.entries)
		}
		cache.entries[key] = c
		cache.Unlock()
	}
	out := rule
	out.Entries = slices.Clone(rule.Entries)
	for i := range out.Entries {
		out.Entries[i].Criteria = slices.Clone(out.Entries[i].Criteria)
		out.Entries[i].filter = c.filters[i]
	}
	return &out, nil
}
