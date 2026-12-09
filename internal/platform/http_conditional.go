package platform

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"salescompel/internal/records"
)

// Conditional request headers (D30-21 to D30-25). A record's ETag is a strong
// quoted tag over its 18-character id and SystemModstamp at millisecond
// precision; Last-Modified is LastModifiedDate. Dates compare on whole
// seconds (D30-08).

// recordETag is the tag of a record at modstamp. The tag is opaque; clients
// must not parse it (G30-13).
func recordETag(id string, modstamp time.Time) string {
	sum := sha256.Sum256([]byte(id + ":" + modstamp.UTC().Format("2006-01-02T15:04:05.000Z")))
	return `"` + base64.StdEncoding.EncodeToString(sum[:]) + `"`
}

func lastModified(t time.Time) string { return t.UTC().Format(http.TimeFormat) }

// headerError is a precondition answer with its exact body.
type headerError struct {
	status int
	body   string
}

func (e *headerError) Error() string { return e.body }

func matchFailed(test string) error {
	return &headerError{412, `[{"message":"entity failed ` + test + ` test on update","errorCode":"MATCH_PRECONDITION_FAILED","fields":[]}]`}
}

var (
	errLastModifiedFailed = &headerError{412, `[{"message":"entity failed If-Unmodified-Since test on update","errorCode":"ENTITY_FAILED_IFLASTMODIFIED_ON_UPDATE","fields":[]}]`}
	errBadSinceHeader     = &headerError{400, `[{"errorCode":"BAD_HEADER","message":"[If-Unmodified-Since]"}]`}
)

// writePrecondition answers with a headerError; it reports whether err was one.
func writePrecondition(w http.ResponseWriter, err error) bool {
	var he *headerError
	if !errors.As(err, &he) {
		return false
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(he.status)
	_, _ = w.Write([]byte(he.body + "\n"))
	return true
}

// tagList splits an If-Match or If-None-Match value into its tags. A trailing
// --gzip inside the quotes is dropped, as Salesforce's gzip tags carry it.
func tagList(v string) []string {
	var out []string
	for _, t := range strings.Split(v, ",") {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		if strings.HasSuffix(t, `--gzip"`) {
			t = strings.TrimSuffix(t, `--gzip"`) + `"`
		}
		out = append(out, t)
	}
	return out
}

// tagMatches is the strong comparison: * matches any live row, a W/ tag never.
func tagMatches(header, etag string) bool {
	for _, t := range tagList(header) {
		if t == "*" || t == etag {
			return true
		}
	}
	return false
}

// validDate parses an HTTP date that is not after now; ok is false for
// anything else.
func validDate(v string) (time.Time, bool) {
	t, err := http.ParseTime(strings.TrimSpace(v))
	if err != nil || t.After(time.Now()) {
		return time.Time{}, false
	}
	return t, true
}

// notModified decides a GET (D30-22). If-None-Match, when present, alone
// decides (RFC 9110: If-Modified-Since is then ignored; the observed table
// has no combined case). It returns whether to answer 304 and whether the 304
// carries the ETag (only an If-None-Match match does). If-Match and
// If-Unmodified-Since are ignored on GET.
func notModified(r *http.Request, etag string, modified time.Time) (answer, withETag bool) {
	if v := r.Header.Get("If-None-Match"); v != "" {
		return tagMatches(v, etag), true
	}
	if t, ok := validDate(r.Header.Get("If-Modified-Since")); ok {
		return !modified.UTC().Truncate(time.Second).After(t), false
	}
	return false, false
}

// recordHeaders sets ETag and Last-Modified for st.
func recordHeaders(w http.ResponseWriter, st records.Stamps) {
	w.Header().Set("ETag", recordETag(st.ID, st.System))
	w.Header().Set("Last-Modified", lastModified(st.Modified))
}

// serveNotModified answers 304 with no body.
func serveNotModified(w http.ResponseWriter, st records.Stamps, withETag bool) {
	w.Header().Set("Last-Modified", lastModified(st.Modified))
	if withETag {
		w.Header().Set("ETag", recordETag(st.ID, st.System))
	}
	w.WriteHeader(http.StatusNotModified)
}

// patchPrecondition builds the PATCH check (D30-23) from the request headers,
// or nil when none apply. It runs under the row lock. Order: If-Match, then
// If-None-Match, then If-Unmodified-Since.
func patchPrecondition(r *http.Request) records.Precondition {
	match, none, since := r.Header.Get("If-Match"), r.Header.Get("If-None-Match"), r.Header.Get("If-Unmodified-Since")
	if match == "" && none == "" && since == "" {
		return nil
	}
	return func(st records.Stamps) error {
		etag := recordETag(st.ID, st.System)
		if match != "" && !tagMatches(match, etag) {
			return matchFailed("If-Match")
		}
		if none != "" && tagMatches(none, etag) {
			return matchFailed("If-None-Match")
		}
		if since != "" {
			t, ok := validDate(since)
			if !ok {
				return errBadSinceHeader
			}
			if t.Before(st.Modified.UTC().Truncate(time.Second)) {
				return errLastModifiedFailed
			}
		}
		return nil
	}
}

// writeDescribe answers a describe-style GET (D30-25). The ETag is a hash of
// the response body, so it changes exactly when the answer does, whoever asks;
// Last-Modified is the catalog's creation time, the only stored metadata time
// (G30-14), so If-Modified-Since is not honoured: it could hide a change.
func writeDescribe(w http.ResponseWriter, r *http.Request, v any, changed time.Time) {
	raw, err := json.Marshal(v)
	if err != nil {
		writeError(w, problem(500, "INTERNAL_ERROR", "Describe failed"))
		return
	}
	sum := sha256.Sum256(raw)
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Last-Modified", lastModified(changed))
	if h := r.Header.Get("If-None-Match"); h != "" && tagMatches(h, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(200)
	_, _ = w.Write(append(raw, '\n'))
}
