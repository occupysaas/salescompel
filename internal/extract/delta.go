package extract

import (
	"encoding/csv"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"sort"
	"time"

	"salescompel/internal/bundle"
)

// Delta makes a run extract only what changed since Since. Base names the
// bundle the delta continues, when it was started from one.
type Delta struct {
	Since time.Time
	Base  *bundle.ManifestBase
}

const (
	// deltaOverlap is how far before Since a delta reads again, so a change
	// that was saved but not yet committed when the earlier run began is not
	// lost (D83-04). Rows read twice are the same rows.
	deltaOverlap = 15 * time.Minute
	// deletedRetention is how long a source lists deletions (S1).
	deletedRetention = 15 * 24 * time.Hour

	linkObject = "ContentDocumentLink"
	// droppedStep is the checkpoint for the skip-list entries of a
	// SalesCompel source. It can't collide with an object name.
	droppedStep = "(skipped objects)"

	soqlTime   = "2006-01-02T15:04:05Z"
	bundleTime = "2006-01-02T15:04:05.000Z"
)

// Deletion gap reasons that are not an API error code.
const (
	GapRetention        = "retention"
	GapPurged           = "purged"
	GapNotReplicateable = "not-replicateable"
	// GapNotSettled: the source's deletion list had not reached even the
	// overlapped start of the span when it was asked.
	GapNotSettled = "not-settled"
)

// DeltaFrom reads the value of --since: a time, or the path of an earlier
// bundle, whose covered-until time becomes Since.
func DeltaFrom(value string) (*Delta, error) {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, value); err == nil {
			return &Delta{Since: t.UTC()}, nil
		}
	}
	if _, err := os.Stat(value); err != nil {
		return nil, errors.New("--since takes a time like 2026-12-01T00:00:00Z or the path of an earlier bundle")
	}
	m, sum, err := bundle.ReadManifest(value)
	if err != nil {
		return nil, err
	}
	since, err := time.Parse(time.RFC3339, m.Until())
	if err != nil {
		return nil, fmt.Errorf("%s does not say when it was extracted", value)
	}
	return &Delta{Since: since.UTC(), Base: &bundle.ManifestBase{CreatedAt: m.CreatedAt, OrgID: m.Source.OrgID, ManifestSHA256: sum}}, nil
}

// sameOrg compares org IDs in their 15- or 18-character form.
func sameOrg(a, b string) bool {
	if len(a) >= 15 && len(b) >= 15 {
		return a[:15] == b[:15]
	}
	return a == b
}

// beginDelta checks a delta's window and base against the org.
func (r *run) beginDelta() error {
	d, st := r.o.Delta, r.st
	if d == nil {
		return nil
	}
	// A resumed delta was checked when it began; its covered-until time may
	// have been lowered since.
	if until, err := time.Parse(time.RFC3339, st.Until); st.Delta == nil && (err != nil || d.Since.After(until)) {
		return fmt.Errorf("--since %s is after the source's time, %s", d.Since.UTC().Format(time.RFC3339), st.Until)
	}
	if d.Base != nil && d.Base.OrgID != "" && st.OrgID != "" && !sameOrg(d.Base.OrgID, st.OrgID) {
		return errors.New("the earlier bundle was extracted from another org")
	}
	if st.Delta == nil {
		st.Delta = &bundle.ManifestDelta{Since: d.Since.UTC().Format(time.RFC3339), Base: d.Base}
	}
	return nil
}

// window returns a delta's since and until.
func (r *run) window() (since, until time.Time) {
	since, _ = time.Parse(time.RFC3339, r.st.Delta.Since)
	until, _ = time.Parse(time.RFC3339, r.st.Until)
	return since, until
}

// changedSince returns the SOQL condition that keeps a delta's changed rows
// of o, or "" for a full run. whole says the run is a delta but o has no
// modification stamp, so it is copied whole.
func (r *run) changedSince(o Object) (where string, whole bool) {
	if r.st.Delta == nil {
		return "", false
	}
	since, _ := r.window()
	for _, f := range []string{"SystemModstamp", "LastModifiedDate"} {
		if indexOf(o.Fields, f) >= 0 {
			return f + " >= " + since.Add(-deltaOverlap).UTC().Truncate(time.Minute).Format(soqlTime), false
		}
	}
	return "", true
}

// copiedWhole lists an extracted object a delta holds in full.
func (r *run) copiedWhole(o Object, whole bool) {
	if d := r.st.Delta; whole && d != nil && !slices.Contains(d.FullObjects, o.Name) {
		d.FullObjects = append(d.FullObjects, o.Name)
		sort.Strings(d.FullObjects)
	}
}

// sourceTime parses a timestamp as the REST API writes it.
func sourceTime(s string) time.Time {
	for _, layout := range []string{"2006-01-02T15:04:05.000Z0700", time.RFC3339, "2006-01-02T15:04:05Z0700"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// deletions writes deleted/<Object>.csv with the records of o deleted in the
// delta's window, and records a gap when the source can't list them all.
func (r *run) deletions(o Object) error {
	st := r.st
	if st.Delta == nil || o.Name == "" {
		return nil
	}
	gap := func(reason string, from time.Time) {
		g := bundle.DeletionGap{Object: o.Name, Reason: reason}
		if !from.IsZero() {
			g.AvailableFrom = from.UTC().Format(time.RFC3339)
		}
		st.Delta.DeletionGaps = append(st.Delta.DeletionGaps, g)
		st.Sum.DeletionGaps++
	}
	if o.Replicateable != nil && !*o.Replicateable {
		gap(GapNotReplicateable, time.Time{})
		return nil
	}
	since, until := r.window()
	start, end := since.Add(-deltaOverlap).UTC().Truncate(time.Minute), until.Add(time.Minute)
	reason, from := "", time.Time{}
	if limit := until.Add(time.Hour - deletedRetention); start.Before(limit) {
		start, reason, from = limit, GapRetention, limit
	}
	found := map[string]string{}
	earliest, latest, code, err := r.deletedBetween(o.Name, start, end, found)
	if err != nil {
		return err
	}
	switch {
	case code != "":
		// What was listed before the refusal (half of a halved span) is kept.
		reason, from = code, time.Time{}
	case !latest.IsZero() && latest.Before(start):
		reason, from = GapNotSettled, time.Time{}
	case earliest.After(start):
		reason, from = GapPurged, earliest
	}
	if reason != "" {
		gap(reason, from)
	}
	// The source may not have settled up to the run's start yet: the next
	// delta then begins where this object's answer ends, even if that is
	// before this delta's own start.
	if code == "" && !latest.IsZero() && latest.Before(until) && !latest.Before(start) {
		st.Until = latest.Truncate(time.Minute).Format(time.RFC3339)
	}
	if len(found) == 0 {
		return nil
	}
	ids := make([]string, 0, len(found))
	for id := range found {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	f, err := r.w.Create("deleted/" + o.Name + ".csv")
	if err != nil {
		return err
	}
	cw := csv.NewWriter(f)
	err = cw.Write([]string{"Id", "DeletedDate"})
	for _, id := range ids {
		if err != nil {
			break
		}
		err = cw.Write([]string{id, found[id]})
	}
	if err == nil {
		cw.Flush()
		err = cw.Error()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	st.Sum.Deleted += int64(len(ids))
	r.say("deleted %s: %d records", o.Name, len(ids))
	return nil
}

// deletedBetween asks the source for the records of name deleted between
// start and end and adds them to found. A window with too many deletions is
// asked for in halves. code is the API's refusal, if it refused.
func (r *run) deletedBetween(name string, start, end time.Time, found map[string]string) (earliest, latest time.Time, code string, err error) {
	var body struct {
		DeletedRecords []struct {
			ID          string `json:"id"`
			DeletedDate string `json:"deletedDate"`
		} `json:"deletedRecords"`
		EarliestDateAvailable string `json:"earliestDateAvailable"`
		LatestDateCovered     string `json:"latestDateCovered"`
	}
	path := "sobjects/" + name + "/deleted?start=" + url.QueryEscape(start.UTC().Format(soqlTime)) + "&end=" + url.QueryEscape(end.UTC().Format(soqlTime))
	if err = r.c.GetJSON(r.ctx, path, &body); err != nil {
		var ae *APIError
		if !errors.As(err, &ae) || errors.Is(err, ErrUnauthorized) || errors.Is(err, ErrLimit) {
			return earliest, latest, "", err
		}
		if ae.Code != "EXCEEDED_ID_LIMIT" || end.Sub(start) <= 4*time.Minute {
			return earliest, latest, ae.Code, nil
		}
		mid := start.Add(end.Sub(start) / 2).Truncate(time.Minute)
		if earliest, _, code, err = r.deletedBetween(name, start, mid, found); err != nil || code != "" {
			return earliest, latest, code, err
		}
		_, latest, code, err = r.deletedBetween(name, mid, end, found)
		return earliest, latest, code, err
	}
	for _, d := range body.DeletedRecords {
		if !idRE.MatchString(d.ID) {
			continue
		}
		when := ""
		if t := sourceTime(d.DeletedDate); !t.IsZero() {
			when = t.Format(bundleTime)
		}
		found[d.ID] = when
	}
	return sourceTime(body.EarliestDateAvailable), sourceTime(body.LatestDateCovered), "", nil
}

// allDocumentIDs lists every document the run extracts versions of. reason
// is the API's refusal, if it refused.
func (r *run) allDocumentIDs() (ids []string, reason string, err error) {
	soql := "SELECT ContentDocumentId FROM ContentVersion"
	if r.o.SourceKind != "salescompel" {
		soql += " WHERE IsLatest = true"
	}
	seen := map[string]bool{}
	header := true
	_, err = WriteRows(r.ctx, r.c, soql, []string{"ContentDocumentId"}, func(row []string) error {
		if header {
			header = false
			return nil
		}
		if id := row[0]; id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
		return nil
	})
	if err != nil {
		var ae *APIError
		if errors.As(err, &ae) && !errors.Is(err, ErrUnauthorized) && !errors.Is(err, ErrLimit) {
			return nil, ae.Code, nil
		}
		return nil, "", err
	}
	return ids, "", nil
}
