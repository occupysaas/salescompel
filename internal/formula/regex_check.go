package formula

import (
	"errors"
	"fmt"
	"regexp/syntax"
	"unicode/utf8"
)

// REGEX patterns are checked at save time, since no statement timeout covers
// an ordinary read. A pattern is emitted into a PostgreSQL regular expression
// (advanced, not newline-sensitive) that must match the whole text. Constructs
// whose meaning differs between Java and PostgreSQL patterns are refused, as
// are patterns whose matching cost could grow without bound.
const (
	maxRegexLength = 1000
	maxRegexDepth  = 20

	// maxRegexCount is PostgreSQL's RE_DUP_MAX: a larger count fails when the
	// pattern is compiled, which would be at read time.
	maxRegexCount = 255

	// maxRegexExpanded bounds the pattern's size once each counted
	// repetition is expanded, as PostgreSQL compiles it: (?:64 characters){255}
	// compiles there, (?:250 characters){255} fails as too complex.
	maxRegexExpanded = 4000
)

var (
	errRegexFlags      = errors.New("REGEX pattern can't use flags or other (? groups; only (?:...) is allowed")
	errRegexNamed      = errors.New("REGEX pattern can't use named groups")
	errRegexQuote      = errors.New(`REGEX pattern can't use \Q...\E quoting; escape each character instead`)
	errRegexTextAnchor = errors.New(`REGEX pattern can't use \A or \z: the pattern always matches the whole text`)
	errRegexAnchor     = errors.New("REGEX pattern can't use ^ or $: the pattern always matches the whole text")
	errRegexBoundary   = errors.New(`REGEX pattern can't use the word boundaries \b or \B`)
	errRegexUnicode    = errors.New(`REGEX pattern can't use the Unicode classes \p or \P`)
	errRegexDot        = errors.New(`REGEX pattern can't use . (any character), whose newline handling differs; use [^\n] instead`)
	errRegexCollating  = errors.New("REGEX pattern can't use [. or [= inside a bracket expression")
	errRegexNegClass   = errors.New(`REGEX pattern can't use \D, \S or \W inside a bracket expression`)
	errRegexNestedSet  = errors.New(`REGEX pattern can't use [ inside a bracket expression except for [:name:]; write \[`)
	errRegexDash       = errors.New(`REGEX pattern can use - inside a bracket expression only for a range, first or last; write \- for a literal - after a range or a class such as \d`)
	errRegexIntersect  = errors.New("REGEX pattern can't use && inside a bracket expression")
	errRegexClassName  = errors.New("REGEX pattern can't use [:name:] inside a bracket expression, whose meaning differs; write the ranges, such as [a-zA-Z]")
	errRegexDigit      = errors.New(`REGEX pattern can't use backreferences or octal escapes such as \1`)
	errRegexHex        = errors.New(`REGEX pattern can use a hex escape only as \xHH with two hex digits, not followed by another hex digit`)
	errRegexVertical   = errors.New(`REGEX pattern can't use \v; write \x0B for a vertical tab`)
	errRegexBrace      = errors.New(`REGEX pattern can use { only in a count such as {2}, {2,} or {2,5}; write a literal { as \{`)
	errRegexCount      = fmt.Errorf("REGEX pattern can't repeat more than %d times", maxRegexCount)
	errRegexDepth      = fmt.Errorf("REGEX pattern can't nest groups more than %d deep", maxRegexDepth)
	errRegexExpanded   = fmt.Errorf("REGEX pattern is too complex: its repetitions expand to more than %s characters", grouped(maxRegexExpanded))
	errRegexNested     = errors.New("REGEX pattern can't repeat something that is already repeated, such as (a+)+ or (a{2}){3}")
	errRegexConstruct  = errors.New("REGEX pattern uses a construct that is not supported")
)

// checkRegex says why a REGEX pattern literal is refused, or nil.
func checkRegex(p string) error {
	if n := utf8.RuneCountInString(p); n > maxRegexLength {
		return fmt.Errorf("REGEX pattern is too long (%s characters). Maximum length is %s characters", grouped(n), grouped(maxRegexLength))
	}
	if err := scanRegex([]rune(p)); err != nil {
		return err
	}
	re, err := syntax.Parse(p, syntax.Perl)
	if err != nil {
		return fmt.Errorf("REGEX pattern is invalid: %v", err)
	}
	if err := walkRegex(re, false, false); err != nil {
		return err
	}
	if regexSize(re) > maxRegexExpanded {
		return errRegexExpanded
	}
	return nil
}

// regexSize is the pattern's size with every counted repetition expanded;
// an unbounded one counts its body once past its minimum.
func regexSize(re *syntax.Regexp) int {
	switch re.Op {
	case syntax.OpLiteral:
		return len(re.Rune)
	case syntax.OpCharClass:
		return 1
	case syntax.OpRepeat:
		count := re.Max
		if count < 0 {
			count = re.Min + 1
		}
		return max(count, 1) * regexSize(re.Sub[0])
	}
	n := 0
	for _, sub := range re.Sub {
		n += regexSize(sub)
	}
	return n
}

// scanRegex refuses constructs by their spelling, before the parser
// normalizes them away.
func scanRegex(rs []rune) error {
	depth := 0
	for i := 0; i < len(rs); i++ {
		switch rs[i] {
		case '\\':
			if i+1 >= len(rs) {
				return nil // the parser reports a trailing backslash
			}
			if err := regexEscape(rs, i+1, false); err != nil {
				return err
			}
			i++
		case '[':
			end, err := scanRegexClass(rs, i)
			if err != nil {
				return err
			}
			i = end
		case '(':
			if i+1 < len(rs) && rs[i+1] == '?' {
				switch {
				case i+2 < len(rs) && rs[i+2] == ':':
				case i+2 < len(rs) && (rs[i+2] == 'P' || rs[i+2] == '<'):
					return errRegexNamed
				default:
					return errRegexFlags
				}
			}
			if depth++; depth > maxRegexDepth {
				return errRegexDepth
			}
		case ')':
			if depth > 0 {
				depth--
			}
		case '.':
			return errRegexDot
		case '^', '$':
			return errRegexAnchor
		case '{':
			end, err := regexCount(rs, i)
			if err != nil {
				return err
			}
			i = end
		}
	}
	return nil
}

// regexEscape checks the escape whose letter is at rs[i].
func regexEscape(rs []rune, i int, inClass bool) error {
	switch r := rs[i]; {
	case r == 'Q':
		return errRegexQuote
	case r == 'A' || r == 'z':
		return errRegexTextAnchor
	case r == 'b' || r == 'B':
		return errRegexBoundary
	case r == 'p' || r == 'P':
		return errRegexUnicode
	case r == 'v':
		return errRegexVertical
	case r >= '0' && r <= '9':
		return errRegexDigit
	case r == 'x':
		if i+2 >= len(rs) || !isHex(rs[i+1]) || !isHex(rs[i+2]) || i+3 < len(rs) && isHex(rs[i+3]) {
			return errRegexHex
		}
	case inClass && (r == 'D' || r == 'S' || r == 'W'):
		return errRegexNegClass
	}
	return nil
}

func isHex(r rune) bool { return r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F' }

// scanRegexClass checks the bracket expression that opens at rs[start] and
// returns the index of its closing ]. An unterminated one is left to the parser.
func scanRegexClass(rs []rune, start int) (int, error) {
	j := start + 1
	if j < len(rs) && rs[j] == '^' {
		j++
	}
	// ranged: the last element ended a range or was a class escape such
	// as \d. PostgreSQL refuses a - after one unless it closes the class
	// ([a-c-e], [a-z0-9-_]), where Go and Java read a literal -.
	element, ranged := false, false
	if j < len(rs) && rs[j] == ']' {
		j++ // a leading ] is literal
		element = true
	}
	for ; j < len(rs); j++ {
		switch rs[j] {
		case '\\':
			if j+1 >= len(rs) {
				return len(rs), nil
			}
			if err := regexEscape(rs, j+1, true); err != nil {
				return 0, err
			}
			j++
			element, ranged = true, rs[j] == 'd' || rs[j] == 's' || rs[j] == 'w'
		case '-':
			switch {
			case !element || j+1 < len(rs) && rs[j+1] == ']':
				element, ranged = true, false // a literal - at either end
			case ranged:
				return 0, errRegexDash
			default:
				// A range: its end is the next element, read whole.
				switch {
				case j+1 < len(rs) && rs[j+1] == '[':
					// [!-[:alpha:]]: PostgreSQL reads a class there, Go a [.
					return 0, errRegexNestedSet
				case j+2 < len(rs) && rs[j+1] == '\\':
					if err := regexEscape(rs, j+2, true); err != nil {
						return 0, err
					}
					j++
					if rs[j+1] == 'x' {
						j += 2 // \xHH: regexEscape saw both digits
					}
				}
				j++
				ranged = true
			}
		case '[':
			if j+1 >= len(rs) {
				return len(rs), nil
			}
			switch rs[j+1] {
			case '.', '=':
				return 0, errRegexCollating
			case ':':
				return 0, errRegexClassName
			default:
				return 0, errRegexNestedSet
			}
		case '&':
			if j+1 < len(rs) && rs[j+1] == '&' {
				return 0, errRegexIntersect
			}
			element, ranged = true, false
		case ']':
			return j, nil
		default:
			element, ranged = true, false
		}
	}
	return len(rs), nil
}

// regexCount checks the count that opens at rs[start] ({n}, {n,} or {n,m})
// and returns the index of its closing }.
func regexCount(rs []rune, start int) (int, error) {
	j := start + 1
	number := func() (int, bool) {
		n, digits := 0, 0
		for ; j < len(rs) && rs[j] >= '0' && rs[j] <= '9'; j++ {
			if n <= maxRegexCount {
				n = n*10 + int(rs[j]-'0')
			}
			digits++
		}
		return n, digits > 0
	}
	low, ok := number()
	if !ok {
		return 0, errRegexBrace
	}
	high := low
	if j < len(rs) && rs[j] == ',' {
		j++
		if j < len(rs) && rs[j] != '}' {
			if high, ok = number(); !ok {
				return 0, errRegexBrace
			}
		}
	}
	if j >= len(rs) || rs[j] != '}' {
		return 0, errRegexBrace
	}
	if low > maxRegexCount || high > maxRegexCount {
		return 0, errRegexCount
	}
	return j, nil
}

// walkRegex accepts only the allowlisted operators of the unsimplified tree.
// repeated is set below a repetition that can match more than once; counted
// below any counted repetition.
func walkRegex(re *syntax.Regexp, repeated, counted bool) error {
	if re.Flags&syntax.FoldCase != 0 {
		return errRegexFlags
	}
	switch re.Op {
	case syntax.OpLiteral, syntax.OpCharClass, syntax.OpEmptyMatch:
		return nil
	case syntax.OpConcat, syntax.OpAlternate, syntax.OpCapture, syntax.OpQuest:
		for _, sub := range re.Sub {
			if err := walkRegex(sub, repeated, counted); err != nil {
				return err
			}
		}
		return nil
	case syntax.OpStar, syntax.OpPlus:
		if repeated {
			return errRegexNested
		}
		return walkRegex(re.Sub[0], true, counted)
	case syntax.OpRepeat:
		if re.Min > maxRegexCount || re.Max > maxRegexCount {
			return errRegexCount
		}
		if repeated || counted {
			return errRegexNested
		}
		return walkRegex(re.Sub[0], re.Max == -1 || re.Max > 1, true)
	case syntax.OpAnyChar, syntax.OpAnyCharNotNL:
		return errRegexDot
	case syntax.OpBeginLine, syntax.OpEndLine:
		return errRegexAnchor
	case syntax.OpBeginText, syntax.OpEndText:
		return errRegexTextAnchor
	case syntax.OpWordBoundary, syntax.OpNoWordBoundary:
		return errRegexBoundary
	}
	return errRegexConstruct
}
