package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"salescompel/internal/extract"
)

const extractUsage = "usage: salescompel extract --out <dir> (--instance-url <url> | --sf-org <alias>) [--api-version 65.0] [--objects A,B] [--no-data] [--no-metadata] [--no-files] [--force]\n" +
	"The access token is read from SALESCOMPEL_SOURCE_TOKEN when --instance-url is used."

// runSF returns the access token and instance URL of a Salesforce CLI org
// alias. Tests replace it.
var runSF = func(ctx context.Context, alias string) (token, instanceURL string, err error) {
	out, err := exec.CommandContext(ctx, "sf", "org", "display", "--target-org", alias, "--json").Output()
	if err != nil {
		var ee *exec.ExitError
		switch {
		case errors.Is(err, exec.ErrNotFound):
			return "", "", errors.New("sf command not found")
		case errors.As(err, &ee):
			return "", "", fmt.Errorf("sf org display failed (exit %d)", ee.ExitCode())
		}
		return "", "", errors.New("sf org display could not be run")
	}
	var r struct {
		Result struct {
			AccessToken string `json:"accessToken"`
			InstanceURL string `json:"instanceUrl"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &r); err != nil || r.Result.AccessToken == "" || r.Result.InstanceURL == "" {
		return "", "", errors.New("sf org display returned no access token or instance URL")
	}
	return r.Result.AccessToken, r.Result.InstanceURL, nil
}

// extractEntry runs `salescompel extract`. It has no timeout: a metadata
// retrieve and large data sets take as long as they take.
func extractEntry(args []string, stdout, stderr io.Writer) (int, error) {
	fs := flag.NewFlagSet("extract", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	out := fs.String("out", "", "output directory")
	instance := fs.String("instance-url", "", "org instance URL")
	sfOrg := fs.String("sf-org", "", "Salesforce CLI org alias")
	version := fs.String("api-version", "65.0", "API version")
	objects := fs.String("objects", "", "comma-separated objects")
	noData := fs.Bool("no-data", false, "skip data")
	noMeta := fs.Bool("no-metadata", false, "skip metadata")
	noFiles := fs.Bool("no-files", false, "skip files")
	force := fs.Bool("force", false, "replace an existing output directory")
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() != 0 || *out == "" || (*instance == "") == (*sfOrg == "") {
		return 1, errors.New(extractUsage)
	}
	cleanOut, err := extract.PrepareOut(*out, *force)
	if err != nil {
		return 1, err
	}
	ctx := context.Background()
	token, base := os.Getenv("SALESCOMPEL_SOURCE_TOKEN"), *instance
	if *sfOrg != "" {
		var err error
		if token, base, err = runSF(ctx, *sfOrg); err != nil {
			return 1, err
		}
	} else if token == "" {
		return 1, errors.New("SALESCOMPEL_SOURCE_TOKEN is not set")
	}
	c, err := extract.NewClient(base, token, *version, nil)
	if err != nil {
		return 1, err
	}
	var only []string
	for _, n := range strings.Split(*objects, ",") {
		if n = strings.TrimSpace(n); n != "" {
			only = append(only, n)
		}
	}
	sum, err := extract.Run(ctx, c, extract.Options{
		Out: cleanOut, Force: *force, Objects: only, NoData: *noData, NoMetadata: *noMeta, NoFiles: *noFiles,
		APIVersion: *version, Now: time.Now(), Progress: stderr,
	})
	if err != nil {
		if errors.Is(err, extract.ErrUnauthorized) {
			return 1, errors.New("the source session expired or the access token is invalid; sign in again and rerun")
		}
		return 1, err
	}
	fmt.Fprintf(stdout, "Wrote %s: %d objects, %d rows, %d files, %d metadata components, %d inaccessible\n",
		sum.Path, sum.Objects, sum.Rows, sum.Files, sum.Components, sum.Inaccessible)
	fmt.Fprintf(stdout, "Next: salescompel import dry-run --tenant <tenant> %s\n", sum.Path)
	return 0, nil
}
