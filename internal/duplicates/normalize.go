package duplicates

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// companyNoise holds the words a company name is compared without.
var companyNoise = map[string]bool{
	"inc": true, "incorporated": true, "corp": true, "corporation": true, "co": true, "company": true,
	"ltd": true, "limited": true, "llc": true, "llp": true, "plc": true, "gmbh": true, "ag": true, "sa": true,
	"and": true, "the": true, "of": true,
}

// companyName is a company name without legal forms and filler words.
func companyName(s string) string {
	ws := slices.DeleteFunc(words(s), func(w string) bool { return companyNoise[w] })
	if len(ws) == 0 {
		ws = words(s) // a name made only of such words is compared as written
	}
	return strings.Join(ws, " ")
}

var salutations = map[string]bool{"mr": true, "mrs": true, "ms": true, "miss": true, "dr": true, "prof": true, "sir": true}

// firstName is the first word of a first name, without a salutation.
func firstName(s string) string {
	for _, w := range words(s) {
		if !salutations[w] {
			return w
		}
	}
	return ""
}

var nameSuffixes = map[string]bool{"jr": true, "sr": true, "ii": true, "iii": true, "iv": true, "phd": true, "md": true, "esq": true}

// lastName is a last name without punctuation, spaces or a suffix.
func lastName(s string) string {
	ws := words(s)
	for len(ws) > 1 && nameSuffixes[ws[len(ws)-1]] {
		ws = ws[:len(ws)-1]
	}
	return strings.Join(ws, "")
}

// phoneTails are what may follow a number: an extension, or a note such as
// "cell" or "(mobile)". A note is set off by a space or punctuation, so the
// letters of a number such as 1-800-GO-FEDEX stay.
var phoneTails = []*regexp.Regexp{
	regexp.MustCompile(`#.*$`),
	regexp.MustCompile(`[\s,;]*(extension|ext\.?|x)\s*\d+\s*$`),
	regexp.MustCompile(`(\s+|\s*[,;(\[])\s*\p{L}.*$`),
}

// leadingNumber cuts what follows a whole number: at least seven digits.
func leadingNumber(s string) string {
	for _, tail := range phoneTails {
		for _, at := range tail.FindAllStringIndex(s, -1) {
			digits := 0
			for _, r := range s[:at[0]] {
				if unicode.IsDigit(r) {
					digits++
				}
			}
			if digits >= 7 {
				s = s[:at[0]]
				break
			}
		}
	}
	return s
}

var keypad = strings.NewReplacer(
	"a", "2", "b", "2", "c", "2", "d", "3", "e", "3", "f", "3", "g", "4", "h", "4", "i", "4",
	"j", "5", "k", "5", "l", "5", "m", "6", "n", "6", "o", "6", "p", "7", "q", "7", "r", "7", "s", "7",
	"t", "8", "u", "8", "v", "8", "w", "9", "x", "9", "y", "9", "z", "9",
)

// phoneParts splits a phone number into its international code, area code,
// next three digits and last four digits. An extension and a note after the
// number are ignored.
func phoneParts(s string) (parts [4]string) {
	s = leadingNumber(strings.ToLower(s))
	digits := strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return r
		}
		return -1
	}, keypad.Replace(alnum(s)))
	n := len(digits)
	if n < 7 {
		parts[3] = digits
		return parts
	}
	parts[3], parts[2] = digits[n-4:], digits[n-7:n-4]
	if n >= 10 {
		parts[1], parts[0] = digits[n-10:n-7], digits[:n-10]
	} else {
		parts[1] = digits[:n-7]
	}
	return parts
}

var streetSuffixes = map[string]string{
	"street": "st", "st": "st", "avenue": "ave", "ave": "ave", "av": "ave", "drive": "dr", "dr": "dr",
	"road": "rd", "rd": "rd", "boulevard": "blvd", "blvd": "blvd", "lane": "ln", "ln": "ln",
	"court": "ct", "ct": "ct", "place": "pl", "pl": "pl", "way": "way", "highway": "hwy", "hwy": "hwy",
	"parkway": "pkwy", "pkwy": "pkwy", "circle": "cir", "cir": "cir", "terrace": "ter", "ter": "ter",
	"square": "sq", "sq": "sq", "trail": "trl", "trl": "trl",
}

var suiteMarks = map[string]bool{"suite": true, "ste": true, "apt": true, "apartment": true, "unit": true, "floor": true, "fl": true, "room": true, "rm": true}

// streetParts splits the first line of an address into its number, name,
// suffix ("st", "ave") and suite number.
func streetParts(s string) (number, name, suffix, suite string) {
	line, _, _ := strings.Cut(strings.ReplaceAll(s, "\r", ""), "\n")
	ws := words(strings.ReplaceAll(line, "#", " suite "))
	for i, w := range ws {
		if suiteMarks[w] && i+1 < len(ws) {
			suite, ws = strings.Join(ws[i+1:], ""), ws[:i]
			break
		}
	}
	if len(ws) > 1 && unicode.IsDigit([]rune(ws[0])[0]) {
		number, ws = ws[0], ws[1:]
	}
	if n := len(ws); n > 1 && streetSuffixes[ws[n-1]] != "" {
		suffix, ws = streetSuffixes[ws[n-1]], ws[:n-1]
	}
	return number, strings.Join(ws, " "), suffix, suite
}

// zipParts splits a postal code into its first five characters and the rest.
func zipParts(s string) (first, rest string) {
	s = alnum(s)
	if len(s) > 5 {
		return s[:5], s[5:]
	}
	return s, ""
}

// website is a web address without its scheme, "www.", path and port.
func website(s string) string {
	s = fold(s)
	if _, after, ok := strings.Cut(s, "://"); ok {
		s = after
	}
	if at := strings.IndexAny(s, "/?#:"); at >= 0 {
		s = s[:at]
	}
	return strings.TrimPrefix(s, "www.")
}
