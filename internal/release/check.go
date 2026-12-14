// Package release validates the tag and changelog for a release commit.
package release

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

const number = "(0|[1-9][0-9]*)"
const preID = "(" + number + "|[0-9]*[A-Za-z-][0-9A-Za-z-]*)"

var semver = regexp.MustCompile("^" + number + "\\." + number + "\\." + number +
	"(-" + preID + "(\\." + preID + ")*)?(\\+[0-9A-Za-z-]+(\\.[0-9A-Za-z-]+)*)?$")

// Check returns an empty version for an untagged dry run.
func Check(tags []string, changelog []byte, onMain bool, branch string) (string, error) {
	var releases []string
	for _, tag := range tags {
		if strings.HasPrefix(tag, "v") {
			releases = append(releases, tag)
		}
	}
	switch len(releases) {
	case 0:
		return "", nil
	case 1:
	default:
		sort.Strings(releases)
		return "", fmt.Errorf("commit has %d release tags: %s", len(releases), strings.Join(releases, ", "))
	}
	v := releases[0][1:]
	if !semver.MatchString(v) {
		return "", fmt.Errorf("tag v%s is not semver", v)
	}
	heading := "## [" + v + "]"
	for line := range strings.SplitSeq(string(changelog), "\n") {
		line = strings.TrimRight(line, " \t\r")
		if line == heading || strings.HasPrefix(line, heading+" ") || strings.HasPrefix(line, heading+"\t") {
			if branch == "release" && !onMain {
				return "", fmt.Errorf("release commit is not on main")
			}
			return v, nil
		}
	}
	return "", fmt.Errorf("CHANGELOG.md has no %s section", heading)
}
