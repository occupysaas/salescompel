package soql

import (
	"strings"
	"unicode/utf8"

	"salescompel/internal/contract"
)

// Search is the supported SOSL request. Returning queries share SOQL's AST.
type Search struct {
	Terms     string
	In        string
	Returning []*Query
	Limit     *int
}

func malformedSearch() error { return contract.Invalid("MALFORMED_SEARCH", "Malformed search") }

// ParseSearch accepts brace-form FIND and reuses the SOQL lexer, predicates,
// fields and ordering. Parser errors deliberately carry no input excerpts.
func ParseSearch(text string) (*Search, error) {
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return nil, malformedSearch()
	}
	text = strings.TrimSpace(text)
	if len(text) < 4 || !strings.EqualFold(text[:4], "FIND") || len(text) == 4 || !isSpace(text[4]) {
		return nil, malformedSearch()
	}
	text = strings.TrimSpace(text[4:])
	if len(text) == 0 || text[0] != '{' {
		return nil, malformedSearch()
	}
	end := 1
	for ; end < len(text); end++ {
		if text[end] == '\\' {
			end++
			continue
		}
		if text[end] == '}' {
			break
		}
	}
	if end >= len(text) {
		return nil, malformedSearch()
	}
	s := &Search{Terms: text[1:end]}
	toks, e := Lex(text[end+1:])
	if e != nil {
		return nil, malformedSearch()
	}
	if e = unsupportedSearchClause(toks); e != nil {
		return nil, e
	}
	p := &parser{toks: toks}
	if searchWord(p, "IN") {
		p.next()
		s.In = strings.ToUpper(p.peek().Text)
		switch s.In {
		case "ALL", "NAME", "EMAIL", "PHONE":
		default:
			return nil, malformedSearch()
		}
		p.next()
		if !searchWord(p, "FIELDS") {
			return nil, malformedSearch()
		}
		p.next()
	}
	if searchWord(p, "RETURNING") {
		p.next()
		seenObjects := map[string]bool{}
		for {
			q, e := p.searchObject()
			if e != nil {
				return nil, malformedSearch()
			}
			key := strings.ToLower(string(q.From))
			if seenObjects[key] {
				return nil, malformedSearch()
			}
			seenObjects[key] = true
			s.Returning = append(s.Returning, q)
			if !p.at(Comma) {
				break
			}
			p.next()
		}
	}
	seen := map[string]bool{}
	for !p.at(EOF) {
		if searchWord(p, "WITH") {
			p.next()
			word := strings.ToUpper(p.peek().Text)
			if (word != "SNIPPET" && word != "HIGHLIGHT") || seen[word] {
				return nil, malformedSearch()
			}
			seen[word] = true
			p.next()
		} else if searchWord(p, "LIMIT") && s.Limit == nil {
			p.next()
			n, e := p.intLit()
			if e != nil {
				return nil, malformedSearch()
			}
			s.Limit = &n
		} else {
			return nil, malformedSearch()
		}
	}
	return s, nil
}
func searchWord(p *parser, word string) bool {
	t := p.peek()
	return (t.Kind == Ident || t.Kind == Keyword) && strings.EqualFold(t.Text, word)
}
func unsupportedSearchClause(toks []Token) error {
	clauses := []string{"WITH DIVISION", "WITH DATA CATEGORY", "WITH NETWORK", "WITH PricebookId", "WITH METADATA", "WITH SPELL_CORRECTION", "USING ListView", "UPDATE TRACKING", "UPDATE VIEWSTAT", "IN SIDEBAR FIELDS", "toLabel", "FORMAT"}
	for i, t := range toks {
		if t.Kind != Ident && t.Kind != Keyword {
			continue
		}
		for _, clause := range clauses {
			words := strings.Fields(clause)
			match := i+len(words) <= len(toks)
			for j, w := range words {
				if !match {
					break
				}
				tok := toks[i+j]
				match = (tok.Kind == Ident || tok.Kind == Keyword) && strings.EqualFold(tok.Text, w)
			}
			if len(words) == 1 {
				match = match && i+1 < len(toks) && toks[i+1].Kind == LParen
			}
			if match {
				return contract.Invalid("MALFORMED_SEARCH", "Unsupported search clause: "+clause)
			}
		}
	}
	return nil
}
func (p *parser) searchObject() (*Query, error) {
	name, ok := p.acceptName()
	if !ok {
		return nil, malformedSearch()
	}
	q := &Query{From: Name(name.Text)}
	if !p.at(LParen) {
		return q, nil
	}
	p.next()
	for {
		tok, ok := p.acceptName()
		if !ok {
			return nil, malformedSearch()
		}
		if strings.EqualFold(tok.Text, ConvertCurrency) && p.at(LParen) {
			// RETURNING Opportunity(convertCurrency(Amount) [alias]) (S12).
			v, e := p.call(tok.Text, tok.Pos)
			if e != nil {
				return nil, e
			}
			call := v.(*Call)
			if t := p.peek(); t.Kind == Ident {
				call.Alias = t.Text
				p.next()
			}
			q.Select = append(q.Select, call)
			if !p.at(Comma) {
				break
			}
			p.next()
			continue
		}
		field, e := p.fieldRef(tok.Text, tok.Pos)
		if e != nil {
			return nil, e
		}
		q.Select = append(q.Select, field)
		if !p.at(Comma) {
			break
		}
		p.next()
	}
	if p.atKeyword("where") {
		p.next()
		start := p.peek().Pos.Offset
		expr, e := p.expr()
		if e != nil {
			return nil, e
		}
		q.Where = expr
		q.whereLen = p.peek().Pos.Offset - start
	}
	if p.atKeyword("order") {
		p.next()
		if e := p.expectKeyword("by"); e != nil {
			return nil, e
		}
		for {
			item, e := p.orderItem()
			if e != nil {
				return nil, e
			}
			q.OrderBy = append(q.OrderBy, item)
			if !p.at(Comma) {
				break
			}
			p.next()
		}
	}
	if p.atKeyword("limit") {
		p.next()
		n, e := p.intLit()
		if e != nil {
			return nil, e
		}
		q.Limit = &n
	}
	if p.atKeyword("offset") {
		p.next()
		n, e := p.intLit()
		if e != nil {
			return nil, e
		}
		q.Offset = &n
	}
	if e := p.expect(RParen, ")"); e != nil {
		return nil, e
	}
	return q, nil
}
