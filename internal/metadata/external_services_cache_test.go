package metadata

import (
	"testing"

	"salescompel/internal/extsvc"
)

// modelWeighing returns a model holding n properties.
func modelWeighing(n int) modelEntry { return modelEntry{model: &extsvc.Model{Properties: n}} }

// firstRevision returns the cache key of revision 1 of the registration id
// of tenant t.
func firstRevision(id string) modelKey { return modelKey{tenant: "t", id: id, revision: 1} }

// inCache reports whether c holds an entry for k.
func inCache(c *modelCache, k modelKey) bool {
	_, ok := c.get(k)
	return ok
}

// TestModelCacheEntryBound: a cache of two entries drops the least recently
// used one when a third comes; a get counts as a use.
func TestModelCacheEntryBound(t *testing.T) {
	t.Parallel()
	c := newModelCache(2, 1000)
	a := modelWeighing(1)
	c.put(firstRevision("a"), a)
	c.put(firstRevision("b"), modelWeighing(2))
	if got, ok := c.get(firstRevision("a")); !ok || got.model != a.model {
		t.Fatal("a is not cached")
	}
	c.put(firstRevision("c"), modelWeighing(3))
	if inCache(c, firstRevision("b")) {
		t.Fatal("the least recently used entry was kept")
	}
	if !inCache(c, firstRevision("a")) || !inCache(c, firstRevision("c")) {
		t.Fatal("a used entry was dropped")
	}
	if n, p := c.size(); n != 2 || p != 4 {
		t.Fatalf("%d entries, %d properties", n, p)
	}
}

// TestModelCachePropertyBound: the models' properties together stay within
// the bound; the least recently used go first. A failure entry weighs
// nothing.
func TestModelCachePropertyBound(t *testing.T) {
	t.Parallel()
	c := newModelCache(256, 10)
	c.put(firstRevision("a"), modelWeighing(4))
	c.put(firstRevision("b"), modelWeighing(4))
	c.put(firstRevision("c"), modelWeighing(4))
	if inCache(c, firstRevision("a")) || !inCache(c, firstRevision("b")) || !inCache(c, firstRevision("c")) {
		t.Fatal("the bound on properties did not drop the oldest model alone")
	}
	if n, p := c.size(); n != 2 || p != 8 {
		t.Fatalf("%d entries, %d properties", n, p)
	}
	c.put(firstRevision("broken"), modelEntry{})
	if got, ok := c.get(firstRevision("broken")); !ok || got.model != nil {
		t.Fatal("a failure is not cached")
	}
	if n, p := c.size(); n != 3 || p != 8 {
		t.Fatalf("%d entries, %d properties", n, p)
	}
}

// TestModelCacheHeavyModel: a model heavier than the bound is not kept and
// drops nothing else; one of exactly the bound is kept alone.
func TestModelCacheHeavyModel(t *testing.T) {
	t.Parallel()
	c := newModelCache(256, 10)
	c.put(firstRevision("a"), modelWeighing(5))
	c.put(firstRevision("heavy"), modelWeighing(11))
	if inCache(c, firstRevision("heavy")) {
		t.Fatal("a model over the bound was cached")
	}
	if !inCache(c, firstRevision("a")) {
		t.Fatal("a heavy model pushed out another")
	}
	c.put(firstRevision("exact"), modelWeighing(10))
	if !inCache(c, firstRevision("exact")) || inCache(c, firstRevision("a")) {
		t.Fatal("a model of exactly the bound")
	}
}

// TestModelCacheRevisions: a revision misses unless it is the one cached;
// any other version of the registration replaces the one held, also an
// older one (the held one may be a rolled-back write's).
func TestModelCacheRevisions(t *testing.T) {
	t.Parallel()
	c := newModelCache(256, 100)
	one := modelKey{tenant: "t", id: "a", revision: 1}
	two := modelKey{tenant: "t", id: "a", revision: 2}
	other := modelKey{tenant: "u", id: "a", revision: 1}
	c.put(one, modelWeighing(3))
	if inCache(c, two) || inCache(c, other) {
		t.Fatal("another revision or tenant hit")
	}
	newer := modelWeighing(5)
	c.put(two, newer)
	if inCache(c, one) {
		t.Fatal("the older revision stayed")
	}
	if n, p := c.size(); n != 1 || p != 5 {
		t.Fatalf("%d entries, %d properties", n, p)
	}
	older := modelWeighing(3)
	c.put(one, older)
	if got, ok := c.get(one); !ok || got.model != older.model || inCache(c, two) {
		t.Fatal("an older revision did not replace the one held")
	}
	// A newer revision too heavy to keep still drops the older one.
	c.put(modelKey{tenant: "t", id: "a", revision: 3}, modelWeighing(101))
	if n, p := c.size(); n != 0 || p != 0 {
		t.Fatalf("%d entries, %d properties", n, p)
	}
	// The same key put again replaces its entry and its weight.
	c.put(other, modelWeighing(7))
	c.put(other, modelWeighing(2))
	if n, p := c.size(); n != 1 || p != 2 {
		t.Fatalf("%d entries, %d properties", n, p)
	}
}

// TestModelCacheDefaults: the process's cache holds more entries than a
// tenant may have registrations, and the weight of five tenants at their
// property limit.
func TestModelCacheDefaults(t *testing.T) {
	t.Parallel()
	l := extsvc.DefaultLimits()
	if models.maxEntries <= l.Registrations || models.maxProperties < 5*l.Properties {
		t.Fatalf("%d entries, %d properties", models.maxEntries, models.maxProperties)
	}
}

// TestModelCacheRowVersion: a key that differs only in the row's xmin misses,
// and its entry replaces the other one (a write rolled back and the next one
// taking its revision again).
func TestModelCacheRowVersion(t *testing.T) {
	t.Parallel()
	c := newModelCache(4, 1000)
	rolledBack := modelKey{tenant: "t", id: "a", revision: 2, row: 100}
	committed := modelKey{tenant: "t", id: "a", revision: 2, row: 101}
	c.put(rolledBack, modelWeighing(1))
	if inCache(c, committed) {
		t.Fatal("another row's model was served for the same revision")
	}
	fresh := modelWeighing(2)
	c.put(committed, fresh)
	if got, ok := c.get(committed); !ok || got.model != fresh.model {
		t.Fatal("the committed row's model is not cached")
	}
	if inCache(c, rolledBack) {
		t.Fatal("the rolled-back row's model stayed")
	}
	if n, p := c.size(); n != 1 || p != 2 {
		t.Fatalf("%d entries, %d properties", n, p)
	}
}

// TestModelCacheWeight: an entry weighs its properties, its operations and
// their inputs and outputs, so a model of many operations and no types still
// counts toward the bound.
func TestModelCacheWeight(t *testing.T) {
	t.Parallel()
	m := &extsvc.Model{Properties: 3, Operations: []extsvc.Operation{
		{Name: "a", Inputs: make([]extsvc.Param, 2), Outputs: make([]extsvc.Output, 1)},
		{Name: "b"},
	}}
	if w := (modelEntry{model: m}).weight(); w != 3+2+2+1 {
		t.Fatalf("weight %d", w)
	}
	c := newModelCache(4, 7)
	c.put(firstRevision("a"), modelEntry{model: m})
	if inCache(c, firstRevision("a")) {
		t.Fatal("a model heavier than the bound by its operations was cached")
	}
}
