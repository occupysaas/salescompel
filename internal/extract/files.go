package extract

import (
	"context"
	"encoding/csv"
	"errors"
	"io"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"salescompel/internal/bundle"
)

// fileShaColumn is the last column of a file object's CSV: the sha256 of the
// body stored under files/, or empty when there is none.
const fileShaColumn = "SalesCompelFileSha256"

var idRE = regexp.MustCompile(`^[A-Za-z0-9]{15,18}$`)

// FileResult is a file object's outcome. Files counts the rows whose body
// was stored; DocIDs holds the distinct ContentDocumentId values
// (ContentVersion only).
type FileResult struct {
	DataResult
	Files  int64
	DocIDs []string
}

// maxLinkIDs is the most ids one ContentDocumentLink query lists.
const maxLinkIDs = 200

// readFailure marks an error reading the response body, as opposed to a
// failure writing it to the bundle.
type readFailure struct{ io.Reader }

type bodyReadError struct{ err error }

func (e bodyReadError) Error() string { return "read error" }

func (r readFailure) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if err != nil && err != io.EOF {
		return n, bodyReadError{err}
	}
	return n, err
}

// ExtractFileObject writes data/<Name>.csv for Attachment or ContentVersion
// and stores each row's body under files/<sha256>, with the hash in a last
// column. A failed download leaves the hash empty and is counted in the
// returned entries, one per distinct reason. ContentVersion rows with a
// ContentUrl are links and get no download.
func ExtractFileObject(ctx context.Context, c *Client, w *bundle.Writer, o Object) (FileResult, []bundle.InaccessibleEntry, error) {
	return extractFileObject(ctx, c, w, o, fileOptions{})
}

// fileOptions narrows a file object's extraction. allVersions keeps every
// ContentVersion, not only the latest; where is one more SOQL condition;
// journal remembers stored bodies so a resumed run does not download them
// again.
type fileOptions struct {
	allVersions bool
	where       string
	journal     *journal
}

func extractFileObject(ctx context.Context, c *Client, w *bundle.Writer, o Object, fo fileOptions) (FileResult, []bundle.InaccessibleEntry, error) {
	bodyField, where := "Body", ""
	var conds []string
	if o.Name == "ContentVersion" {
		bodyField = "VersionData"
		if !fo.allVersions {
			conds = append(conds, "IsLatest = true")
		}
	}
	if fo.where != "" {
		conds = append(conds, fo.where)
	}
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	soql := "SELECT " + strings.Join(o.Fields, ",") + " FROM " + o.Name + where
	inacc := func(reason string) (FileResult, []bundle.InaccessibleEntry, error) {
		return FileResult{DataResult: DataResult{Inaccessible: &bundle.InaccessibleEntry{Area: "data", Object: o.Name, Reason: reason}}}, nil, nil
	}
	if len(soql) > maxSOQL {
		return inacc("query too long")
	}
	// The pass-1 CSV holds record values: keep it inside the bundle folder
	// (the run's .partial), never in $TMPDIR. It is removed before return.
	tmp, err := os.CreateTemp(w.Dir(), "salescompel-extract-*.csv")
	if err != nil {
		return FileResult{}, nil, err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if err := tmp.Chmod(0o600); err != nil {
		return FileResult{}, nil, err
	}
	tw := csv.NewWriter(tmp)
	n, err := WriteRows(ctx, c, soql, o.Fields, tw.Write)
	if err == nil {
		tw.Flush()
		err = tw.Error()
	}
	if err != nil {
		var ae *APIError
		if errors.As(err, &ae) && !errors.Is(err, ErrUnauthorized) && !errors.Is(err, ErrLimit) {
			return inacc(ae.Code)
		}
		return FileResult{}, nil, err
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return FileResult{}, nil, err
	}
	cr := csv.NewReader(tmp)
	cr.FieldsPerRecord = -1
	header, err := cr.Read()
	if err != nil {
		return FileResult{}, nil, err
	}
	idCol, urlCol, docCol := indexOf(header, "Id"), indexOf(header, "ContentUrl"), indexOf(header, "ContentDocumentId")
	stampCol := indexOf(header, "SystemModstamp")
	var files int64
	docSeen := map[string]bool{}
	var docIDs []string
	rel := "data/" + o.Name + ".csv"
	f, err := w.Create(rel)
	if err != nil {
		return FileResult{}, nil, err
	}
	cw := csv.NewWriter(f)
	fail := func(err error) (FileResult, []bundle.InaccessibleEntry, error) {
		f.Close()
		return FileResult{}, nil, err
	}
	if err := cw.Write(append(header, fileShaColumn)); err != nil {
		return fail(err)
	}
	failed := map[string]int{}
	for {
		row, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fail(err)
		}
		sha := ""
		if o.Name == "ContentVersion" && docCol >= 0 && row[docCol] != "" && !docSeen[row[docCol]] {
			docSeen[row[docCol]] = true
			docIDs = append(docIDs, row[docCol])
		}
		isLink := urlCol >= 0 && row[urlCol] != ""
		if idCol >= 0 && row[idCol] != "" && !isLink {
			reason := "BAD_ID"
			if idRE.MatchString(row[idCol]) {
				// A body is the same while the row's stamp is the same.
				key := row[idCol]
				if stampCol >= 0 {
					key += "|" + row[stampCol]
				}
				if sha, reason, err = fo.journal.stored(w, key); err != nil {
					return fail(err)
				}
				if sha == "" {
					sha, reason, err = downloadBody(ctx, c, w, "sobjects/"+o.Name+"/"+row[idCol]+"/"+bodyField)
					if err == nil && reason == "" {
						err = fo.journal.add(key, sha)
					}
					if err != nil {
						return fail(err)
					}
				}
			}
			if reason != "" {
				failed[reason]++
			} else {
				files++
			}
		}
		if err := cw.Write(append(row, sha)); err != nil {
			return fail(err)
		}
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return fail(err)
	}
	if err := f.Close(); err != nil {
		return FileResult{}, nil, err
	}
	reasons := make([]string, 0, len(failed))
	for r := range failed {
		reasons = append(reasons, r)
	}
	sort.Strings(reasons)
	var entries []bundle.InaccessibleEntry
	for _, r := range reasons {
		entries = append(entries, bundle.InaccessibleEntry{Area: "files", Object: o.Name, Reason: "download failed: " + r, Count: failed[r]})
	}
	return FileResult{DataResult: DataResult{Rows: n}, Files: files, DocIDs: docIDs}, entries, nil
}

// downloadBody stores one body. A failed download returns an empty sha and a
// reason made only of an HTTP status or error code; the error is for
// cancellation, ErrUnauthorized, ErrLimit and bundle write failures.
func downloadBody(ctx context.Context, c *Client, w *bundle.Writer, path string) (sha, reason string, err error) {
	rc, err := c.GetBody(ctx, path)
	if err != nil {
		var ae *APIError
		if errors.As(err, &ae) && !errors.Is(err, ErrUnauthorized) && !errors.Is(err, ErrLimit) {
			if ae.Status >= 300 {
				return "", strconv.Itoa(ae.Status), nil
			}
			return "", ae.Code, nil
		}
		return "", "", err
	}
	defer rc.Close()
	sha, _, err = w.AddFile(readFailure{rc})
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return "", "", cerr
		}
		var be bodyReadError
		if errors.As(err, &be) {
			return "", "read error", nil
		}
		return "", "", err
	}
	return sha, "", nil
}

func indexOf(h []string, name string) int {
	for i, s := range h {
		if s == name {
			return i
		}
	}
	return -1
}

// ExtractLinks writes data/ContentDocumentLink.csv with the links of the
// given ContentDocument ids, queried in batches that keep each query under
// maxSOQL and at most maxLinkIDs ids.
func ExtractLinks(ctx context.Context, c *Client, w *bundle.Writer, docIDs []string) (DataResult, error) {
	return extractLinks(ctx, c, w, docIDs, nil)
}

// extractLinks is ExtractLinks with an optional condition built from the
// described object, which a delta uses to keep only the changed links.
func extractLinks(ctx context.Context, c *Client, w *bundle.Writer, docIDs []string, and func(Object) string) (DataResult, error) {
	const name = "ContentDocumentLink"
	inacc := func(reason string) DataResult {
		return DataResult{Inaccessible: &bundle.InaccessibleEntry{Area: "data", Object: name, Reason: reason}}
	}
	apiErr := func(err error) (string, bool) {
		var ae *APIError
		if errors.As(err, &ae) && !errors.Is(err, ErrUnauthorized) && !errors.Is(err, ErrLimit) {
			return ae.Code, true
		}
		return "", false
	}
	o, err := Describe(ctx, c, name)
	if err != nil {
		if code, ok := apiErr(err); ok {
			return inacc(code), nil
		}
		return DataResult{}, err
	}
	prefix := "SELECT " + strings.Join(o.Fields, ",") + " FROM " + name + " WHERE ContentDocumentId IN ("
	suffix := ""
	if and != nil {
		if cond := and(o); cond != "" {
			suffix = " AND " + cond
		}
	}
	quote := strings.NewReplacer(`\`, `\\`, `'`, `\'`)
	for _, id := range docIDs {
		if len(prefix)+len(quote.Replace(id))+3+len(suffix) > maxSOQL {
			return inacc("query too long"), nil
		}
	}
	rel := "data/" + name + ".csv"
	f, err := w.Create(rel)
	if err != nil {
		return DataResult{}, err
	}
	cw := csv.NewWriter(f)
	if err := cw.Write(o.Fields); err != nil {
		f.Close()
		return DataResult{}, err
	}
	var total int64
	for len(docIDs) > 0 {
		var list strings.Builder
		count := 0
		for count < len(docIDs) && count < maxLinkIDs {
			q := "'" + quote.Replace(docIDs[count]) + "'"
			if count > 0 {
				q = "," + q
			}
			if count > 0 && len(prefix)+list.Len()+len(q)+1+len(suffix) > maxSOQL {
				break
			}
			list.WriteString(q)
			count++
		}
		docIDs = docIDs[count:]
		first := true
		n, err := WriteRows(ctx, c, prefix+list.String()+")"+suffix, o.Fields, func(row []string) error {
			if first {
				first = false
				return nil
			}
			return cw.Write(row)
		})
		total += n
		if err != nil {
			f.Close()
			if code, ok := apiErr(err); ok {
				if rerr := w.Remove(rel); rerr != nil {
					return DataResult{}, rerr
				}
				return inacc(code), nil
			}
			return DataResult{}, err
		}
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		f.Close()
		return DataResult{}, err
	}
	if err := f.Close(); err != nil {
		return DataResult{}, err
	}
	return DataResult{Rows: total}, nil
}
