package formula

import (
	"strings"
	"testing"

	"salescompel/internal/metadata"
)

func withDefault(t *testing.T, s *metadata.Snapshot, name, source string) metadata.Field {
	t.Helper()
	f, err := s.Field("Probe__c", name)
	if err != nil {
		t.Fatal(err)
	}
	f.DefaultValueFormula = &source
	return f
}

func TestCompileDefault(t *testing.T) {
	s := probeSnapshot()
	for _, c := range []struct{ field, source, code string }{
		{"Date__c", "TODAY()+7", ""},
		{"Num__c", "Num__c + 1", CodeFieldInDefault},
		{"Pick__c", `"x"`, ""},
		{"Text__c", "GEOLOCATION(1,2)", CodeUnsupportedFunction},
		// The context table refuses IMAGE outside formula fields for good,
		// with CodeFunctionContext (check.go, call): never deferred.
		{"Text__c", `IMAGE("a","b")`, CodeFunctionContext},
		{"Text__c", `VLOOKUP()`, CodeFunctionContext},
		// A Checkbox field carries no default formula.
		{"Check__c", "true", CodeReturnType},
	} {
		_, problems := CompileDefault(s, "Probe__c", withDefault(t, s, c.field, c.source))
		switch {
		case c.code == "" && len(problems) > 0:
			t.Errorf("%s %s: %v", c.field, c.source, problems)
		case c.code != "" && (len(problems) == 0 || problems[0].Code != c.code):
			t.Errorf("%s %s: want %s, got %v", c.field, c.source, c.code, problems)
		}
	}
	_, problems := CompileDefault(s, "Probe__c", withDefault(t, s, "Text__c", "GEOLOCATION(1,2)"))
	if len(problems) == 0 || !DeferredField(problems[0].Code) {
		t.Fatal("GEOLOCATION is not deferred", problems)
	}
	_, problems = CompileDefault(s, "Probe__c", withDefault(t, s, "Text__c", `IMAGE("a","b")`))
	if len(problems) == 0 || !strings.Contains(problems[0].Message, "IMAGE is not available in default values") {
		t.Fatal(problems)
	}
	// The catalog hook refuses only a problem no later plan solves.
	if err := metadata.CheckDefaultFormula(*s, "Probe__c", withDefault(t, s, "Text__c", "GEOLOCATION(1,2)")); err != nil {
		t.Fatal(err)
	}
	err := metadata.CheckDefaultFormula(*s, "Probe__c", withDefault(t, s, "Num__c", "Num__c + 1"))
	if err == nil || !strings.HasPrefix(err.Error(), "invalid field: default value formula: ") {
		t.Fatal(err)
	}
	// A function the documentation refuses in default values is refused at
	// save, not stored and left unapplied.
	for _, src := range []string{`IMAGE("a","b")`, `VLOOKUP()`} {
		err = metadata.CheckDefaultFormula(*s, "Probe__c", withDefault(t, s, "Text__c", src))
		if err == nil || !strings.Contains(err.Error(), "is not available in default values") {
			t.Errorf("%s: %v", src, err)
		}
	}
}

// Live gives each default formula its reason, and a cache hit restores the
// same reason on a freshly loaded catalog.
func TestLiveDefaultReasons(t *testing.T) {
	const tenant = "t-def"
	t.Cleanup(func() {
		liveCache.Lock()
		delete(liveCache.entries, tenant)
		liveCache.Unlock()
	})
	fresh := func(text string) *metadata.Snapshot {
		s := probeSnapshot()
		s.Tenant = tenant
		fields := s.Objects[0].Fields // Probe__c
		for i := range fields {
			switch fields[i].Name {
			case "Date__c":
				src := "TODAY()+7"
				fields[i].DefaultValueFormula = &src
			case "Text__c":
				fields[i].DefaultValueFormula = &text
			}
		}
		return s
	}
	reason := func(s *metadata.Snapshot, name string) string {
		t.Helper()
		f, err := s.Field("Probe__c", name)
		if err != nil {
			t.Fatal(err)
		}
		return f.DefaultReason
	}
	// Live writes a reason into its own copy of the field slice: the backing
	// array a caller kept from before keeps no reason.
	unchanged := func(kept []metadata.Field, when string) {
		t.Helper()
		for _, f := range kept {
			if f.DefaultReason != "" {
				t.Fatalf("%s: Live wrote into the caller's slice: %s %q", when, f.Name, f.DefaultReason)
			}
		}
	}
	first := fresh("GEOLOCATION(1,2)")
	kept := first.Objects[0].Fields
	Live(first) // a miss: the tenant has no entry yet
	want := reason(first, "Text__c")
	if reason(first, "Date__c") != "" || want == "" {
		t.Fatalf("Date__c %q, Text__c %q", reason(first, "Date__c"), want)
	}
	unchanged(kept, "miss")
	liveCache.Lock()
	entry, ok := liveCache.entries[tenant]
	liveCache.Unlock()
	if !ok || len(entry.defaults) != 2 {
		t.Fatalf("no cache entry: %v %+v", ok, entry)
	}
	second := fresh("GEOLOCATION(1,2)")
	kept = second.Objects[0].Fields
	Live(second)
	if reason(second, "Text__c") != want || reason(second, "Date__c") != "" {
		t.Fatalf("cache hit: %q %q", reason(second, "Text__c"), reason(second, "Date__c"))
	}
	unchanged(kept, "hit")
	// The hit reads the cached outcome: a marked entry shows through.
	liveCache.Lock()
	for i := range entry.defaults {
		if entry.defaults[i].name == "Text__c" {
			entry.defaults[i].reason = "from the cache"
		}
	}
	liveCache.Unlock()
	third := fresh("GEOLOCATION(1,2)")
	Live(third)
	if reason(third, "Text__c") != "from the cache" {
		t.Fatal("not a cache hit", reason(third, "Text__c"))
	}
	// A changed source is part of the key: a miss compiles it again.
	changed := fresh(`"plain"`)
	Live(changed)
	if reason(changed, "Text__c") != "" {
		t.Fatal(reason(changed, "Text__c"))
	}
}
