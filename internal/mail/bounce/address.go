// Package bounce gives tracked mail a one-time return address and reads the
// delivery reports that come back to it (Plan 80, D80-07 to D80-13).
package bounce

import (
	"errors"
	"regexp"
	"strings"
)

const (
	keyLen   = 12 // the organization key, hex digits
	tokenLen = 26 // 128 bits in base32
	// localMax is the longest local part of an address (RFC 5321, 4.5.3.1.1).
	localMax = 64
	baseMax  = localMax - 1 - keyLen - tokenLen
	// domainMax leaves room for the local part and "@" in a path of 256
	// octets with its angle brackets.
	domainMax = 256 - 2 - localMax - 1
)

var (
	// baseForm is a plain ASCII address without quotes; "+" is ours.
	baseForm = regexp.MustCompile(`^[A-Za-z0-9!#$%&'*/=?^_{|}~-]+(\.[A-Za-z0-9!#$%&'*/=?^_{|}~-]+)*@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*$`)
	// tagForm ends in one of eight characters, because 26 of them hold two
	// bits more than a token has, and those are zero.
	tagForm = regexp.MustCompile(`^[0-9a-f]{12}[a-z2-7]{25}[aeimquy4]$`)
)

// Base is the operator's bounce address. The zero value tracks nothing.
type Base struct{ local, domain string }

// ParseBase reads the bounce address. Its errors don't hold the address.
func ParseBase(address string) (Base, error) {
	if !baseForm.MatchString(address) {
		return Base{}, errors.New(`not a plain email address without "+"`)
	}
	local, domain, _ := strings.Cut(address, "@")
	if len(local) > baseMax {
		return Base{}, errors.New("the part before @ is longer than 25 characters")
	}
	if len(domain) > domainMax {
		return Base{}, errors.New("the domain is too long")
	}
	return Base{local, domain}, nil
}

// Set reports whether there is a bounce address.
func (b Base) Set() bool { return b.local != "" }

// Tag is the return address for one token of an organization.
func (b Base) Tag(orgKey, token string) string {
	return b.local + "+" + orgKey + token + "@" + b.domain
}

// Parse takes a return address apart. Relays may change its case.
func (b Base) Parse(address string) (orgKey, token string, ok bool) {
	if !b.Set() {
		return "", "", false
	}
	local, domain, _ := strings.Cut(asciiLower(address), "@")
	tag, found := strings.CutPrefix(local, asciiLower(b.local)+"+")
	if !found || domain != asciiLower(b.domain) || !tagForm.MatchString(tag) {
		return "", "", false
	}
	return tag[:keyLen], tag[keyLen:], true
}

// asciiLower lowers A to Z only: strings.ToLower maps some other letters,
// such as the Kelvin sign, to ASCII ones.
func asciiLower(s string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, s)
}
