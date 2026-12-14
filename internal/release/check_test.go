package release

import "testing"

func TestCheck(t *testing.T) {
	for _, tc := range []struct {
		name, branch                string
		tags                        []string
		onMain                      bool
		changelog, version, message string
	}{
		{"dry", "release", []string{"nightly"}, false, "", "", ""},
		{"stable", "release", []string{"nightly", "v0.1.0"}, true, "## [0.1.0] - today\n", "0.1.0", ""},
		{"candidate", "release", []string{"v0.1.0-rc.1"}, true, "## [0.1.0-rc.1]", "0.1.0-rc.1", ""},
		{"multiple", "release", []string{"v0.1.1", "v0.1.0"}, true, "", "", "commit has 2 release tags: v0.1.0, v0.1.1"},
		{"invalid", "release", []string{"vfoo"}, true, "", "", "tag vfoo is not semver"},
		{"missing", "release", []string{"v0.1.0"}, true, "### [0.1.0]", "", "CHANGELOG.md has no ## [0.1.0] section"},
		{"off-main", "release", []string{"v0.1.0"}, false, "## [0.1.0]", "", "release commit is not on main"},
		{"patch", "release/0.1", []string{"v0.1.0"}, false, "## [0.1.0]", "0.1.0", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			version, err := Check(tc.tags, []byte(tc.changelog), tc.onMain, tc.branch)
			var message string
			if err != nil {
				message = err.Error()
			}
			if version != tc.version || message != tc.message {
				t.Fatalf("got (%q, %q), want (%q, %q)", version, message, tc.version, tc.message)
			}
		})
	}
}
