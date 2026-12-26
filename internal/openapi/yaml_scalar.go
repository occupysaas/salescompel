package openapi

import (
	"math/big"
	"strings"

	"go.yaml.in/yaml/v3"
)

// quotedStyles are the scalar styles that always give a string.
const quotedStyles = yaml.DoubleQuotedStyle | yaml.SingleQuotedStyle | yaml.LiteralStyle | yaml.FoldedStyle

// resolveScalar returns the kind and JSON text of a scalar, or the code that
// refuses it. yaml.v3's own resolution (y.Tag on an untagged scalar) follows
// YAML 1.1 and is not used.
func resolveScalar(y *yaml.Node) (Kind, string, Code) {
	v := y.Value
	if y.Style&yaml.TaggedStyle != 0 {
		return resolveTagged(y.Tag, v)
	}
	if y.Style&quotedStyles != 0 {
		return KindString, v, ""
	}
	switch {
	case isCoreNull(v):
		return KindNull, "", ""
	case isCoreTrue(v):
		return KindBool, "true", ""
	case isCoreFalse(v):
		return KindBool, "false", ""
	case isCoreInt(v):
		return intNumber(v)
	case isCoreFloat(v):
		return KindNumber, decimalText(v), ""
	case isInfOrNaN(v):
		return 0, "", CodeSyntax
	}
	return KindString, v, ""
}

// resolveTagged applies an explicit scalar tag: only the core schema's tags,
// and a value that matches the tag's pattern.
func resolveTagged(tag, v string) (Kind, string, Code) {
	switch tag {
	case "!!str":
		return KindString, v, ""
	case "!!null":
		if isCoreNull(v) {
			return KindNull, "", ""
		}
	case "!!bool":
		if isCoreTrue(v) {
			return KindBool, "true", ""
		}
		if isCoreFalse(v) {
			return KindBool, "false", ""
		}
	case "!!int":
		if isCoreInt(v) {
			return intNumber(v)
		}
	case "!!float":
		if isCoreFloat(v) {
			return KindNumber, decimalText(v), ""
		}
		if isInfOrNaN(v) {
			return 0, "", CodeSyntax
		}
	}
	return 0, "", CodeYAMLTag
}

// intNumber resolves a core-schema integer to a number node's kind and text.
func intNumber(v string) (Kind, string, Code) {
	text, code := intText(v)
	if code != "" {
		return 0, "", code
	}
	return KindNumber, text, ""
}

func isCoreNull(v string) bool {
	switch v {
	case "", "~", "null", "Null", "NULL":
		return true
	}
	return false
}

func isCoreTrue(v string) bool {
	return v == "true" || v == "True" || v == "TRUE"
}

func isCoreFalse(v string) bool {
	return v == "false" || v == "False" || v == "FALSE"
}

// isCoreInt matches [-+]?[0-9]+, 0o[0-7]+ and 0x[0-9a-fA-F]+.
func isCoreInt(v string) bool {
	if rest, ok := strings.CutPrefix(v, "0o"); ok {
		return isDigits(rest, 8)
	}
	if rest, ok := strings.CutPrefix(v, "0x"); ok {
		return isDigits(rest, 16)
	}
	return isDigits(trimSign(v), 10)
}

// isCoreFloat matches [-+]?(\.[0-9]+|[0-9]+(\.[0-9]*)?)([eE][-+]?[0-9]+)?.
func isCoreFloat(v string) bool {
	mant, exp := splitExponent(trimSign(v))
	if exp != "" && !isDigits(trimSign(exp[1:]), 10) {
		return false
	}
	if frac, ok := strings.CutPrefix(mant, "."); ok {
		return isDigits(frac, 10)
	}
	whole, frac, _ := strings.Cut(mant, ".")
	return isDigits(whole, 10) && (frac == "" || isDigits(frac, 10))
}

// isInfOrNaN matches the core schema's infinities and NaN, which JSON cannot
// hold.
func isInfOrNaN(v string) bool {
	switch trimSign(v) {
	case ".inf", ".Inf", ".INF":
		return true
	}
	switch v {
	case ".nan", ".NaN", ".NAN":
		return true
	}
	return false
}

// maxRadixDigits is the most significant digits an octal or hexadecimal
// integer may have: converting one to decimal costs more than linear time.
const maxRadixDigits = 64

// intText writes a core-schema integer as a JSON number of the same value.
// An octal or hexadecimal one with more than maxRadixDigits digits after its
// leading zeros is CodeSyntax.
func intText(v string) (string, Code) {
	base := 0
	switch {
	case strings.HasPrefix(v, "0o"):
		base = 8
	case strings.HasPrefix(v, "0x"):
		base = 16
	default:
		return decimalText(v), ""
	}
	digits := strings.TrimLeft(v[2:], "0")
	if len(digits) > maxRadixDigits {
		return "", CodeSyntax
	}
	if digits == "" {
		return "0", ""
	}
	var n big.Int
	if _, ok := n.SetString(digits, base); !ok {
		// Unreachable: isCoreInt checked the digits.
		return "", CodeSyntax
	}
	return n.String(), ""
}

// decimalText writes a core-schema decimal number as a JSON number of the
// same value: no "+", no surplus leading zeros, a digit before and after any
// point, and the exponent as written.
func decimalText(v string) string {
	sign := ""
	switch {
	case strings.HasPrefix(v, "+"):
		v = v[1:]
	case strings.HasPrefix(v, "-"):
		sign, v = "-", v[1:]
	}
	mant, exp := splitExponent(v)
	whole, frac, _ := strings.Cut(mant, ".")
	whole = strings.TrimLeft(whole, "0")
	if whole == "" {
		whole = "0"
	}
	out := sign + whole
	if frac != "" {
		out += "." + frac
	}
	return out + exp
}

// splitExponent splits v before its first "e" or "E".
func splitExponent(v string) (mant, exp string) {
	if i := strings.IndexAny(v, "eE"); i >= 0 {
		return v[:i], v[i:]
	}
	return v, ""
}

func trimSign(v string) string {
	if strings.HasPrefix(v, "+") || strings.HasPrefix(v, "-") {
		return v[1:]
	}
	return v
}

// isDigits reports whether s is one or more digits of base 8, 10 or 16.
func isDigits(s string, base int) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= '0' && c <= '7':
		case c == '8' || c == '9':
			if base < 10 {
				return false
			}
		case (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F'):
			if base < 16 {
				return false
			}
		default:
			return false
		}
	}
	return true
}
