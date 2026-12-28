package openapi

import (
	"math/big"
	"slices"
	"strings"
	"testing"
)

// TestYAMLRadixDigits pins the cap of 64 significant digits on octal and
// hexadecimal integers, whose conversion to decimal is worse than linear.
func TestYAMLRadixDigits(t *testing.T) {
	t.Parallel()
	decimal := func(digits string, base int) string {
		var n big.Int
		if _, ok := n.SetString(digits, base); !ok {
			t.Fatalf("bad test digits %q", digits)
		}
		return n.String()
	}
	f64 := strings.Repeat("F", 64)
	o64 := strings.Repeat("7", 64)
	accepted := []struct{ name, src, text string }{
		{"64 hex digits", "v: 0x" + f64 + "\n", decimal(f64, 16)},
		{"64 octal digits", "v: 0o" + o64 + "\n", decimal(o64, 8)},
		{"leading zeros not counted", "v: 0x" + strings.Repeat("0", 70) + "1F\n", "31"},
		{"tagged 64 hex digits", "v: !!int 0x" + f64 + "\n", decimal(f64, 16)},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := decodeOK(t, tc.src, DefaultLimits())
			wantScalar(t, child(t, root, "v"), KindNumber, tc.text, 1)
		})
	}
	refused := []struct{ name, src string }{
		{"65 hex digits", "v: 0x" + f64 + "F\n"},
		{"65 octal digits", "v: 0o" + o64 + "7\n"},
		{"tagged 65 hex digits", "v: !!int 0x" + f64 + "F\n"},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			wantError(t, tc.src, DefaultLimits(), CodeSyntax, "/v")
		})
	}
}

func TestYAMLTags(t *testing.T) {
	t.Parallel()
	refused := []struct{ name, src, pointer string }{
		{"binary", "a: !!binary aGVsbG8=\n", "/a"},
		{"timestamp", "a: !!timestamp 2001-12-14\n", "/a"},
		{"set", "a: !!set {x: null}\n", "/a"},
		{"omap", "a: !!omap [{x: 1}]\n", "/a"},
		{"custom local tag", "a: !thing x\n", "/a"},
		{"custom verbatim tag", "a: !<tag:example.com,2000:x> y\n", "/a"},
		{"nested binary", "a:\n  b: [1, !!binary eA==]\n", "/a/b/1"},
		{"merge key", "base: &b {k: 1}\nx:\n  <<: *b\n", "/x/<<"},
		{"int not an int", "a: !!int abc\n", "/a"},
		{"float not a float", "a: !!float abc\n", "/a"},
		{"bool not a core bool", "a: !!bool yes\n", "/a"},
		{"null not a core null", "a: !!null x\n", "/a"},
		{"binary key", "!!binary aGk=: 1\n", "/aGk="},
		{"timestamp key", "!!timestamp 2001-12-14: x\n", "/2001-12-14"},
		{"custom tag key", "!thing k: 1\n", "/k"},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			wantError(t, tc.src, DefaultLimits(), CodeYAMLTag, tc.pointer)
		})
	}

	accepted := []struct {
		name, src string
		kind      Kind
		text      string
	}{
		{"str of a number", "a: !!str 123\n", KindString, "123"},
		{"str of a bool", "a: !!str true\n", KindString, "true"},
		{"verbatim str", "a: !<tag:yaml.org,2002:str> 5\n", KindString, "5"},
		{"int", "a: !!int 7\n", KindNumber, "7"},
		{"int hexadecimal", "a: !!int 0x1F\n", KindNumber, "31"},
		{"float", "a: !!float 1.5\n", KindNumber, "1.5"},
		{"float of an int", "a: !!float 1\n", KindNumber, "1"},
		{"bool", "a: !!bool true\n", KindBool, "true"},
		{"bool capitalised", "a: !!bool False\n", KindBool, "false"},
		{"null", "a: !!null ~\n", KindNull, ""},
		{"null empty", "a: !!null\n", KindNull, ""},
		// Pins a known deviation: YAML 1.2 makes "! 123" a string, but
		// yaml.v3 drops the non-specific tag, so the core schema reads a
		// number.
		{"non-specific tag", "a: ! 123\n", KindNumber, "123"},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := decodeOK(t, tc.src, DefaultLimits())
			// Lines are pinned in TestYAMLKeyOrder; an empty scalar's line
			// is the parser's choice.
			wantScalar(t, child(t, root, "a"), tc.kind, tc.text, 0)
		})
	}

	t.Run("map and seq", func(t *testing.T) {
		t.Parallel()
		root := decodeOK(t, "a: !!map {}\nb: !!seq []\nc: !!map\n  d: 1\n", DefaultLimits())
		if a := child(t, root, "a"); a.Kind != KindMap || len(a.Keys) != 0 {
			t.Errorf("/a: %s with %d keys, want empty map", a.Kind, len(a.Keys))
		}
		if b := child(t, root, "b"); b.Kind != KindArray || len(b.Items) != 0 {
			t.Errorf("/b: %s with %d items, want empty array", b.Kind, len(b.Items))
		}
		if c := child(t, root, "c"); c.Kind != KindMap || !slices.Equal(c.Keys, []string{"d"}) {
			t.Errorf("/c: %s with keys %q, want map with key d", c.Kind, c.Keys)
		}
	})
}

func TestYAMLCoreSchema(t *testing.T) {
	t.Parallel()
	values := []struct {
		src  string
		kind Kind
		text string
	}{
		// YAML 1.1 booleans and other words stay strings.
		{"v: yes\n", KindString, "yes"},
		{"v: Yes\n", KindString, "Yes"},
		{"v: no\n", KindString, "no"},
		{"v: on\n", KindString, "on"},
		{"v: ON\n", KindString, "ON"},
		{"v: off\n", KindString, "off"},
		{"v: y\n", KindString, "y"},
		{"v: n\n", KindString, "n"},
		{"v: tRUE\n", KindString, "tRUE"},
		{"v: nULL\n", KindString, "nULL"},
		// Null.
		{"v: ~\n", KindNull, ""},
		{"v: null\n", KindNull, ""},
		{"v: Null\n", KindNull, ""},
		{"v: NULL\n", KindNull, ""},
		{"v:\n", KindNull, ""},
		// Bool.
		{"v: true\n", KindBool, "true"},
		{"v: True\n", KindBool, "true"},
		{"v: TRUE\n", KindBool, "true"},
		{"v: false\n", KindBool, "false"},
		{"v: False\n", KindBool, "false"},
		{"v: FALSE\n", KindBool, "false"},
		// Integers.
		{"v: 0\n", KindNumber, "0"},
		{"v: 12\n", KindNumber, "12"},
		{"v: +12\n", KindNumber, "12"},
		{"v: -12\n", KindNumber, "-12"},
		{"v: 007\n", KindNumber, "7"},
		{"v: 000\n", KindNumber, "0"},
		{"v: -0\n", KindNumber, "-0"},
		{"v: 123456789012345678901234567890\n", KindNumber, "123456789012345678901234567890"},
		{"v: 0x1F\n", KindNumber, "31"},
		{"v: 0xff\n", KindNumber, "255"},
		{"v: 0x0\n", KindNumber, "0"},
		{"v: 0xFFFFFFFFFFFFFFFFFFFF\n", KindNumber, "1208925819614629174706175"},
		{"v: 0o17\n", KindNumber, "15"},
		{"v: 0o0\n", KindNumber, "0"},
		// Floats: exponents stay as written.
		{"v: 1e3\n", KindNumber, "1e3"},
		{"v: 1e+3\n", KindNumber, "1e+3"},
		{"v: 12e03\n", KindNumber, "12e03"},
		{"v: 1.50E+02\n", KindNumber, "1.50E+02"},
		{"v: 3.14\n", KindNumber, "3.14"},
		{"v: .5\n", KindNumber, "0.5"},
		{"v: -.5\n", KindNumber, "-0.5"},
		{"v: +.5e-3\n", KindNumber, "0.5e-3"},
		{"v: 1.\n", KindNumber, "1"},
		{"v: 00.5\n", KindNumber, "0.5"},
		{"v: -007.10\n", KindNumber, "-7.10"},
		// Not core-schema numbers: strings.
		{"v: 0x\n", KindString, "0x"},
		{"v: 0X1F\n", KindString, "0X1F"},
		{"v: -0x1F\n", KindString, "-0x1F"},
		{"v: 0o8\n", KindString, "0o8"},
		{"v: 0O17\n", KindString, "0O17"},
		{"v: 0b101\n", KindString, "0b101"},
		{"v: 1_000\n", KindString, "1_000"},
		{"v: 1e\n", KindString, "1e"},
		{"v: e3\n", KindString, "e3"},
		{"v: 1.2.3\n", KindString, "1.2.3"},
		{"v: 012:30\n", KindString, "012:30"},
		{"v: 2001-12-14\n", KindString, "2001-12-14"},
		{"v: 2001-12-14t21:59:43.10-05:00\n", KindString, "2001-12-14t21:59:43.10-05:00"},
		{"v: inf\n", KindString, "inf"},
		{"v: .Nan\n", KindString, ".Nan"},
		{"v: +.nan\n", KindString, "+.nan"},
		// Quoted, literal and folded scalars are strings.
		{"v: \"200\"\n", KindString, "200"},
		{"v: '0x1F'\n", KindString, "0x1F"},
		{"v: 'null'\n", KindString, "null"},
		{"v: \"\"\n", KindString, ""},
		{"v: |\n  12\n", KindString, "12\n"},
		{"v: >\n  true\n", KindString, "true\n"},
	}
	for _, tc := range values {
		t.Run(tc.src, func(t *testing.T) {
			t.Parallel()
			root := decodeOK(t, tc.src, DefaultLimits())
			wantScalar(t, child(t, root, "v"), tc.kind, tc.text, 0)
		})
	}

	for _, src := range []string{
		"v: .inf\n", "v: -.inf\n", "v: +.inf\n", "v: .Inf\n", "v: -.INF\n",
		"v: .nan\n", "v: .NaN\n", "v: .NAN\n",
	} {
		t.Run(src, func(t *testing.T) {
			t.Parallel()
			wantError(t, src, DefaultLimits(), CodeSyntax, "/v")
		})
	}

	t.Run("keys keep their source text", func(t *testing.T) {
		t.Parallel()
		const src = "200: a\ntrue: b\n~: c\n0x1F: d\n\"q\": e\n1.50: f\nyes: g\n'0o17': h\n"
		root := decodeOK(t, src, DefaultLimits())
		want := []string{"200", "true", "~", "0x1F", "q", "1.50", "yes", "0o17"}
		if !slices.Equal(root.Keys, want) {
			t.Errorf("keys %q, want %q", root.Keys, want)
		}
		checkTree(t, root, "")
	})
}
