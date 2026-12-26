package openapi

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"
)

// limits is DefaultLimits with a lowered depth and node budget.
func limits(depth, nodes int) Limits {
	lim := DefaultLimits()
	lim.Depth, lim.Nodes = depth, nodes
	return lim
}

// decodeOK decodes src and fails the test on any error.
func decodeOK(t *testing.T, src string, lim Limits) *Node {
	t.Helper()
	n, err := decodeYAML([]byte(src), lim)
	if err != nil {
		t.Fatalf("decodeYAML: unexpected error %v", err)
	}
	if n == nil {
		t.Fatal("decodeYAML: nil node without an error")
	}
	return n
}

// decodeRefused decodes src, expects a refusal and returns it as *Error.
func decodeRefused(t *testing.T, src string, lim Limits) *Error {
	t.Helper()
	n, err := decodeYAML([]byte(src), lim)
	if err == nil {
		t.Fatal("decodeYAML: accepted, want an error")
	}
	if n != nil {
		t.Error("decodeYAML: returned a node together with an error")
	}
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("decodeYAML: error of type %T, want *Error", err)
	}
	return e
}

// wantError checks that src is refused with exactly code at pointer.
func wantError(t *testing.T, src string, lim Limits, code Code, pointer string) {
	t.Helper()
	e := decodeRefused(t, src, lim)
	if e.Code != code || e.Pointer != pointer {
		t.Errorf("got %q at %q, want %q at %q", e.Code, e.Pointer, code, pointer)
	}
}

// child walks from n along path: a key in a map, an index in an array.
func child(t *testing.T, n *Node, path ...string) *Node {
	t.Helper()
	for _, seg := range path {
		switch n.Kind {
		case KindMap:
			i := indexOf(n.Keys, seg)
			if i < 0 {
				t.Fatalf("no key %q at %q (keys %q)", seg, n.Pointer(), n.Keys)
			}
			n = n.Values[i]
		case KindArray:
			i, err := strconv.Atoi(seg)
			if err != nil || i < 0 || i >= len(n.Items) {
				t.Fatalf("no item %q at %q (%d items)", seg, n.Pointer(), len(n.Items))
			}
			n = n.Items[i]
		default:
			t.Fatalf("%q is a %s, cannot step to %q", n.Pointer(), n.Kind, seg)
		}
	}
	return n
}

func indexOf(keys []string, key string) int {
	for i, k := range keys {
		if k == key {
			return i
		}
	}
	return -1
}

var escapeKey = strings.NewReplacer("~", "~0", "/", "~1").Replace

// checkTree checks that every node of n has the pointer its position gives
// and that maps hold as many values as keys.
func checkTree(t *testing.T, n *Node, pointer string) {
	t.Helper()
	if n.Pointer() != pointer {
		t.Errorf("node at %q has Pointer %q", pointer, n.Pointer())
	}
	switch n.Kind {
	case KindMap:
		if len(n.Keys) != len(n.Values) {
			t.Fatalf("map at %q: %d keys, %d values", pointer, len(n.Keys), len(n.Values))
		}
		for i, k := range n.Keys {
			checkTree(t, n.Values[i], pointer+"/"+escapeKey(k))
		}
	case KindArray:
		for i, item := range n.Items {
			checkTree(t, item, pointer+"/"+strconv.Itoa(i))
		}
	}
}

// countTree counts nodes and map keys the way the node budget does.
func countTree(n *Node) int {
	c := 1 + len(n.Keys)
	for _, v := range n.Values {
		c += countTree(v)
	}
	for _, item := range n.Items {
		c += countTree(item)
	}
	return c
}

// wantScalar checks the kind, text and line of a scalar node.
func wantScalar(t *testing.T, n *Node, kind Kind, text string, line int) {
	t.Helper()
	if n.Kind != kind || n.Text != text {
		t.Errorf("%q: got %s %q, want %s %q", n.Pointer(), n.Kind, n.Text, kind, text)
	}
	if line > 0 && n.Line != line {
		t.Errorf("%q: Line %d, want %d", n.Pointer(), n.Line, line)
	}
}

// decodeWithin runs decodeYAML and fails the test if it does not return
// within a deadline that only a hang reaches.
func decodeWithin(t *testing.T, src string, lim Limits) error {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		_, err := decodeYAML([]byte(src), lim)
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("decodeYAML did not return")
		return nil
	}
}

// lolDocument is a billion-laughs document: lol0 is one string and each of
// lol1..lolN is a list of ten aliases of the level before.
func lolDocument(levels int) string {
	var b strings.Builder
	b.WriteString("lol0: &l0 lol\n")
	for i := 1; i <= levels; i++ {
		fmt.Fprintf(&b, "lol%d: &l%d [", i, i)
		for j := 0; j < 10; j++ {
			if j > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "*l%d", i-1)
		}
		b.WriteString("]\n")
	}
	return b.String()
}

// aliasTree is a document whose anchored value v is used 11,111 times: once
// where it is anchored and through four levels of lists of ten aliases.
func aliasTree(v string) string {
	var b strings.Builder
	b.WriteString("v: &v " + v + "\n")
	for i := 1; i <= 4; i++ {
		fmt.Fprintf(&b, "l%d: &l%d [", i, i)
		for j := 0; j < 10; j++ {
			if j > 0 {
				b.WriteString(", ")
			}
			if i == 1 {
				b.WriteString("*v")
			} else {
				fmt.Fprintf(&b, "*l%d", i-1)
			}
		}
		b.WriteString("]\n")
	}
	return b.String()
}
