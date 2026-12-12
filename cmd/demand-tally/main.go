// Command demand-tally ranks roadmap items from shared dry-run reports
// (issues labeled "demand") and 👍 votes on roadmap issues (labeled
// "roadmap-vote"). It reads issues with the gh CLI, or from files saved
// with the same `gh issue list --json` fields.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"

	"salescompel/internal/demand"
)

const fields = "number,body,reactionGroups"

func main() {
	repo := flag.String("repo", "occupysaas/salescompel", "GitHub repository")
	reportsFile := flag.String("reports", "", "read report issues from this JSON file instead of gh")
	roadmapFile := flag.String("roadmap", "", "read roadmap issues from this JSON file instead of gh")
	flag.Parse()
	m, err := demand.LoadMap()
	if err != nil {
		fail(err)
	}
	reports, err := load(*reportsFile, *repo, "demand")
	if err != nil {
		fail(err)
	}
	roadmap, err := load(*roadmapFile, *repo, "roadmap-vote")
	if err != nil {
		fail(err)
	}
	fmt.Print(m.Markdown(reports, roadmap))
}

func load(file, repo, label string) ([]demand.Issue, error) {
	var raw []byte
	var err error
	if file != "" {
		raw, err = os.ReadFile(file)
	} else {
		raw, err = exec.Command("gh", "issue", "list", "-R", repo, "--label", label,
			"--state", "all", "--limit", "1000", "--json", fields).Output()
	}
	if err != nil {
		return nil, fmt.Errorf("%s issues: %w", label, err)
	}
	var out []demand.Issue
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("%s issues: %w", label, err)
	}
	return out, nil
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "demand-tally:", err)
	os.Exit(1)
}
