package validation

import (
	"context"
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
type entry struct {
	rules    []Rule
	compiled []Compiled
}

var cache = struct {
	sync.Mutex
	entries map[cacheKey]entry
}{entries: make(map[cacheKey]entry)}

// Active returns field errors before page errors, each ordered by folded then exact name.
// Active must not be called inside a transaction that writes the catalog.
// Read through the caller's transaction even on a compile-cache hit: two
// transactions can see different rows for a revision that hasn't committed.
func Active(ctx context.Context, tx formula.Querier, snap *metadata.Snapshot, object string) ([]Compiled, error) {
	obj, err := snap.Object(object)
	if err != nil {
		return nil, err
	}
	rules, err := List(ctx, tx, snap.Tenant, obj.Name)
	if err != nil {
		return nil, err
	}
	key := cacheKey{snap.Tenant, strings.ToLower(obj.Name), snap.Revision}
	cache.Lock()
	e, ok := cache.entries[key]
	cache.Unlock()
	if ok && slices.Equal(e.rules, rules) {
		return slices.Clone(e.compiled), nil
	}
	var fields, pages []Compiled
	for _, r := range rules {
		if !r.Active {
			continue
		}
		checked, p := Check(snap, r)
		if len(p) > 0 {
			continue
		}
		c := Compiled{r, checked}
		if r.DisplayField != "" {
			fields = append(fields, c)
		} else {
			pages = append(pages, c)
		}
	}
	compiled := append(fields, pages...)
	cache.Lock()
	for existing := range cache.entries {
		if existing.tenant == key.tenant && existing.revision < key.revision {
			delete(cache.entries, existing)
		}
	}
	if len(cache.entries) >= 1000 {
		clear(cache.entries)
	}
	cache.entries[key] = entry{rules, compiled}
	cache.Unlock()
	return slices.Clone(compiled), nil
}

func clearTenantCache(tenant string) {
	cache.Lock()
	defer cache.Unlock()
	for key := range cache.entries {
		if key.tenant == tenant {
			delete(cache.entries, key)
		}
	}
}
