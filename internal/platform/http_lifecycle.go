package platform

import (
	"context"
	"net/http"
	"time"

	"salescompel/internal/records"
)

// D30-20: REST writes datetimes as 2026-12-08T22:56:28.000+0000, SOAP as
// 2026-12-08T22:56:28.000Z. Both are one-second resolution (D30-08).
const (
	restTimeLayout = "2006-01-02T15:04:05.000+0000"
	soapTimeLayout = "2006-01-02T15:04:05.000Z"
)

func restTime(t time.Time) string { return t.UTC().Format(restTimeLayout) }
func soapTime(t time.Time) string { return t.UTC().Format(soapTimeLayout) }

const changeDateTail = "This operation requires properly formatted 'start' and 'end' date/time parameters to be specified. Please consult the documentation for the format of these date/time fields."

// parseChangeRange reads the start and end of getUpdated and getDeleted
// (D30-18): a missing argument is MISSING_ARGUMENT, start first; one that
// does not parse is INVALID_DATE_FORMAT, start first. The offset is Z or
// +-hh:mm (+-hhmm is accepted too).
func parseChangeRange(start, end string, present func(string) bool) (s, e time.Time, err error) {
	for _, name := range []string{"start", "end"} {
		if !present(name) {
			return s, e, invalid("MISSING_ARGUMENT", "Missing '"+name+"' date argument. "+changeDateTail)
		}
	}
	s, serr := parseChangeDate(start)
	e, eerr := parseChangeDate(end)
	switch {
	case serr != nil:
		return s, e, invalid("INVALID_DATE_FORMAT", "Error parsing the 'start' date string. "+changeDateTail)
	case eerr != nil:
		return s, e, invalid("INVALID_DATE_FORMAT", "Error parsing the 'end' date string. "+changeDateTail)
	}
	return s, e, nil
}

func parseChangeDate(v string) (time.Time, error) {
	t, err := time.Parse("2006-01-02T15:04:05Z07:00", v)
	if err != nil {
		t, err = time.Parse("2006-01-02T15:04:05Z0700", v)
	}
	return t, err
}

type updatedBody struct {
	IDs               []string `json:"ids"`
	LatestDateCovered string   `json:"latestDateCovered"`
}

type deletedEntry struct {
	DeletedDate string `json:"deletedDate"`
	ID          string `json:"id"`
}

type deletedBody struct {
	DeletedRecords        []deletedEntry `json:"deletedRecords"`
	EarliestDateAvailable string         `json:"earliestDateAvailable"`
	LatestDateCovered     string         `json:"latestDateCovered"`
}

// changes runs fn on the caller's record transaction.
func (s *Store) changes(ctx context.Context, p Principal, fn func(*records.Tx) error) error {
	return s.within(ctx, p, func(s *Store, p Principal) error { return fn(s.recordTx(p)) })
}

// serveChanges answers GET /sobjects/{Object}/updated and /deleted.
func serveChanges(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, object, kind string) {
	if !method(w, r, "GET") {
		return
	}
	q := r.URL.Query()
	start, end, err := parseChangeRange(q.Get("start"), q.Get("end"), q.Has)
	if err != nil {
		writeError(w, err)
		return
	}
	if kind == "updated" {
		var ids []string
		var latest time.Time
		err = s.changes(ctx, p, func(t *records.Tx) (e error) { ids, latest, e = t.Updated(ctx, object, start, end); return })
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, 200, updatedBody{ids, restTime(latest)})
		return
	}
	var list []records.DeletedRecord
	var earliest, latest time.Time
	err = s.changes(ctx, p, func(t *records.Tx) (e error) { list, earliest, latest, e = t.Deleted(ctx, object, start, end); return })
	if err != nil {
		writeError(w, err)
		return
	}
	out := deletedBody{make([]deletedEntry, 0, len(list)), restTime(earliest), restTime(latest)}
	for _, d := range list {
		out.DeletedRecords = append(out.DeletedRecords, deletedEntry{restTime(d.DeletedDate), d.ID})
	}
	writeJSON(w, 200, out)
}
