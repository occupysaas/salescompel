// Package buildinfo reports the version of the running binary. The release
// build sets Version, Commit and Date with -ldflags -X.
package buildinfo

import (
	"fmt"
	"runtime/debug"
)

var (
	Version string
	Commit  string
	Date    string
)

// String returns "salescompel <version> (<commit>, <date>)", filling in
// "dev", the VCS revision and "unknown" for values the build did not set.
func String() string {
	version, commit, date := Version, Commit, Date
	if version == "" {
		version = "dev"
	}
	if commit == "" {
		commit = vcsRevision()
	}
	if date == "" {
		date = "unknown"
	}
	return fmt.Sprintf("salescompel %s (%s, %s)", version, commit, date)
}

func vcsRevision() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" && s.Value != "" {
				if len(s.Value) > 12 {
					return s.Value[:12]
				}
				return s.Value
			}
		}
	}
	return "unknown"
}
