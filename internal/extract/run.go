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
	// Delta makes the run a delta: only what changed since Delta.Since.
	Delta *Delta
	// Resume continues the interrupted run kept in Out+".partial".
	Resume bool
	// NoResume removes the partial folder on every failure, for a caller
	// that offers no way to resume.
	NoResume bool
}

// Summary counts what a run wrote. Deleted and DeletionGaps are a delta's:
// the deletions listed, and the objects whose deletions may be incomplete.
type Summary struct {
	Path         string
	Objects      int
	Rows         int64
	Files        int
	Components   int
	Inaccessible int
	Deleted      int64
	DeletionGaps int
}

// InterruptedError is a failed run whose finished part was kept in Partial,
// for a later run with Options.Resume.
type InterruptedError struct {
	Err     error
	Partial string
}

func (e *InterruptedError) Error() string { return e.Err.Error() }
func (e *InterruptedError) Unwrap() error { return e.Err }

// run is one extraction in progress.
type run struct {
	ctx     context.Context
	c       *Client
	w       *bundle.Writer
	o       Options
	st      *runState
	partial string
	// installing is set once the resume state is dropped.
	installing bool
	began      time.Time
	// said holds the objects whose earlier start was reported.
	said map[string]bool
}

// now is the source-independent clock: Options.Now moved on by the time the
// run has taken.
func (r *run) now() time.Time {
	return r.o.Now.Add(time.Since(r.began))
}

// Run extracts the org into o.Out. It writes o.Out+".partial" and renames it
// into place on success. When a run fails after finishing at least one
// object, the partial folder is kept and the error is an *InterruptedError;
// otherwise the partial folder is removed. An existing o.Out is left as it
// was on any error.
func Run(ctx context.Context, c *Client, o Options) (Summary, error) {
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
		return Summary{}, err
	}
	o.Out = out
	if o.Delta != nil && o.Delta.Path != "" && replaces(o.Out, o.Delta.Path) {
		return Summary{}, fmt.Errorf("--out %s would replace the earlier bundle %s; write the delta to another folder", o.Out, o.Delta.Path)
	}
	r := &run{ctx: ctx, c: c, o: o, partial: o.Out + ".partial", began: time.Now()}
	if o.Resume {
		err = r.resume()
	} else {
		err = r.start()
	}
	if err != nil {
		return Summary{}, err
	}
	err = r.extractAll()
	if err == nil {
		err = r.finish()
	}
	if err != nil {
		// Once the resume state is dropped, only the final move can fail
		// (G83-11): nothing is left to resume.
		if !o.NoResume && !r.installing && r.worthKeeping() {
			return Summary{}, &InterruptedError{Err: err, Partial: r.partial}
		}
		os.RemoveAll(r.partial)
		return Summary{}, err
	}
	sum := r.st.Sum
	sum.Path = o.Out
	return sum, nil
}

// start begins a new bundle in the partial folder, replacing a left-over one.
func (r *run) start() error {
	if err := os.RemoveAll(r.partial); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(r.partial), 0o700); err != nil {
		return err
	}
	w, err := bundle.NewWriter(r.partial, bundle.ManifestSource{Kind: r.o.SourceKind, APIVersion: r.o.APIVersion}, r.o.Now)
	if err != nil {
		return err
	}
	r.w, r.st = w, &runState{Version: stateVersion, Fingerprint: fingerprint(r.o, r.c.base), Done: map[string]bool{}}
	return nil
}

// finish writes the manifest and moves the bundle into place. The resume
// state is kept until the manifest is written, so a failure before the move
// leaves a run that can be resumed; a resumed run removes the manifest with
// the other top-level files.
func (r *run) finish() error {
	if err := r.w.Close(); err != nil {
		return err
	}
	if err := r.dropState(); err != nil {
		return err
	}
	r.installing = true
	return install(r.partial, r.o.Out, r.o.Force)
}

// replaces reports whether writing out would replace or remove the bundle
// at base: base is out, or inside it.
func replaces(out, base string) bool {
	if fo, err := os.Stat(out); err == nil {
		if fb, err := os.Stat(base); err == nil && os.SameFile(fo, fb) {
			return true
		}
	}
	abs := func(p string) string {
		if a, err := filepath.Abs(p); err == nil {
			p = a
		}
		if e, err := filepath.EvalSymlinks(p); err == nil {
			p = e
		}
		return p
	}
	rel, err := filepath.Rel(abs(out), abs(base))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (r *run) say(format string, a ...any) {
	if r.o.Progress != nil {
		fmt.Fprintf(r.o.Progress, format+"\n", a...)
	}
}

func (r *run) record(e *bundle.InaccessibleEntry) {
	if e != nil {
		r.w.Inaccessible(*e)
		r.st.Sum.Inaccessible++
	}
}

func (r *run) extractAll() error {
	ctx, c, w, o, st := r.ctx, r.c, r.w, r.o, r.st
	if err := r.identify(); err != nil {
		return err
	}
	if len(st.Done) == 0 {
		st.Writer = w.State()
		if err := r.save(); err != nil {
			return err
		}
	}
	if !o.NoData {
		names, dropped, err := listObjects(ctx, c, o.Objects, o.SourceKind)
		if err != nil {
			return err
		}
		if o.SourceKind == "salescompel" && !st.Done[droppedStep] {
			// Declared so a reconcile does not report them as not exported.
			for _, n := range dropped {
				r.record(&bundle.InaccessibleEntry{Area: "data", Object: n, Reason: "not extracted: share, history or feed object"})
			}
			if err := r.checkpoint(droppedStep); err != nil {
				return err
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
		for _, n := range append(plain, files...) {
			if st.Done[n] {
				continue
			}
			if err := r.object(n); err != nil {
				return err
			}
			if err := r.checkpoint(n); err != nil {
				return err
			}
		}
		if wantLinks && !st.Done[linkObject] {
			if err := r.links(); err != nil {
				return err
			}
			if err := r.checkpoint(linkObject); err != nil {
				return err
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
		st.Sum.Components = res.Components
		for _, e := range res.Inaccessible {
			w.Inaccessible(e)
			st.Sum.Inaccessible++
		}
		r.say("metadata: %d components", res.Components)
	}
	w.SetSource(bundle.ManifestSource{Kind: o.SourceKind, APIVersion: o.APIVersion, Edition: st.Edition, OrgID: st.OrgID, Namespace: namespace})
	w.Update(func(m *bundle.Manifest) { m.CoveredUntil, m.Delta = st.coveredUntil(), st.Delta })
	return nil
}

// object extracts one object's rows and, in a delta, its deletions.
func (r *run) object(n string) error {
	ctx, c, w, st := r.ctx, r.c, r.w, r.st
	obj, err := Describe(ctx, c, n)
	if err != nil {
		if code, ok := refusal(err); ok {
			r.record(&bundle.InaccessibleEntry{Area: "data", Object: n, Reason: code})
			return nil
		}
		return err
	}
	where, whole := r.changedSince(obj)
	if n == "Attachment" || n == "ContentVersion" {
		j, err := openJournal(r.partial, n)
		if err != nil {
			return err
		}
		res, entries, err := extractFileObject(ctx, c, w, obj, fileOptions{allVersions: r.o.SourceKind == "salescompel", where: where, journal: j})
		if cerr := j.close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
		r.record(res.Inaccessible)
		for i := range entries {
			r.record(&entries[i])
		}
		if res.Inaccessible != nil {
			return nil
		}
		st.Sum.Objects++
		st.Sum.Rows += res.Rows
		st.Sum.Files += int(res.Files)
		r.say("object %s: %d rows", n, res.Rows)
		r.say("files %s: %d files", n, res.Files)
		if n == "ContentVersion" {
			st.HaveVersions, st.DocIDs = true, res.DocIDs
		}
		r.copiedWhole(obj, whole)
		return r.deletions(obj)
	}
	res, err := ExtractObject(ctx, c, w, obj, where)
	if err != nil {
		return err
	}
	r.record(res.Inaccessible)
	if res.Inaccessible != nil {
		return nil
	}
	st.Sum.Objects++
	st.Sum.Rows += res.Rows
	r.say("object %s: %d rows", n, res.Rows)
	r.copiedWhole(obj, whole)
	return r.deletions(obj)
}

// links extracts ContentDocumentLink for the extracted documents. A delta
// asks about every document, since an unchanged one can gain a link.
func (r *run) links() error {
	st := r.st
	if !st.HaveVersions {
		r.record(&bundle.InaccessibleEntry{Area: "data", Object: linkObject, Reason: "needs ContentVersion"})
		return nil
	}
	docIDs := st.DocIDs
	if st.Delta != nil {
		all, reason, err := r.allDocumentIDs()
		if err != nil {
			return err
		}
		if reason != "" {
			r.record(&bundle.InaccessibleEntry{Area: "data", Object: linkObject, Reason: reason})
			return nil
		}
		docIDs = all
	}
	var described Object
	whole := false
	res, err := extractLinks(r.ctx, r.c, r.w, docIDs, func(o Object) (where string) {
		described = o
		where, whole = r.changedSince(o)
		return where
	})
	if err != nil {
		return err
	}
	r.record(res.Inaccessible)
	if res.Inaccessible != nil {
		return nil
	}
	st.Sum.Objects++
	st.Sum.Rows += res.Rows
	r.say("object %s: %d rows", linkObject, res.Rows)
	r.copiedWhole(described, whole)
	return r.deletions(described)
}

// identify reads the org's edition and ID and fixes the time the bundle
// covers the source up to. A resumed run must be against the same org.
func (r *run) identify() error {
	st := r.st
	edition, err := orgEdition(r.ctx, r.c)
	if err != nil {
		return err
	}
	id, err := orgID(r.ctx, r.c)
	if err != nil {
		return err
	}
	if r.o.Resume && st.OrgID != "" && id != "" && st.OrgID != id {
		return errors.New("the interrupted run read another org; sign in to the same org, or run without --resume to start over")
	}
	// An org that would not say who it is this time keeps what it said before.
	if edition != "" || !r.o.Resume {
		st.Edition = edition
	}
	if id != "" || !r.o.Resume {
		st.OrgID = id
	}
	if st.Until == "" {
		st.Until = r.c.SourceTime(r.o.Now).UTC().Truncate(time.Minute).Format(time.RFC3339)
	}
	return r.beginDelta()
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
