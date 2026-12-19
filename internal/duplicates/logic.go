package duplicates

import (
	"errors"
	"slices"
	"strconv"
	"strings"
)

// maxGroups bounds how many AND groups a filter may expand to.
const maxGroups = 64

// groups turns filter logic such as "(1 AND 2) OR 3" into its OR-ed AND
// groups of item numbers. Blank logic is every item joined by AND.
func groups(logic string, items int) ([][]int, error) {
	if strings.TrimSpace(logic) == "" {
		all := make([]int, items)
		for i := range all {
			all[i] = i + 1
		}
		return [][]int{all}, nil
	}
	p := &logicParser{items: items}
	for _, part := range strings.Fields(strings.NewReplacer("(", " ( ", ")", " ) ").Replace(logic)) {
		p.tokens = append(p.tokens, strings.ToUpper(part))
	}
	out, err := p.or()
	if err == nil && p.at < len(p.tokens) {
		err = errors.New("unexpected " + p.tokens[p.at])
	}
	if err != nil {
		return nil, errors.New("filter logic: " + err.Error())
	}
	return out, nil
}

type logicParser struct {
	tokens []string
	at     int
	items  int
}

func (p *logicParser) peek() string {
	if p.at < len(p.tokens) {
		return p.tokens[p.at]
	}
	return ""
}

func (p *logicParser) or() ([][]int, error) {
	out, err := p.and()
	for err == nil && p.peek() == "OR" {
		p.at++
		var more [][]int
		if more, err = p.and(); err == nil {
			out = append(out, more...)
		}
	}
	if err == nil && len(out) > maxGroups {
		err = errors.New("too many combinations")
	}
	return out, err
}

func (p *logicParser) and() ([][]int, error) {
	out, err := p.term()
	for err == nil && p.peek() == "AND" {
		p.at++
		var more, joined [][]int
		if more, err = p.term(); err != nil {
			break
		}
		for _, x := range out {
			for _, y := range more {
				group := slices.Concat(x, y)
				slices.Sort(group)
				joined = append(joined, slices.Compact(group))
			}
		}
		if out = joined; len(out) > maxGroups {
			err = errors.New("too many combinations")
		}
	}
	return out, err
}

func (p *logicParser) term() ([][]int, error) {
	token := p.peek()
	p.at++
	switch {
	case token == "(":
		out, err := p.or()
		if err == nil && p.peek() != ")" {
			err = errors.New("missing )")
		}
		p.at++
		return out, err
	case token == "":
		return nil, errors.New("incomplete")
	}
	n, err := strconv.Atoi(token)
	if err != nil || n < 1 || n > p.items {
		return nil, errors.New("unexpected " + token)
	}
	return [][]int{{n}}, nil
}
