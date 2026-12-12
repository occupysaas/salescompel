package ciselect

import (
	"slices"
	"strings"
	"testing"
)

var graph = map[string][]string{"salescompel/a": {"salescompel/b"}, "salescompel/b": {"salescompel/c"}, "salescompel/c": nil, "salescompel/internal/platform": {"salescompel/c"}}

func TestSelection(t *testing.T) {
	for _, tc := range []struct{ name, path, packages, groups string }{
		{"ChangedPackageSelectsReverseDeps", "c/x.go", "salescompel/a salescompel/b salescompel/c salescompel/internal/platform", "database platform"},
		{"TestFileSelectsItsPackage", "b/x_test.go", "salescompel/a salescompel/b", "database"},
		{"NearestPackage", "b/testdata/nested/data.json", "salescompel/a salescompel/b", "database"},
		{"WebOnly", "web/src/x.vue", "", "browser web"}, {"DocsOnly", "docs/x.md", "", ""}, {"Markdown", "CHANGELOG.md", "", ""},
		{"Lab", "docs/compat/x.yaml", "", "lab"}, {"NestedLab", "docs/compat/a/b/x.yaml", "", "lab"},
		{"Clients", "compat/clients/node/src/x.ts", "", "api browser clients lab web"},
		{"API", "api/candidate-openapi.yaml", "", "api clients lab"},
		{"PlatformFixture", "internal/platform/testdata/describe-field-types.json", "salescompel/internal/platform", "lab platform"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := Select([]string{tc.path}, graph, Inputs{})
			if err != nil || s.Full || !slices.Equal(s.GoPackages, strings.Fields(tc.packages)) || !slices.Equal(s.Groups, strings.Fields(tc.groups)) {
				t.Fatalf("%+v, %v", s, err)
			}
		})
	}
}
func TestFullTriggers(t *testing.T) {
	for _, p := range strings.Fields("internal/platform/schema.sql go.mod .github/workflows/platform.yml scripts/x.sh compat/clients/node/src/candidate-acceptance-run.ts deleted/x.go b/testdata/deleted/x.go c/helpers_test.go unknown.txt") {
		s, err := Select([]string{"web/x", p}, graph, Inputs{})
		if err != nil || !s.Full || len(s.GoPackages) != 0 || strings.Join(s.Groups, " ") != "api browser clients database lab platform web" || !slices.ContainsFunc(s.Reasons, func(r Reason) bool { return r.Path == p }) {
			t.Errorf("%s: %+v %v", p, s, err)
		}
	}
}
