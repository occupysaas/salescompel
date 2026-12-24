// Package duplicates finds records that duplicate the one being saved, with
// matching rules and duplicate rules (Plan 77).
//
// The comparison code here is SalesCompel's own. It follows the behavior the
// public Salesforce pages describe (which fields a method compares, the
// thresholds, the documented examples) and does not reproduce Salesforce's
// algorithms or dictionaries. docs/compat/plan-77-duplicate-rules.md lists
// the differences.
package duplicates

import (
	"math"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// fold lowercases s, removes accents and trims it.
func fold(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.TrimSpace(s)) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// words splits folded text on everything but letters and digits.
func words(s string) []string {
	return strings.FieldsFunc(fold(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// alnum keeps the letters and digits of folded text.
func alnum(s string) string { return strings.Join(words(s), "") }

func percent(v float64) int { return int(math.Round(100 * max(0, min(1, v)))) }

// editCost is the weighted edit distance between a and b. replace gives the
// cost of replacing x with y, between 0 and 1.
func editCost[T comparable](a, b []T, replace func(x, y T) float64) float64 {
	prev := make([]float64, len(b)+1)
	for j := range prev {
		prev[j] = float64(j)
	}
	for i := range a {
		cur := make([]float64, len(b)+1)
		cur[0] = float64(i + 1)
		for j := range b {
			sub := prev[j]
			if a[i] != b[j] {
				sub += replace(a[i], b[j])
			}
			cur[j+1] = min(sub, prev[j+1]+1, cur[j]+1)
		}
		prev = cur
	}
	return prev[len(b)]
}

func whole[T comparable](T, T) float64 { return 1 }

// editScore scores two strings by the insertions, deletions and replacements
// that turn one into the other: "vp sales" and "vp of sales" score 73.
func editScore(a, b string) int {
	x, y := []rune(a), []rune(b)
	if len(x) == 0 || len(y) == 0 {
		return 0
	}
	return percent(1 - editCost(x, y, whole[rune])/float64(max(len(x), len(y))))
}

var keyRows = []string{"1234567890", "qwertyuiop", "asdfghjkl", "zxcvbnm"}

// keyboardScore is editScore with half the cost for two keys that sit next
// to each other on a QWERTY keyboard.
func keyboardScore(a, b string) int {
	x, y := []rune(a), []rune(b)
	if len(x) == 0 || len(y) == 0 {
		return 0
	}
	near := func(p, q rune) float64 {
		for i, row := range keyRows {
			at := strings.IndexRune(row, p)
			if at < 0 {
				continue
			}
			for _, j := range []int{i - 1, i, i + 1} {
				if j < 0 || j >= len(keyRows) {
					continue
				}
				if other := strings.IndexRune(keyRows[j], q); other >= 0 && other >= at-1 && other <= at+1 {
					return 0.5
				}
			}
		}
		return 1
	}
	return percent(1 - editCost(x, y, near)/float64(max(len(x), len(y))))
}

// jaroWinklerScore is the Jaro-Winkler similarity, which suits short strings
// such as personal names: "johnny" and "johny" score 97.
func jaroWinklerScore(a, b string) int {
	x, y := []rune(a), []rune(b)
	if len(x) == 0 || len(y) == 0 {
		return 0
	}
	window := max(max(len(x), len(y))/2-1, 0)
	xm, ym := make([]bool, len(x)), make([]bool, len(y))
	matches := 0
	for i := range x {
		for j := max(0, i-window); j < min(len(y), i+window+1); j++ {
			if !ym[j] && x[i] == y[j] {
				xm[i], ym[j] = true, true
				matches++
				break
			}
		}
	}
	if matches == 0 {
		return 0
	}
	swaps, j := 0, 0
	for i := range x {
		if !xm[i] {
			continue
		}
		for !ym[j] {
			j++
		}
		if x[i] != y[j] {
			swaps++
		}
		j++
	}
	m := float64(matches)
	jaro := (m/float64(len(x)) + m/float64(len(y)) + (m-float64(swaps)/2)/m) / 3
	prefix := 0
	for prefix < min(4, len(x), len(y)) && x[prefix] == y[prefix] {
		prefix++
	}
	return percent(jaro + float64(prefix)*0.1*(1-jaro))
}

var soundPairs = strings.NewReplacer(
	"sch", "sk", "tch", "x", "ph", "f", "gh", "", "ck", "k", "sh", "x", "ch", "x", "th", "t",
	"dg", "j", "kn", "n", "wr", "r", "wh", "w", "qu", "k", "ce", "se", "ci", "si", "cy", "sy",
	"ge", "je", "gi", "ji", "gy", "jy",
)

var soundLetters = strings.NewReplacer("c", "k", "q", "k", "z", "s", "v", "f", "x", "ks")

// minSoundKey is the shortest key that can match: a shorter one stands for
// too many unrelated names ("Lee" and "Lowe").
const minSoundKey = 3

// soundKey is a rough key for how a name sounds: letters that sound alike
// share a code, vowels after the first letter are dropped and repeats are
// folded. "joseph" and "josef" get the same key.
func soundKey(s string) string {
	s = soundLetters.Replace(soundPairs.Replace(alnum(s)))
	var b strings.Builder
	var last rune
	for i, r := range s {
		if i > 0 && strings.ContainsRune("aeiouyhw", r) {
			last = 0
			continue
		}
		if r != last {
			b.WriteRune(r)
		}
		last = r
	}
	return b.String()
}

func soundScore(a, b string) int {
	if x := soundKey(a); len(x) >= minSoundKey && x == soundKey(b) {
		return 100
	}
	return 0
}

// initialsScore matches a first name with its initial: "jonathan" and "j".
func initialsScore(a, b string) int {
	x, y := []rune(alnum(a)), []rune(alnum(b))
	if len(x) > len(y) {
		x, y = y, x
	}
	if len(x) == 1 && len(y) > 1 && x[0] == y[0] {
		return 100
	}
	return 0
}

// acronymScore matches a name with the initials of the other name's words:
// "advanced micro devices" and "amd".
func acronymScore(a, b string) int {
	initials := func(ws []string) string {
		var s strings.Builder
		for _, w := range ws {
			s.WriteRune([]rune(w)[0])
		}
		return s.String()
	}
	x, y := words(a), words(b)
	if len(x) > 1 && len(y) == 1 && initials(x) == y[0] || len(y) > 1 && len(x) == 1 && initials(y) == x[0] {
		return 100
	}
	return 0
}

// overlapScore is the share of distinct words two strings have in common.
func overlapScore(a, b string) int {
	x, y := map[string]bool{}, map[string]bool{}
	for _, w := range words(a) {
		x[w] = true
	}
	for _, w := range words(b) {
		y[w] = true
	}
	common := 0
	for w := range x {
		if y[w] {
			common++
		}
	}
	if total := len(x) + len(y) - common; total > 0 {
		return percent(float64(common) / float64(total))
	}
	return 0
}

// syllables splits a word after each group of vowels. A consonant cluster
// between two vowel groups is split after its first letter, and consonants at
// the end stay with the last syllable.
func syllables(word string) []string {
	rs := []rune(word)
	vowel := func(r rune) bool { return strings.ContainsRune("aeiouy", r) }
	var out []string
	for start, i := 0, 0; i < len(rs); start = i {
		for i < len(rs) && !vowel(rs[i]) {
			i++
		}
		for i < len(rs) && vowel(rs[i]) {
			i++
		}
		j := i
		for j < len(rs) && !vowel(rs[j]) {
			j++
		}
		if j == len(rs) {
			i = j
		} else if j-i > 1 {
			i++
		}
		out = append(out, string(rs[start:i]))
	}
	return out
}

// syllableScore aligns the syllables of two names and scores the edits
// between them. Replacing a syllable costs as much as the two differ.
func syllableScore(a, b string) int {
	split := func(s string) (out []string) {
		for _, w := range words(s) {
			out = append(out, syllables(w)...)
		}
		return out
	}
	x, y := split(a), split(b)
	if len(x) == 0 || len(y) == 0 {
		return 0
	}
	differ := func(p, q string) float64 { return 1 - float64(editScore(p, q))/100 }
	return percent(1 - editCost(x, y, differ)/float64(max(len(x), len(y))))
}
