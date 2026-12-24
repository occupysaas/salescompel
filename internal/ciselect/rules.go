package ciselect

import (
	"path"
	"strings"
)

// otherGroups are the acceptance groups besides the Go shards, go-1 to go-N.
var otherGroups = []string{"api", "browser", "clients", "data", "lab", "web"}

var rules = []struct{ patterns, groups string }{
	{"api/** internal/**/openapi* internal/**/*openapi*.go compat/clients/**", "api clients data"},
	{"compat/clients/node/**", "clients lab web browser"},
	{"web/** locales/languages.json locales/messages/*.json", "web browser"},
	{"compat/schemas/** compat/fixtures/** docs/compat/**/*.yaml api/candidate-openapi.yaml", "lab"},
	{"internal/metadata/seed_sharing.go internal/platform/sharing_admin.go internal/platform/testdata/describe-field-types.json", "lab"},
	{"internal/migration/** internal/platform/schema.sql go.mod go.sum .github/** scripts/** ci/** compat/clients/node/src/candidate-acceptance*", "full"},
	{"internal/policy/policytest/** **/*helpers_test.go **/testutil_test.go **/dbtest_test.go **/*fixture_test.go", "full"},
}

// Match path segments independently so ** can consume zero or more directories.
func matches(pattern, name string) bool {
	first, rest, more := strings.Cut(pattern, "/")
	segment, tail, deeper := strings.Cut(name, "/")
	if first == "**" {
		return !more || matches(rest, name) || (deeper && matches(pattern, tail))
	}
	ok, _ := path.Match(first, segment)
	return ok && more == deeper && (!more || matches(rest, tail))
}

func docsOnly(name string) bool {
	return matches("*.md", name) || strings.HasPrefix(name, "openspec/") || (strings.HasPrefix(name, "docs/") && !matches("docs/compat/**/*.yaml", name))
}
