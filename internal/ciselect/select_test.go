package ciselect

import (
	"slices"
	"strings"
	"testing"
)

var graph = map[string][]string{"salescompel/a": {"salescompel/b"}, "salescompel/b": {"salescompel/c"}, "salescompel/c": nil, "salescompel/internal/platform": {"salescompel/c"}}

// Two shards: platform alone fills more than one.
var inputs = Inputs{Shards: 2, Times: map[string]float64{
	"salescompel/a TestA": 100, "salescompel/b TestB": 50, "salescompel/b TestB2": 50,
	"salescompel/internal/platform TestP": 2000,
}}

func check(t *testing.T, path, packages, groups string) {
	t.Helper()
	s, err := Select([]string{path}, graph, inputs)
	if err != nil || s.Full || !slices.Equal(s.GoPackages, strings.Fields(packages)) || !slices.Equal(s.Groups, strings.Fields(groups)) {
		t.Fatalf("%+v, %v", s, err)
	}
}
func TestChangedPackageSelectsReverseDeps(t *testing.T) {
	check(t, "c/x.go", "salescompel/a salescompel/b salescompel/c salescompel/internal/platform", "go-1 go-2")
}
func TestTestFileSelectsItsPackage(t *testing.T) {
	check(t, "b/x_test.go", "salescompel/a salescompel/b", "go-1")
}
func TestNearestPackage(t *testing.T) {
	check(t, "b/testdata/nested/data.json", "salescompel/a salescompel/b", "go-1")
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
		{"compat/clients/node/src/x.ts", "", "api browser clients data lab web"},
		{"api/candidate-openapi.yaml", "", "api clients data lab"},
		{"internal/platform/testdata/describe-field-types.json", "salescompel/internal/platform", "go-1 go-2 lab"},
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
	s, err := Select([]string{"c/x.go"}, g, inputs)
	if err != nil || s.Full || strings.Join(s.Groups, " ") != "api browser clients data go-1 go-2" {
		t.Fatalf("%+v %v", s, err)
	}
	for _, grp := range []string{"api", "browser", "clients", "data", "salescompel/internal/platform"} {
		if !slices.Contains(s.Reasons, Reason{"c/x.go", grp}) {
			t.Errorf("no reason for %s: %+v", grp, s.Reasons)
		}
	}
	s, err = Select([]string{"b/x.go"}, g, inputs)
	if err != nil || strings.Join(s.Groups, " ") != "go-1" {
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
	for _, g := range otherGroups {
		if !reached[g] {
			t.Errorf("group %s has no rule", g)
		}
	}
}
func TestFullTriggers(t *testing.T) {
	for _, p := range strings.Fields("internal/platform/schema.sql go.mod .github/workflows/platform.yml scripts/x.sh compat/clients/node/src/candidate-acceptance-run.ts b/testdata/deleted/x.go c/helpers_test.go unknown.txt") {
		s, err := Select([]string{"web/x", p}, graph, inputs)
		if err != nil || !s.Full || len(s.GoPackages) != 0 || strings.Join(s.Groups, " ") != "api browser clients data go-1 go-2 lab web" || s.GoShards != 2 || !slices.ContainsFunc(s.Reasons, func(r Reason) bool { return r.Path == p }) {
			t.Errorf("%s: %+v %v", p, s, err)
		}
	}
}
func TestDeletedPackageIsFull(t *testing.T) {
	s, err := Select([]string{"deleted/x.go"}, graph, inputs)
	if err != nil || !s.Full || !slices.Contains(s.Reasons, Reason{"deleted/x.go", "full"}) {
		t.Fatalf("%+v %v", s, err)
	}
}
func TestGoShardsFollowSelectedTime(t *testing.T) {
	in := Inputs{Shards: 5, Times: map[string]float64{
		"salescompel/a TestA": 100, "salescompel/b TestB": 3000, "salescompel/c TestC": 99999,
	}}
	for _, tc := range []struct {
		path   string
		shards int
	}{
		{"a/x.go", 1},    // 100 seconds
		{"b/x.go", 3},    // 3,100 seconds, 1,440 a shard
		{"c/x.go", 5},    // never more than the full suite's count
		{"docs/x.md", 0}, // nothing to run
		{"web/src/x.ts", 0},
	} {
		s, err := Select([]string{tc.path}, graph, in)
		var goGroups []string
		for _, g := range s.Groups {
			if strings.HasPrefix(g, "go-") {
				goGroups = append(goGroups, g)
			}
		}
		if err != nil || s.GoShards != tc.shards || len(goGroups) != tc.shards {
			t.Errorf("%s: %+v %v", tc.path, s, err)
		}
	}
}
func TestPackageWithoutTimesStillGetsAShard(t *testing.T) {
	s, err := Select([]string{"a/x.go"}, graph, Inputs{Shards: 4})
	if err != nil || s.GoShards != 1 || !slices.Contains(s.Groups, "go-1") {
		t.Fatalf("%+v %v", s, err)
	}
}
