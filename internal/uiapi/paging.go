package uiapi

import (
	"net/url"
	"unicode/utf8"
)

// Fixed limits of the list resources (D100-17, D100-47), checked before any
// query is built.
const (
	MaxOffset           = 2000 // rows skipped by a page token (SOQL's offset limit)
	MaxBatchLists       = 20   // related lists per batch (assumed)
	MaxRelatedSort      = 5    // sortBy names on a related list (documented)
	MaxListSort         = 1    // sortBy names on a list view (D100-18)
	MaxRelatedBatchRows = 1999 // the sum of a POST related-list batch's page sizes
	MaxLookupQuery      = 255  // characters of a lookup's q (assumed)
)

// CheckLookupQuery refuses a lookup's q of more than MaxLookupQuery
// characters as too many (D100-47).
func CheckLookupQuery(q string) error {
	if utf8.RuneCountInString(q) > MaxLookupQuery {
		return tooMany()
	}
	return nil
}

// PageValue is the last value of the query parameter name (D99-45), "" when
// absent; a present but empty last value is refused.
func PageValue(q url.Values, name string) (string, error) {
	values := q[name]
	if len(values) == 0 {
		return "", nil
	}
	v := lastValue(values)
	if v == "" {
		return "", illegalValue() // not a plain decimal (D100-17)
	}
	return v, nil
}

// maxDigits bounds a decimal parameter before it is converted, so that no
// value can overflow an int.
const maxDigits = 9

// Paging is the page size range and default of one kind of list, and the
// largest offset a page token may name.
type Paging struct{ Default, Max, MaxOffset int }

// The page size ranges of D100-17.
var (
	ListPaging    = Paging{Default: 50, Max: 2000, MaxOffset: MaxOffset}
	SummaryPaging = Paging{Default: 20, Max: 2000, MaxOffset: MaxOffset}
	RelatedPaging = Paging{Default: 50, Max: 1999, MaxOffset: MaxOffset}
	LookupPaging  = Paging{Default: 25, Max: 200, MaxOffset: MaxOffset}
)

// Page is one checked page: its size and the number of rows it skips.
type Page struct{ Size, Offset int }

// parseDecimal reads a plain ASCII decimal: digits only, no sign, space,
// exponent or prefix, at most maxDigits of them.
func parseDecimal(s string) (int, bool) {
	if s == "" || len(s) > maxDigits {
		return 0, false
	}
	n := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	return n, true
}

// parseSize reads a page size: pg.Default when empty, else 1 to pg.Max.
func parseSize(s string, pg Paging) (int, error) {
	if s == "" {
		return pg.Default, nil
	}
	n, ok := parseDecimal(s)
	if !ok || n < 1 || n > pg.Max {
		return 0, illegalValue()
	}
	return n, nil
}

// ParsePage reads pageSize and pageToken (D100-16, D100-17). The token is a
// decimal offset, 0 when empty, at most pg.MaxOffset; an empty size or token
// is absent here, and PageValue refuses one a request gave empty. Every
// refusal is the one fixed ILLEGAL_QUERY_PARAMETER_VALUE body, which never
// repeats the value.
func ParsePage(size, token string, pg Paging) (Page, error) {
	n, err := parseSize(size, pg)
	if err != nil {
		return Page{}, err
	}
	p := Page{Size: n}
	if token != "" {
		offset, ok := parseDecimal(token)
		if !ok || offset > pg.MaxOffset {
			return Page{}, illegalValue()
		}
		p.Offset = offset
	}
	return p, nil
}

// ParseLookupPage reads a lookup's 1-based page (1 when empty) and its page
// size. The rows the page skips, (page-1)*size, are at most pg.MaxOffset.
func ParseLookupPage(page, size string, pg Paging) (Page, error) {
	n, err := parseSize(size, pg)
	if err != nil {
		return Page{}, err
	}
	number := 1
	if page != "" {
		var ok bool
		if number, ok = parseDecimal(page); !ok || number < 1 {
			return Page{}, illegalValue()
		}
	}
	if number-1 > pg.MaxOffset/n { // (number-1)*n > MaxOffset, without overflow
		return Page{}, illegalValue()
	}
	return Page{Size: n, Offset: (number - 1) * n}, nil
}

// SplitRows shares the pageSize of a related-list GET batch, which is the
// total of rows across its n lists (D100-37, documented), out over the lists
// in request order: each gets total/n rows and the first total%n one more.
// The split itself is assumed. More than MaxBatchLists lists are too many;
// no list, or fewer rows than lists (a list would get none), is refused.
func SplitRows(total, n int) ([]int, error) {
	if n > MaxBatchLists {
		return nil, tooMany()
	}
	if n < 1 || total < n {
		return nil, illegalValue()
	}
	out := make([]int, n)
	for i := range out {
		out[i] = total / n
		if i < total%n {
			out[i]++
		}
	}
	return out, nil
}
