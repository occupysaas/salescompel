package reports

import (
	"encoding/json"
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"time"

	"salescompel/internal/metadata"
)

type measureState struct {
	value *big.Rat
	text  *string
	count int64
}
type totalState struct {
	count    int64
	measures []measureState
}
type groupState struct {
	key, label []string
	totalState
	children []*groupState
}

func newTotal(d Definition) totalState {
	return totalState{measures: make([]measureState, len(d.Measures))}
}
func pathValue(row map[string]any, path string) any {
	var cur any = row
	for _, part := range strings.Split(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = m[part]
	}
	return cur
}
func aggregateValue(row map[string]any, p Path, alias string) any {
	return pathValue(row, strings.TrimSuffix(p.SOQL, p.Field.Name)+alias)
}
func exact(v any) (*big.Rat, error) {
	if v == nil {
		return nil, nil
	}
	var s string
	switch x := v.(type) {
	case json.Number:
		s = x.String()
	case string:
		s = x
	case int64:
		s = strconv.FormatInt(x, 10)
	case int32:
		s = strconv.FormatInt(int64(x), 10)
	case int:
		s = strconv.Itoa(x)
	default:
		return nil, fmt.Errorf("report aggregate requires exact numeric text; got %T", v)
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return nil, fmt.Errorf("invalid exact report aggregate")
	}
	return r, nil
}
func countValue(v any) (int64, error) {
	r, e := exact(v)
	if e != nil {
		return 0, e
	}
	if r == nil || !r.IsInt() || !r.Num().IsInt64() {
		return 0, fmt.Errorf("invalid report count")
	}
	return r.Num().Int64(), nil
}
func readTotal(s metadata.Snapshot, d Definition, row map[string]any) (totalState, error) {
	out := newTotal(d)
	var e error
	out.count, e = countValue(row["n"])
	if e != nil {
		return out, e
	}
	aliases := map[string]string{}
	for i, m := range d.Measures {
		p := resolved(s, d, m.Path)
		fn := m.Function
		if fn == "AVG" {
			fn = "SUM"
		}
		key := fn + ":" + p.SOQL
		alias, ok := aliases[key]
		if !ok {
			alias = fmt.Sprintf("m%d", i)
			aliases[key] = alias
		}
		v := aggregateValue(row, p, alias)
		st := &out.measures[i]
		if count := aggregateValue(row, p, fmt.Sprintf("c%d", i)); m.Function == "AVG" && count != nil {
			st.count, e = countValue(count)
			if e != nil {
				return out, e
			}
		}
		if v == nil {
			continue
		}
		if p.Field.Kind().Numeric() {
			st.value, e = exact(v)
			if e != nil {
				return out, e
			}
		} else {
			text := fmt.Sprint(v)
			st.text = &text
		}
	}
	return out, nil
}
func (a *totalState) add(b totalState, d Definition) {
	a.count += b.count
	for i, m := range d.Measures {
		x := &a.measures[i]
		y := b.measures[i]
		x.count += y.count
		if y.value != nil {
			if x.value == nil {
				x.value = new(big.Rat).Set(y.value)
			} else {
				switch m.Function {
				case "SUM", "AVG":
					x.value.Add(x.value, y.value)
				case "MIN":
					if y.value.Cmp(x.value) < 0 {
						x.value.Set(y.value)
					}
				case "MAX":
					if y.value.Cmp(x.value) > 0 {
						x.value.Set(y.value)
					}
				}
			}
		}
		if y.text != nil && (x.text == nil || (m.Function == "MIN" && *y.text < *x.text) || (m.Function == "MAX" && *y.text > *x.text)) {
			v := *y.text
			x.text = &v
		}
	}
}

// decimalString serializes only after all rational arithmetic is complete.
// Repeating quotients have 32 fractional digits at this response boundary.
func decimalString(r *big.Rat) string {
	digits := 32
	// A terminating rational has only factors 2 and 5 in its denominator.
	// Preserve every fractional digit even when its scale exceeds 32.
	denominator := new(big.Int).Set(r.Denom())
	twos, fives := 0, 0
	for denominator.Bit(0) == 0 {
		denominator.Rsh(denominator, 1)
		twos++
	}
	five := big.NewInt(5)
	for new(big.Int).Mod(denominator, five).Sign() == 0 {
		denominator.Quo(denominator, five)
		fives++
	}
	if denominator.Cmp(big.NewInt(1)) == 0 {
		digits = max(digits, twos, fives)
	}
	s := r.FloatString(digits)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	if s == "-0" {
		return "0"
	}
	return s
}
func (a totalState) totals(d Definition) Totals {
	out := Totals{Count: a.count, Measures: make([]*string, len(d.Measures))}
	for i, m := range d.Measures {
		x := a.measures[i]
		if m.Function == "AVG" && x.count == 0 {
			continue
		}
		if x.value != nil {
			v := new(big.Rat).Set(x.value)
			if m.Function == "AVG" {
				v.Quo(v, new(big.Rat).SetInt64(x.count))
			}
			text := decimalString(v)
			out.Measures[i] = &text
		} else if x.text != nil {
			out.Measures[i] = x.text
		} else if m.Function == "SUM" {
			text := "0"
			out.Measures[i] = &text
		}
	}
	return out
}
func groupParts(s metadata.Snapshot, d Definition, g Grouping, i int, row map[string]any, detail bool) (string, string) {
	p := resolved(s, d, g.Path)
	exprs := groupExpressions(s, d, g)
	values := []string{}
	for j, expr := range exprs {
		var v any
		if strings.Contains(expr, "(") {
			if detail {
				v = pathValue(row, p.SOQL)
				if v != nil {
					raw := fmt.Sprint(v)
					if len(raw) >= 10 {
						day, e := time.Parse("2006-01-02", raw[:10])
						if e == nil {
							switch {
							case strings.HasPrefix(expr, "CALENDAR_YEAR"):
								v = day.Year()
							case strings.HasPrefix(expr, "CALENDAR_MONTH"):
								v = int(day.Month())
							case strings.HasPrefix(expr, "CALENDAR_QUARTER"):
								v = (int(day.Month())-1)/3 + 1
							default:
								v = day.Format("2006-01-02")
							}
						}
					}
				}
			} else {
				v = aggregateValue(row, p, fmt.Sprintf("g%d_%d", i, j))
			}
		} else {
			v = pathValue(row, expr)
		}
		if v == nil {
			return "", "(blank)"
		}
		values = append(values, fmt.Sprint(v))
	}
	switch g.DateGranularity {
	case "Month":
		month, _ := strconv.Atoi(values[1])
		year, _ := strconv.Atoi(values[0])
		return fmt.Sprintf("%04d-%02d", year, month), fmt.Sprintf("%s %s", time.Month(month), values[0])
	case "Quarter":
		return values[0] + "-Q" + values[1], "Q" + values[1] + " " + values[0]
	case "Year", "Day":
		return values[0], values[0]
	}
	if len(values) == 2 {
		return values[0], values[1]
	}
	label := values[0]
	for _, v := range p.Field.PicklistValues {
		if v.Value == label {
			label = v.Label
			break
		}
	}
	return values[0], label
}
func ensureGroup(groups *[]*groupState, key, label []string, d Definition) *groupState {
	for _, g := range *groups {
		if g.key[len(key)-1] == key[len(key)-1] {
			return g
		}
	}
	g := &groupState{key: append([]string{}, key...), label: append([]string{}, label...), totalState: newTotal(d)}
	*groups = append(*groups, g)
	return g
}
func outputGroups(s metadata.Snapshot, nodes []*groupState, d Definition, level int) []Group {
	sort.SliceStable(nodes, func(i, j int) bool {
		a, b := nodes[i].key[level], nodes[j].key[level]
		if a == "" {
			return false
		}
		if b == "" {
			return true
		}
		comparison := strings.Compare(a, b)
		p := resolved(s, d, d.Groupings[level].Path)
		if p.Field.Kind().Numeric() {
			ar, ae := exact(a)
			br, be := exact(b)
			if ae == nil && be == nil {
				comparison = ar.Cmp(br)
			}
		}
		if p.Field.Kind().Reference() && len(groupExpressions(s, d, d.Groupings[level])) == 2 {
			comparison = strings.Compare(nodes[i].label[level], nodes[j].label[level])
			if comparison == 0 {
				comparison = strings.Compare(a, b)
			}
		}
		if d.Groupings[level].Order == "DESC" {
			return comparison > 0
		}
		return comparison < 0
	})
	out := make([]Group, 0, len(nodes))
	for _, n := range nodes {
		children := []Group{}
		if level+1 < len(d.Groupings) {
			children = outputGroups(s, n.children, d, level+1)
		}
		out = append(out, Group{Key: n.key, Label: n.label, Totals: n.totals(d), Groups: children, Rows: [][]any{}})
	}
	return out
}

// spec: rpt-04, rpt-05
func rollup(s metadata.Snapshot, d Definition, rows []map[string]any) (Result, error) {
	total := newTotal(d)
	nodes := []*groupState{}
	for _, row := range rows {
		leaf, e := readTotal(s, d, row)
		if e != nil {
			return Result{}, e
		}
		total.add(leaf, d)
		groups := &nodes
		key, label := []string{}, []string{}
		for i, g := range d.Groupings {
			k, l := groupParts(s, d, g, i, row, false)
			key = append(key, k)
			label = append(label, l)
			node := ensureGroup(groups, key, label, d)
			node.add(leaf, d)
			groups = &node.children
		}
	}
	groups := []Group{}
	if len(d.Groupings) > 0 {
		groups = outputGroups(s, nodes, d, 0)
	}
	return Result{Groups: groups, Total: total.totals(d), Rows: [][]any{}, Groupings: d.Groupings}, nil
}
