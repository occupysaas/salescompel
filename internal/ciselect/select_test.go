package ciselect

import (
	"slices"
	"strings"
	"testing"
)

var graph = map[string][]string{"salescompel/a": {"salescompel/b"}, "salescompel/b": {"salescompel/c"}, "salescompel/c": nil, "salescompel/internal/platform": {"salescompel/c"}}

func check(t *testing.T, path, packages, groups string) {
	t.Helper()
	s, err := Select([]string{path}, graph, Inputs{})
	if err != nil || s.Full || !slices.Equal(s.GoPackages, strings.Fields(packages)) || !slices.Equal(s.Groups, strings.Fields(groups)) {
		t.Fatalf("%+v, %v", s, err)
	}
}
func TestChangedPackageSelectsReverseDeps(t *testing.T) {
	check(t, "c/x.go", "salescompel/a salescompel/b salescompel/c salescompel/internal/platform", "database platform-1 platform-2 platform-3 platform-4")
}
func TestTestFileSelectsItsPackage(t *testing.T) {
	check(t, "b/x_test.go", "salescompel/a salescompel/b", "database")
}
func TestNearestPackage(t *testing.T) {
	check(t, "b/testdata/nested/data.json", "salescompel/a salescompel/b", "database")
}
func TestWebOnly(t *testing.T) { check(t, "web/src/x.vue", "", "browser web") }
func TestDocsOnly(t *testing.T) {
	for _, p := range []string{"docs/x.md", "CHANGELOG.md", "openspec/changes/x/proposal.md", "openspec/specs/y.yaml"} {
		check(t, p, "", "")
	}
}
func TestPathGroups(t *testing.T) {
	for _, tc := range []struct{ path, packages, groups string }{
		{"docs/compat/x.yaml", "", "lab"}, {"docs/compat/a/b/x.yaml", "", "lab"},
		{"compat/clients/node/src/x.ts", "", "api browser clients lab web"},
		{"api/candidate-openapi.yaml", "", "api clients lab"},
		{"internal/platform/testdata/describe-field-types.json", "salescompel/internal/platform", "lab platform-1 platform-2 platform-3 platform-4"},
	} {
		check(t, tc.path, tc.packages, tc.groups)
	}
}
func TestServerChangeSelectsServerGroups(t *testing.T) {
	g := map[string][]string{}
	for k, v := range graph {
		g[k] = v
	}
	g["salescompel/cmd/salescompel"] = []string{"salescompel/internal/platform"}
	s, err := Select([]string{"c/x.go"}, g, Inputs{})
	if err != nil || s.Full || strings.Join(s.Groups, " ") != "api browser clients database platform-1 platform-2 platform-3 platform-4" {
		t.Fatalf("%+v %v", s, err)
	}
	for _, grp := range []string{"api", "browser", "clients", "database", "platform-1", "platform-4"} {
		if !slices.Contains(s.Reasons, Reason{"c/x.go", grp}) {
			t.Errorf("no reason for %s: %+v", grp, s.Reasons)
		}
	}
	s, err = Select([]string{"b/x.go"}, g, Inputs{})
	if err != nil || strings.Join(s.Groups, " ") != "database" {
		t.Fatalf("outside binary deps: %+v %v", s, err)
	}
}
func TestEveryGroupReachable(t *testing.T) {
	reached := set{}
	for _, r := range rules {
		for _, g := range strings.Fields(r.groups) {
			reached[g] = true
		}
	}
	for _, g := range allGroups {
		if !reached[g] && g != "database" && !slices.Contains(platformGroups, g) {
			t.Errorf("group %s has no rule", g)
		}
	}
	for _, g := range append([]string{"database"}, platformGroups...) {
		s, _ := Select([]string{"c/x.go"}, graph, Inputs{})
		if !slices.Contains(s.Groups, g) {
			t.Errorf("group %s not selected by a Go change", g)
		}
	}
}
func TestFullTriggers(t *testing.T) {
	for _, p := range strings.Fields("internal/platform/schema.sql go.mod .github/workflows/platform.yml scripts/x.sh compat/clients/node/src/candidate-acceptance-run.ts b/testdata/deleted/x.go c/helpers_test.go unknown.txt") {
		s, err := Select([]string{"web/x", p}, graph, Inputs{})
		if err != nil || !s.Full || len(s.GoPackages) != 0 || strings.Join(s.Groups, " ") != "api browser clients database lab platform-1 platform-2 platform-3 platform-4 web" || !slices.ContainsFunc(s.Reasons, func(r Reason) bool { return r.Path == p }) {
			t.Errorf("%s: %+v %v", p, s, err)
		}
	}
}
func TestDeletedPackageIsFull(t *testing.T) {
	s, err := Select([]string{"deleted/x.go"}, graph, Inputs{})
	if err != nil || !s.Full || !slices.Contains(s.Reasons, Reason{"deleted/x.go", "full"}) {
		t.Fatalf("%+v %v", s, err)
	}
}
