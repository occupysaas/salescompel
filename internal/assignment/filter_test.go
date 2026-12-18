package assignment

import "testing"

// inputs returns every combination of n item results.
func inputs(n int) [][]bool {
	var out [][]bool
	for mask := 0; mask < 1<<n; mask++ {
		v := make([]bool, n)
		for i := range v {
			v[i] = mask&(1<<i) != 0
		}
		out = append(out, v)
	}
	return out
}

func TestBooleanFilter(t *testing.T) {
	for _, c := range []struct {
		filter string
		n      int
		want   func(v []bool) bool
	}{
		{"1 AND (2 OR 3)", 3, func(v []bool) bool { return v[0] && (v[1] || v[2]) }},
		{"1 and (2 or 3)", 3, func(v []bool) bool { return v[0] && (v[1] || v[2]) }},
		{"(1 AND 2)OR 3", 3, func(v []bool) bool { return v[0] && v[1] || v[2] }},
		{"", 3, func(v []bool) bool { return v[0] && v[1] && v[2] }},
		{"  ", 2, func(v []bool) bool { return v[0] && v[1] }},
		{"", 0, func(v []bool) bool { return true }},
		{"NOT 1", 1, func(v []bool) bool { return !v[0] }},
		{"not not 1", 1, func(v []bool) bool { return v[0] }},
		{"1 OR 2 AND 3", 3, func(v []bool) bool { return v[0] || v[1] && v[2] }},
		{"NOT 1 AND 2", 2, func(v []bool) bool { return !v[0] && v[1] }},
		{"NOT (1 OR 2)", 2, func(v []bool) bool { return !(v[0] || v[1]) }},
		{"2", 3, func(v []bool) bool { return v[1] }},
	} {
		e, err := ParseBooleanFilter(c.filter, c.n)
		if err != nil {
			t.Errorf("%q: %v", c.filter, err)
			continue
		}
		for _, v := range inputs(c.n) {
			if got := e.Eval(v); got != c.want(v) {
				t.Errorf("%q over %v: %v", c.filter, v, got)
			}
		}
	}
	for _, c := range []struct {
		filter string
		n      int
	}{
		{"1 OR 4", 3}, {"1 AND", 3}, {"(1", 3}, {"1)", 3}, {"()", 3}, {"0", 3}, {"1 2", 3}, {"AND 1", 3},
		{"1 XOR 2", 3}, {"1 && 2", 3}, {"NOT", 3}, {"1", 0}, {"01x", 3},
	} {
		if _, err := ParseBooleanFilter(c.filter, c.n); err == nil {
			t.Errorf("%q with %d items: accepted", c.filter, c.n)
		}
	}
	if (Expr{}).Eval([]bool{true}) {
		t.Error("the zero Expr matched")
	}
}
