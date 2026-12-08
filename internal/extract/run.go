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
	if o.Out == "" {
		return sum, errors.New("output directory is required")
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
	if ents, err := os.ReadDir(o.Out); err == nil && len(ents) > 0 && !o.Force {
		return sum, fmt.Errorf("%s exists and is not empty; use --force to replace it", o.Out)
	}
	partial := o.Out + ".partial"
	if err := os.RemoveAll(partial); err != nil {
		return sum, err
	}
	if err := os.MkdirAll(filepath.Dir(partial), 0o700); err != nil {
		return sum, err
	}
	w, err := bundle.NewWriter(partial, bundle.ManifestSource{Kind: "salesforce", APIVersion: o.APIVersion}, o.Now)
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
	if err := install(partial, o.Out); err != nil {
		os.RemoveAll(partial)
		return Summary{}, err
	}
	sum.Path = o.Out
	return sum, nil
}

// install renames partial to out. An existing out is moved aside first and
// removed only after the new folder is in place.
func install(partial, out string) error {
	old := out + ".old"
	if _, err := os.Lstat(out); err != nil {
		return os.Rename(partial, out)
	}
	if err := os.RemoveAll(old); err != nil {
		return err
	}
	if err := os.Rename(out, old); err != nil {
		return err
	}
	if err := os.Rename(partial, out); err != nil {
		os.Rename(old, out)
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
		names, err := ListObjects(ctx, c, o.Objects)
		if err != nil {
			return err
		}
		var plain, files []string
		for _, n := range names {
			switch n {
			case "ContentDocumentLink":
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
				res, entries, err := ExtractFileObject(ctx, c, w, obj)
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
					if n == "ContentVersion" && res.DocIDs != nil {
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
		if haveVersions {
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
	w.SetSource(bundle.ManifestSource{Kind: "salesforce", APIVersion: o.APIVersion, Edition: edition, Namespace: namespace})
	return nil
}

// orgEdition returns the org's edition, or "" when it cannot be read. Only a
// lost session or cancellation is an error.
func orgEdition(ctx context.Context, c *Client) (string, error) {
	var r struct {
		Records []struct {
			OrganizationType string `json:"OrganizationType"`
		} `json:"records"`
	}
	err := c.GetJSON(ctx, "query?q="+url.QueryEscape("SELECT OrganizationType FROM Organization"), &r)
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
	return strings.TrimSpace(r.Records[0].OrganizationType), nil
}
