package soql

import (
	"regexp"
	"strconv"
	"strings"
)

// RestrictSQL is trusted code, not a second query language exposed to callers.
// Its $n placeholders refer only to its own Args (not outer-query arguments).
// The search builder emits identifiers and static SQL; values stay parameters.
var restrictionParameter = regexp.MustCompile(`\$[0-9]+`)

func (c *compiler) compileRestriction(root string, stmt *Statement) (string, error) {
	if strings.TrimSpace(stmt.SQL) == "" {
		return "", malformed("empty membership restriction")
	}
	base := len(c.args)
	invalid := false
	seen := make([]bool, len(stmt.Args))
	sql := restrictionParameter.ReplaceAllStringFunc(stmt.SQL, func(token string) string {
		n, err := strconv.Atoi(token[1:])
		if err != nil || n < 1 || n > len(stmt.Args) {
			invalid = true
			return token
		}
		seen[n-1] = true
		return "$" + itoa(base+n)
	})
	for _, used := range seen {
		if !used {
			invalid = true
		}
	}
	if invalid {
		return "", malformed("invalid membership restriction parameters")
	}
	c.args = append(c.args, stmt.Args...)
	return root + ".id IN (" + sql + ")", nil
}
