package extract

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"salescompel/internal/bundle"
)

// Options controls one extraction.
type Options struct {
	SourceKind string
	Out        string
	Force      bool
	Objects    []string
	NoData     bool
	NoMetadata bool
	NoFiles    bool
	APIVersion string
	Now        time.Time
	Progress   io.Writer
	// RetrievePoll and RetrieveDeadline default to 5s and 30 minutes.
	RetrievePoll     time.Duration
	RetrieveDeadline time.Duration
}

// Summary counts what a run wrote.
type Summary struct {
	Path         string
	Objects      int
	Rows         int64
	Files        int
	Components   int
	Inaccessible int
}

// Run extracts the org into o.Out. It writes o.Out+".partial" and renames it
// into place on success; on any error the partial folder is removed and an
// existing o.Out is left as it was.
func Run(ctx context.Context, c *Client, o Options) (Summary, error) {
	var sum Summary
	if o.SourceKind == "" {
		o.SourceKind = "salesforce"
	}
	if o.APIVersion == "" {
		o.APIVersion = "65.0"
	}
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	if o.RetrievePoll == 0 {
		o.RetrievePoll = 5 * time.Second
	}
	if o.RetrieveDeadline == 0 {
		o.RetrieveDeadline = 30 * time.Minute
	}
	out, err := PrepareOut(o.Out, o.Force)
	if err != nil {
		return sum, err
	}
	o.Out = out
	partial := o.Out + ".partial"
	if err := os.RemoveAll(partial); err != nil {
		return sum, err
	}
	if err := os.MkdirAll(filepath.Dir(partial), 0o700); err != nil {
		return sum, err
	}
	w, err := bundle.NewWriter(partial, bundle.ManifestSource{Kind: o.SourceKind, APIVersion: o.APIVersion}, o.Now)
	if err != nil {
		return sum, err
	}
	if err := extractAll(ctx, c, w, o, &sum); err != nil {
		os.RemoveAll(partial)
		return Summary{}, err
	}
	if err := w.Close(); err != nil {
		os.RemoveAll(partial)
		return Summary{}, err
	}
	if err := install(partial, o.Out, o.Force); err != nil {
		os.RemoveAll(partial)
		return Summary{}, err
	}
	sum.Path = o.Out
	return sum, nil
}

// PrepareOut checks the output path before anything is read from the org and
// returns it cleaned. The path must be a new or empty directory, or, with
// force, a non-empty directory. A file, "." or "/" is never accepted, and
// neither is a left-over <out>.old from an earlier forced run.
func PrepareOut(out string, force bool) (string, error) {
	if out == "" {
		return "", errors.New("output directory is required")
	}
	clean := filepath.Clean(out)
	if b := filepath.Base(clean); b == "." || b == ".." || b == string(filepath.Separator) {
		return "", fmt.Errorf("%s is not a usable output directory", out)
	}
	if _, err := os.Lstat(clean + ".old"); err == nil {
		return "", fmt.Errorf("%s.old exists from an earlier run; remove or rename it first", clean)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	fi, err := os.Lstat(clean)
	if errors.Is(err, os.ErrNotExist) {
		return clean, nil
	}
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("%s exists and is not a directory", clean)
	}
	ents, err := os.ReadDir(clean)
	if err != nil {
		return "", err
	}
	if len(ents) > 0 && !force {
		return "", fmt.Errorf("%s exists and is not empty; use --force to replace it", clean)
	}
	return clean, nil
}

// install renames partial to out. A non-empty out is moved aside only with
// force, and removed only after the new folder is in place.
func install(partial, out string, force bool) error {
	fi, err := os.Lstat(out)
	if err != nil {
		return os.Rename(partial, out)
	}
	if !fi.IsDir() {
		return fmt.Errorf("%s exists and is not a directory", out)
	}
	ents, err := os.ReadDir(out)
	if err != nil {
		return err
	}
	if len(ents) > 0 && !force {
		return fmt.Errorf("%s exists and is not empty; use --force to replace it", out)
	}
	old := out + ".old"
	if _, err := os.Lstat(old); err == nil {
		return fmt.Errorf("%s exists; remove or rename it first", old)
	}
	if err := os.Rename(out, old); err != nil {
		return err
	}
	if err := os.Rename(partial, out); err != nil {
		if rerr := os.Rename(old, out); rerr != nil {
			return errors.Join(err, fmt.Errorf("could not restore %s; the previous output is in %s", out, old))
		}
		return err
	}
	return os.RemoveAll(old)
}

func extractAll(ctx context.Context, c *Client, w *bundle.Writer, o Options, sum *Summary) error {
	say := func(format string, a ...any) {
		if o.Progress != nil {
			fmt.Fprintf(o.Progress, format+"\n", a...)
		}
	}
	record := func(e *bundle.InaccessibleEntry) {
		if e != nil {
			w.Inaccessible(*e)
			sum.Inaccessible++
		}
	}
	if !o.NoData {
		names, dropped, err := listObjects(ctx, c, o.Objects, o.SourceKind)
		if err != nil {
			return err
		}
		if o.SourceKind == "salescompel" {
			// Declared so a reconcile does not report them as not exported.
			for _, n := range dropped {
				record(&bundle.InaccessibleEntry{Area: "data", Object: n, Reason: "not extracted: share, history or feed object"})
			}
		}
		var plain, files []string
		wantLinks := false
		for _, n := range names {
			switch n {
			case "ContentDocumentLink":
				// Listed by default only when files are on; always when selected.
				wantLinks = !o.NoFiles || len(o.Objects) > 0
			case "Attachment", "ContentVersion":
				if !o.NoFiles {
					files = append(files, n)
				}
			default:
				plain = append(plain, n)
			}
		}
		var docIDs []string
		haveVersions := false
		for _, n := range append(plain, files...) {
			obj, err := Describe(ctx, c, n)
			if err != nil {
				var ae *APIError
				if errors.As(err, &ae) && !errors.Is(err, ErrUnauthorized) && !errors.Is(err, ErrLimit) {
					record(&bundle.InaccessibleEntry{Area: "data", Object: n, Reason: ae.Code})
					continue
				}
				return err
			}
			if n == "Attachment" || n == "ContentVersion" {
				res, entries, err := extractFileObject(ctx, c, w, obj, o.SourceKind == "salescompel")
				if err != nil {
					return err
				}
				record(res.Inaccessible)
				for i := range entries {
					record(&entries[i])
				}
				if res.Inaccessible == nil {
					sum.Objects++
					sum.Rows += res.Rows
					sum.Files += int(res.Files)
					say("object %s: %d rows", n, res.Rows)
					say("files %s: %d files", n, res.Files)
					if n == "ContentVersion" {
						haveVersions = true
						docIDs = res.DocIDs
					}
				}
				continue
			}
			res, err := ExtractObject(ctx, c, w, obj, "")
			if err != nil {
				return err
			}
			record(res.Inaccessible)
			if res.Inaccessible == nil {
				sum.Objects++
				sum.Rows += res.Rows
				say("object %s: %d rows", n, res.Rows)
			}
		}
		if wantLinks && !haveVersions {
			record(&bundle.InaccessibleEntry{Area: "data", Object: "ContentDocumentLink", Reason: "needs ContentVersion"})
		}
		if wantLinks && haveVersions {
			res, err := ExtractLinks(ctx, c, w, docIDs)
			if err != nil {
				return err
			}
			record(res.Inaccessible)
			if res.Inaccessible == nil {
				sum.Objects++
				sum.Rows += res.Rows
				say("object ContentDocumentLink: %d rows", res.Rows)
			}
		}
	}
	var namespace string
	if !o.NoMetadata {
		res, err := ExtractMetadata(ctx, c, w, o.APIVersion, o.RetrievePoll, o.RetrieveDeadline)
		if err != nil {
			return err
		}
		namespace = res.Namespace
		sum.Components = res.Components
		for _, e := range res.Inaccessible {
			w.Inaccessible(e)
			sum.Inaccessible++
		}
		say("metadata: %d components", res.Components)
	}
	edition, err := orgEdition(ctx, c)
	if err != nil {
		return err
	}
	id, err := orgID(ctx, c)
	if err != nil {
		return err
	}
	w.SetSource(bundle.ManifestSource{Kind: o.SourceKind, APIVersion: o.APIVersion, Edition: edition, OrgID: id, Namespace: namespace})
	return nil
}

// orgEdition returns the org's edition, or "" when it cannot be read. Only a
// lost session or cancellation is an error.
func orgEdition(ctx context.Context, c *Client) (string, error) {
	return orgField(ctx, c, "OrganizationType")
}

// orgID returns the org's ID, or "" when it cannot be read.
func orgID(ctx context.Context, c *Client) (string, error) {
	return orgField(ctx, c, "Id")
}

// orgField reads one field of the single Organization row.
func orgField(ctx context.Context, c *Client, field string) (string, error) {
	var r struct {
		Records []map[string]any `json:"records"`
	}
	err := c.GetJSON(ctx, "query?q="+url.QueryEscape("SELECT "+field+" FROM Organization"), &r)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if errors.Is(err, ErrUnauthorized) {
			return "", err
		}
		return "", nil
	}
	if len(r.Records) == 0 {
		return "", nil
	}
	v, _ := r.Records[0][field].(string)
	return strings.TrimSpace(v), nil
}
