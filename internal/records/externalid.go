package records

import (
	"errors"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
	"strings"
	"unicode/utf8"
)

const externalIDRuleVersion = "trim-nfc-full-fold-v1"

func canonicalExternalID(value string) (string, error) {
	if !utf8.ValidString(value) {
		return "", errors.New("invalid external ID encoding")
	}
	return norm.NFC.String(cases.Fold().String(norm.NFC.String(strings.Trim(value, " ")))), nil
}

// CanonicalExternalID folds an external ID value the way upsert matches it,
// so callers can tell which keys in a batch name the same record.
func CanonicalExternalID(value string) (string, error) { return canonicalExternalID(value) }
