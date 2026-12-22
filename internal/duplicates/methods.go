package duplicates

import "strings"

// Method is how a matching rule compares one field (MatchingRuleItem's
// matchingMethod). Email, Website and Transposed are used only by the
// standard rules.
type Method string

const (
	Exact       Method = "Exact"
	FirstName   Method = "FirstName"
	LastName    Method = "LastName"
	CompanyName Method = "CompanyName"
	Phone       Method = "Phone"
	City        Method = "City"
	Street      Method = "Street"
	Zip         Method = "Zip"
	Title       Method = "Title"
	email       Method = "Email"
	websiteURL  Method = "Website"
)

// Methods lists the methods a deployed matching rule may name.
var Methods = []Method{Exact, FirstName, LastName, CompanyName, Phone, City, Street, Zip, Title}

// thresholds holds the lowest score that counts as a match, per method.
var thresholds = map[Method]int{
	Exact: 100, FirstName: 85, LastName: 90, CompanyName: 70, Phone: 80, City: 85, Street: 80, Zip: 80, Title: 50,
	email: 100, websiteURL: 100,
}

// Fuzzy reports whether m compares approximately.
func (m Method) Fuzzy() bool { return m != Exact && m != email && m != websiteURL }

func exactScore(a, b string) int {
	if a != "" && a == b {
		return 100
	}
	return 0
}

// score rates how alike two values that are not blank are for a method,
// from 0 to 100.
func score(m Method, a, b string) int {
	switch m {
	case FirstName:
		x, y := firstName(a), firstName(b)
		return max(exactScore(x, y), initialsScore(x, y), jaroWinklerScore(x, y), variantScore(x, y), soundScore(x, y))
	case LastName:
		x, y := lastName(a), lastName(b)
		return max(exactScore(x, y), keyboardScore(x, y), soundScore(x, y))
	case CompanyName:
		x, y := companyName(a), companyName(b)
		return max(exactScore(x, y), acronymScore(x, y), syllableScore(x, y))
	case Title:
		x, y := strings.Join(words(a), " "), strings.Join(words(b), " ")
		return max(exactScore(x, y), acronymScore(x, y), overlapScore(x, y))
	case City:
		x, y := alnum(a), alnum(b)
		return max(exactScore(x, y), editScore(x, y))
	case Phone:
		return phoneScore(a, b)
	case Street:
		return streetScore(a, b)
	case Zip:
		x, rest := zipParts(a)
		y, other := zipParts(b)
		return 90*exactScore(x, y)/100 + 10*exactScore(rest, other)/100
	case websiteURL:
		return exactScore(website(a), website(b))
	}
	// Exact and Email: the same text, whatever its case. Accents count, so
	// "iTest" and "İTest" differ, as documented.
	return exactScore(lower(a), lower(b))
}

// lower trims s and lowercases it. The dotted capital I keeps its dot.
func lower(s string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), "\u0130", "i\u0307"))
}

// phoneScore weights the sections of two phone numbers: international code
// 10, area code 50, next three digits 30, last four digits 10. A missing
// area code is ignored; any other missing section does not match.
func phoneScore(a, b string) int {
	x, y := phoneParts(a), phoneParts(b)
	total := 0
	for i, weight := range []int{10, 50, 30, 10} {
		if x[i] == y[i] && x[i] != "" || i == 1 && (x[i] == "" || y[i] == "") {
			total += weight
		}
	}
	return total
}

// streetScore weights the sections of two street addresses: number 20, name
// 50 (by edit distance), suffix 15, suite 15. Two addresses that are the
// same once split score 100, even without a suffix or suite.
func streetScore(a, b string) int {
	n1, name1, suffix1, suite1 := streetParts(a)
	n2, name2, suffix2, suite2 := streetParts(b)
	if name1 != "" && n1 == n2 && name1 == name2 && suffix1 == suffix2 && suite1 == suite2 {
		return 100
	}
	return 20*exactScore(n1, n2)/100 + 50*max(exactScore(name1, name2), editScore(name1, name2))/100 +
		15*exactScore(suffix1, suffix2)/100 + 15*exactScore(suite1, suite2)/100
}

// Difference values of a FieldDiff.
const (
	Same      = "Same"
	Different = "Different"
	Null      = "Null"
)

// compare reports whether two values match for a method. Two blank values
// match only when matchBlanks is set; one blank value never matches.
func compare(m Method, a, b string, matchBlanks bool) (bool, string) {
	blankA, blankB := strings.TrimSpace(a) == "", strings.TrimSpace(b) == ""
	switch {
	case blankA && blankB:
		return matchBlanks, Null
	case blankA || blankB:
		return false, Different
	case score(m, a, b) >= thresholds[m]:
		return true, Same
	}
	return false, Different
}
