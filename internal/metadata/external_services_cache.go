package metadata

import (
	"container/list"
	"sync"

	"salescompel/internal/extsvc"
)

// The External Service model cache (D105-03). Building a registration's
// model reads and walks its whole document, and every catalog load needs the
// models, so the process keeps them by tenant, registration id, revision and
// the row's xmin. A row's revision rises with every change of what its model
// is built from (document, name, status, service binding, operations), and
// every such change rewrites the row. The revision alone can repeat: a load
// inside a deploy's transaction sees the deploy's uncommitted row, and when
// that transaction rolls back the next write takes the same revision again.
// The xmin of the rolled-back write is never reused, so its entry can't be
// served for the later one. The cache is bounded by its number of entries
// and by the weight of its models, and drops the least recently used entry
// first. Its models are shared by every snapshot
// and goroutine that reads them: nothing may change one after it is put.

// modelKey names one version of one registration of one tenant: its
// revision and the xmin of the row that holds it.
type modelKey struct {
	tenant, id    string
	revision, row int64
}

// registration is the key without its revision: the cache holds at most one
// revision of a registration.
func (k modelKey) registration() [2]string { return [2]string{k.tenant, k.id} }

// modelEntry is one cached build. A nil model is a registration whose
// document doesn't build: it is kept, at no weight, so a later load of that
// version neither reads its document again nor logs it again while the entry
// is held.
type modelEntry struct {
	model *extsvc.Model
}

// weight is what the entry counts toward the bound on properties: the
// properties of its types, its operations and their inputs and outputs.
func (e modelEntry) weight() int {
	if e.model == nil {
		return 0
	}
	w := e.model.Properties + len(e.model.Operations)
	for _, o := range e.model.Operations {
		w += len(o.Inputs) + len(o.Outputs)
	}
	return w
}

// cacheItem is the value of one element of modelCache.order.
type cacheItem struct {
	key   modelKey
	entry modelEntry
}

// modelCache is a least-recently-used cache of models, safe for concurrent
// use. Two loads that miss the same key at once may both build; the later
// put replaces the earlier one.
type modelCache struct {
	mu                        sync.Mutex
	maxEntries, maxProperties int
	properties                int
	// order holds the entries, the most recently used in front; items finds
	// a registration's entry, whatever its revision.
	order *list.List
	items map[[2]string]*list.Element
}

// newModelCache returns an empty cache that keeps at most maxEntries entries
// (at least one) holding at most maxProperties properties in total.
func newModelCache(maxEntries, maxProperties int) *modelCache {
	if maxEntries < 1 {
		maxEntries = 1
	}
	return &modelCache{maxEntries: maxEntries, maxProperties: maxProperties,
		order: list.New(), items: make(map[[2]string]*list.Element)}
}

// models is the process's cache, used by LoadSnapshot (D105-03, assumed: the
// bounds). Every load reads all of a tenant's registrations, and least
// recently used misses every time when one tenant has more than the cache
// holds, so the entry bound is above a tenant's 700 registrations
// (extsvc.DefaultLimits) and the weight bound five times a tenant's 400,000
// properties.
var models = newModelCache(2048, 2_000_000)

// get returns the entry of k and marks it the most recently used.
func (c *modelCache) get(k modelKey) (modelEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[k.registration()]
	if !ok {
		return modelEntry{}, false
	}
	it := el.Value.(*cacheItem)
	if it.key != k {
		return modelEntry{}, false
	}
	c.order.MoveToFront(el)
	return it.entry, true
}

// put stores e under k as the most recently used entry, replacing whatever
// version of the same registration it held, and drops the least recently
// used entries until both bounds hold. An entry heavier than the bound on
// properties is not kept. A put never keeps the held version over k's: that
// version may be one a rolled-back transaction wrote, which no later load
// would ever hit, and a load in an older transaction that replaces a newer
// entry only costs the next load of the newer version a miss.
func (c *modelCache) put(k modelKey, e modelEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[k.registration()]; ok {
		c.remove(el)
	}
	if e.weight() > c.maxProperties {
		return
	}
	c.items[k.registration()] = c.order.PushFront(&cacheItem{key: k, entry: e})
	c.properties += e.weight()
	for c.order.Len() > c.maxEntries || c.properties > c.maxProperties {
		c.remove(c.order.Back())
	}
}

// remove drops the entry el. The caller holds c.mu.
func (c *modelCache) remove(el *list.Element) {
	it := c.order.Remove(el).(*cacheItem)
	delete(c.items, it.key.registration())
	c.properties -= it.entry.weight()
}

// size returns the number of entries and the properties they hold.
func (c *modelCache) size() (entries, properties int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.order.Len(), c.properties
}
