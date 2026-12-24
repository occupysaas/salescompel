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
	"regexp"
	"strings"
	"time"

	"salescompel/internal/extract"
)

const extractUsage = "usage: salescompel extract --out <dir> (--instance-url <url> | --sf-org <alias>) [--api-version 65.0] [--objects A,B] [--no-data] [--no-metadata] [--no-files] [--since <time|bundle>] [--resume] [--force]\n" +
	"The access token is read from SALESCOMPEL_SOURCE_TOKEN when --instance-url is used."

// resumeHint follows the error of a run whose finished part was kept.
const resumeHint = "The finished part is kept in %s. Run the same command with --resume to continue, or without it to start over."

const connectHint = "could not connect to the source; check the instance URL and, for a private certificate, SSL_CERT_FILE"

// sessionExpiredHint is what extract and export print when the API rejects
// the session (INVALID_SESSION_ID).
const sessionExpiredHint = "the source session expired or the access token is invalid; sign in again and rerun"

const noTokenMsg = "the sf CLI did not reveal an access token for this org (it may mask it); set SALESCOMPEL_SOURCE_TOKEN and use --instance-url instead"

var sessionIDRE = regexp.MustCompile(`^[A-Za-z0-9!._-]{20,}$`)

// sfOutput runs `sf org display` for the alias. Tests replace it.
var sfOutput = func(ctx context.Context, alias string) ([]byte, error) {
	return exec.CommandContext(ctx, "sf", "org", "display", "--target-org", alias, "--json").Output()
}

// sfShowToken runs `sf org auth show-access-token` for the alias, which CLI
// versions that mask the token in `sf org display` have. Tests replace it.
var sfShowToken = func(ctx context.Context, alias string) ([]byte, error) {
	return exec.CommandContext(ctx, "sf", "org", "auth", "show-access-token", "--target-org", alias, "--json").Output()
}

func isSessionID(t string) bool {
	return !strings.Contains(t, "*") && sessionIDRE.MatchString(t)
}

// runSF returns the access token and instance URL of a Salesforce CLI org
// alias. Tests replace it.
var runSF = func(ctx context.Context, alias string) (token, instanceURL string, err error) {
	out, err := sfOutput(ctx, alias)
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
	if err := json.Unmarshal(out, &r); err != nil || r.Result.InstanceURL == "" {
		return "", "", errors.New("sf org display returned no instance URL")
	}
	// The CLI may mask the token; a masked value is not a session id.
	base := r.Result.InstanceURL
	if !isSessionID(r.Result.AccessToken) {
		r.Result.AccessToken = ""
		if out, err = sfShowToken(ctx, alias); err != nil || json.Unmarshal(out, &r) != nil || !isSessionID(r.Result.AccessToken) {
			return "", "", errors.New(noTokenMsg)
		}
	}
	return r.Result.AccessToken, base, nil
}

// sourceClient signs in to the source: with a Salesforce CLI alias, or with an
// instance URL and SALESCOMPEL_SOURCE_TOKEN.
func sourceClient(ctx context.Context, instance, sfOrg, version string) (*extract.Client, error) {
	token, base := os.Getenv("SALESCOMPEL_SOURCE_TOKEN"), instance
	if sfOrg != "" {
		var err error
		if token, base, err = runSF(ctx, sfOrg); err != nil {
			return nil, err
		}
	} else if token == "" {
		return nil, errors.New("SALESCOMPEL_SOURCE_TOKEN is not set")
	}
	return extract.NewClient(base, token, version, nil)
}

// hinted shows text for err.
type hinted struct {
	text string
	err  error
}

func (h hinted) Error() string { return h.text }
func (h hinted) Unwrap() error { return h.err }

// explainExtract adds what to do to an extract's error.
func explainExtract(err error) error {
	switch {
	case errors.Is(err, extract.ErrUnauthorized):
		return hinted{sessionExpiredHint, err}
	case errors.Is(err, extract.ErrConnection):
		return fmt.Errorf("%w\n%s", err, connectHint)
	}
	return err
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
	since := fs.String("since", "", "extract only what changed since this time or earlier bundle")
	resume := fs.Bool("resume", false, "continue an interrupted run")
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() != 0 || *out == "" || (*instance == "") == (*sfOrg == "") {
		return 1, errors.New(extractUsage)
	}
	var delta *extract.Delta
	if *since != "" {
		var err error
		if delta, err = extract.DeltaFrom(*since); err != nil {
			return 1, err
		}
	}
	cleanOut, err := extract.PrepareOut(*out, *force)
	if err != nil {
		return 1, err
	}
	ctx := context.Background()
	c, err := sourceClient(ctx, *instance, *sfOrg, *version)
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
		APIVersion: *version, Now: time.Now(), Progress: stderr, Delta: delta, Resume: *resume,
	})
	if err != nil {
		var kept *extract.InterruptedError
		interrupted := errors.As(err, &kept)
		err = explainExtract(err)
		if interrupted {
			err = fmt.Errorf("%w\n"+resumeHint, err, kept.Partial)
		}
		return 1, err
	}
	fmt.Fprintf(stdout, "Wrote %s: %d objects, %d rows, %d files, %d metadata components, %d inaccessible\n",
		sum.Path, sum.Objects, sum.Rows, sum.Files, sum.Components, sum.Inaccessible)
	if delta != nil {
		fmt.Fprintf(stdout, "Delta since %s: %d deleted records listed.\n", delta.Since.Format(time.RFC3339), sum.Deleted)
		if sum.DeletionGaps > 0 {
			fmt.Fprintf(stdout, "Warning: the source could not list every deletion for %d objects, so records deleted there may be missing from this delta. "+
				"The dry run names the objects; take a full extraction to be sure of them.\n", sum.DeletionGaps)
		}
	}
	fmt.Fprintln(stdout, "The bundle holds what the signed-in user can see; use an administrator with View All Data for a full copy.")
	if delta != nil && delta.Base != nil {
		fmt.Fprintf(stdout, "Next: salescompel import dry-run --tenant <tenant> --base %s %s\n", *since, sum.Path)
		return 0, nil
	}
	fmt.Fprintf(stdout, "Next: salescompel import dry-run --tenant <tenant> %s\n", sum.Path)
	return 0, nil
}
