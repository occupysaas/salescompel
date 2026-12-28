package openapi

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"
)

// allocDuring returns the bytes the whole process allocated while fn ran.
func allocDuring(fn func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	fn()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// TestYAMLPointerMemory checks that a long key is not copied into every node
// below it. It is deliberately not parallel: it reads
// runtime.MemStats.TotalAlloc, which counts the whole process, and top-level
// tests that are not parallel finish before any parallel test starts.
func TestYAMLPointerMemory(t *testing.T) {
	long := strings.Repeat("p", 100_000)
	var b strings.Builder
	// An explicit key: an implicit one may not exceed 1024 characters.
	b.WriteString("? " + long + "\n:\n")
	for i := 0; i < 2000; i++ {
		fmt.Fprintf(&b, "  k%d: 1\n", i)
	}
	src := []byte(b.String())

	var root *Node
	var err error
	got := allocDuring(func() { root, err = decodeYAML(src, DefaultLimits()) })
	if err != nil {
		t.Fatalf("decodeYAML: %v", err)
	}
	// A pointer string kept per node would copy the 100,000-byte key once
	// for each of the 2,000 entries below it, about 200 MB.
	if got > 32<<20 {
		t.Errorf("decodeYAML allocated %d bytes, want at most %d", got, 32<<20)
	}
	leaf := child(t, root, long, "k1999")
	if leaf.Pointer() != "/"+long+"/k1999" {
		t.Errorf("leaf Pointer has %d bytes, want the long key and /k1999", len(leaf.Pointer()))
	}
	wantScalar(t, leaf, KindNumber, "1", 2002)
}

// TestYAMLAliasCache checks that a copy made by an alias costs the same
// whatever the length of its text: a scalar is resolved, and a map's keys are
// checked, once per source node. It is deliberately not parallel, for the
// reason TestYAMLPointerMemory gives.
func TestYAMLAliasCache(t *testing.T) {
	digits := strings.Repeat("7", 100_000)
	long := strings.Repeat("k", 100_000)
	cases := []struct {
		name, value string
		kind        Kind
		text        string
	}{
		{"negative integer", "-" + digits, KindNumber, "-" + digits},
		{"float", "1." + digits + "e5", KindNumber, "1." + digits + "e5"},
		{"plain string", long, KindString, long},
		{"map with a long key", "{? " + long + " : 1}", KindMap, ""},
	}
	// Only the cache is under test: the expanded text, about 1.1e9
	// characters, stays inside the character budget.
	lim := DefaultLimits()
	lim.JSONChars = 2_000_000_000
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := aliasTree(tc.value)
			// Resolved per copy, each of the 11,111 copies would allocate or
			// scan its 100,000 characters again: over 1 GB for the numbers.
			got := allocDuring(func() {
				if err := decodeWithin(t, src, lim); err != nil {
					t.Fatalf("decodeYAML: %v", err)
				}
			})
			if got > 32<<20 {
				t.Errorf("decodeYAML allocated %d bytes, want at most %d", got, 32<<20)
			}
			root := decodeOK(t, src, lim)
			last := child(t, root, "l4", "9", "9", "9", "9")
			if tc.kind == KindMap {
				if last.Kind != KindMap || len(last.Keys) != 1 || last.Keys[0] != long {
					t.Errorf("last copy: %s with %d keys, want the map with the long key", last.Kind, len(last.Keys))
				}
				return
			}
			if last.Kind != tc.kind || last.Text != tc.text {
				t.Errorf("last copy: %s of %d bytes, want %s of %d", last.Kind, len(last.Text), tc.kind, len(tc.text))
			}
		})
	}
}

func TestYAMLCharBudget(t *testing.T) {
	t.Parallel()
	// Characters in order: key a 1, "abcé" 4 (5), key b 1 (6), /b/0 4 (10),
	// /b/1 4 (14), key c 1 (15), "31" 2 (17), key d 1 (18), key e 1 (19);
	// booleans and nulls count 0.
	const src = "a: &x abcé\nb: [*x, *x]\nc: 0x1F\nd: true\ne: ~\n"
	at := func(chars int) Limits {
		lim := DefaultLimits()
		lim.JSONChars = chars
		return lim
	}
	t.Run("at the limit", func(t *testing.T) {
		t.Parallel()
		decodeOK(t, src, at(19))
	})
	for _, tc := range []struct {
		chars   int
		pointer string
	}{
		{18, "/e"},
		{16, "/c"},
		{14, "/c"},
		{13, "/b/1"},
	} {
		t.Run(fmt.Sprint(tc.chars), func(t *testing.T) {
			t.Parallel()
			wantError(t, src, at(tc.chars), CodeNodes, tc.pointer)
		})
	}
}

func TestYAMLSize(t *testing.T) {
	t.Parallel()
	// Five characters in six bytes.
	const src = "a: é\n"
	lim := DefaultLimits()
	lim.YAMLChars = 5
	root := decodeOK(t, src, lim)
	wantScalar(t, child(t, root, "a"), KindString, "é", 1)
	lim.YAMLChars = 4
	wantError(t, src, lim, CodeSize, "")
}

func TestYAMLErrorPointerClip(t *testing.T) {
	t.Parallel()
	ascii := strings.Repeat("k", 5000)
	wide := strings.Repeat("é", 2500)
	cases := []struct {
		name, src string
		code      Code
		pointer   string
	}{
		{"short pointer untouched", "a: !!binary eA==\n", CodeYAMLTag, "/a"},
		{"long key", "? " + ascii + "\n: [1, !!binary eA==]\n", CodeYAMLTag, ("/" + ascii)[:1024] + "…"},
		// Byte 1024 is inside a two-byte character, so the cut is at 1023.
		{"long multi-byte key", "? " + wide + "\n: [1, !!binary eA==]\n", CodeYAMLTag, ("/" + wide)[:1023] + "…"},
		{"long key repeated by a self reference", "a: &x {? " + ascii + " : *x}\n", CodeDepth, ("/a/" + ascii)[:1024] + "…"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := decodeRefused(t, tc.src, DefaultLimits())
			if e.Code != tc.code {
				t.Errorf("code %q, want %q", e.Code, tc.code)
			}
			if e.Pointer != tc.pointer {
				t.Errorf("pointer of %d bytes, want %d bytes", len(e.Pointer), len(tc.pointer))
			}
			if len(e.Pointer) > 1024+len("…") || !utf8.ValidString(e.Pointer) {
				t.Errorf("pointer of %d bytes, valid UTF-8 %v", len(e.Pointer), utf8.ValidString(e.Pointer))
			}
		})
	}
}

// TestYAMLAliasCacheCounts pins the cache without measuring memory or time:
// however many copies the aliases make, each source scalar is resolved once
// and each key text hashed once.
func TestYAMLAliasCacheCounts(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("k", 1_000)
	cases := []struct {
		name, value      string
		resolved, hashed int
	}{
		// The root's five keys (v, l1 to l4) and the anchored value.
		{"plain string", long, 6, 5},
		{"negative integer", "-" + strings.Repeat("7", 1_000), 6, 5},
		// The root's five keys, the long key and its value 1.
		{"map with a long key", "{? " + long + " : 1}", 7, 6},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// The 11,111 copies of 1,000 characters pass the default
			// character budget; only the cache is under test.
			lim := DefaultLimits()
			lim.JSONChars = 2_000_000_000
			r := newYAMLReader(lim)
			root, err := r.decode([]byte(aliasTree(tc.value)))
			if err != nil {
				t.Fatalf("decode: %v", err)
			}
			child(t, root, "l4", "9", "9", "9", "9")
			if r.resolved != tc.resolved || r.hashed != tc.hashed {
				t.Errorf("resolved %d scalars and hashed %d keys, want %d and %d",
					r.resolved, r.hashed, tc.resolved, tc.hashed)
			}
		})
	}
}

// TestYAMLSlots checks that a YAML document is decoded only in a free slot:
// a decode waits while every slot is taken, and gives its slot back when it
// ends, also on a refusal. The reader gets its own one-slot channel, so the
// process-wide slots of the parallel tests are not touched.
func TestYAMLSlots(t *testing.T) {
	t.Parallel()
	if cap(yamlSlots) != maxYAMLDecodes || maxYAMLDecodes < 1 {
		t.Fatalf("yamlSlots holds %d slots, want maxYAMLDecodes (%d)", cap(yamlSlots), maxYAMLDecodes)
	}
	r := newYAMLReader(DefaultLimits())
	r.slots = make(chan struct{}, 1)
	waited := make(chan struct{})
	r.waiting = func() { close(waited) }
	r.slots <- struct{}{}
	done := make(chan error, 1)
	go func() {
		_, err := r.decode([]byte(header30 + "paths: {}\n"))
		done <- err
	}()
	<-waited
	select {
	case err := <-done:
		t.Fatalf("decode ended (%v) while every slot was taken", err)
	default:
	}
	<-r.slots
	if err := <-done; err != nil {
		t.Fatalf("decode after the slot was freed: %v", err)
	}
	if len(r.slots) != 0 {
		t.Fatal("decode kept its slot")
	}
	r2 := newYAMLReader(DefaultLimits())
	r2.slots = r.slots
	if _, err := r2.decode([]byte("a: [")); err == nil {
		t.Fatal("decode of a syntax error: no refusal")
	}
	if len(r.slots) != 0 {
		t.Fatal("a refused decode kept its slot")
	}
}

// TestYAMLHeldSlot checks a slot taken ahead (Slot): a decode in it neither
// waits nor takes another slot while every slot is taken, and gives nothing
// back; Release frees it once; a released slot no longer counts as held;
// TakeSlot takes a free slot even with an ended context and, with none
// free, ends with the context. The slots are the test's own one-slot channel.
func TestYAMLHeldSlot(t *testing.T) {
	t.Parallel()
	slots := make(chan struct{}, 1)
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	held, err := takeSlot(ended, slots)
	if err != nil {
		t.Fatalf("takeSlot of a free slot with an ended context: %v", err)
	}
	if _, err := takeSlot(ended, slots); err == nil {
		t.Fatal("takeSlot with every slot taken and an ended context: no error")
	}
	r := newYAMLReader(DefaultLimits())
	r.slots, r.held = slots, held
	r.waiting = func() { t.Error("a decode in a held slot waited for one") }
	if _, err := r.decode([]byte(header30 + "paths: {}\n")); err != nil {
		t.Fatalf("decode in the held slot: %v", err)
	}
	if len(slots) != 1 {
		t.Fatal("a decode in the held slot gave it back")
	}
	held.Release()
	held.Release()
	if len(slots) != 0 {
		t.Fatalf("%d slots taken after Release, want 0", len(slots))
	}
	if held.holds(slots) {
		t.Fatal("a released slot still counts as held")
	}
	var none *Slot
	none.Release()
	other := make(chan struct{}, 1)
	if s, _ := takeSlot(context.Background(), other); s.holds(slots) {
		t.Fatal("a slot of other slots counts as held")
	}
}
