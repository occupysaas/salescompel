package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"salescompel/internal/release"
)

func run() error {
	output, err := exec.Command("git", "tag", "--points-at", "HEAD").Output()
	if err != nil {
		return fmt.Errorf("git tag: %w", err)
	}
	tags := strings.Fields(string(output))
	branch := os.Getenv("GITHUB_REF_NAME")
	onMain := false
	if branch == "release" {
		err = exec.Command("git", "merge-base", "--is-ancestor", "HEAD", "origin/main").Run()
		var exit *exec.ExitError
		if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) {
			return fmt.Errorf("git merge-base: %w", err)
		}
		onMain = err == nil
	}
	changelog, err := os.ReadFile("CHANGELOG.md")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	version, err := release.Check(tags, changelog, onMain, branch)
	if err != nil {
		return err
	}
	fmt.Printf("version=%s\n", version)
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
