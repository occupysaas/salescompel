package extract

import (
	"context"
	"encoding/csv"
	"errors"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"

	"salescompel/internal/bundle"
)

// fileShaColumn is the last column of a file object's CSV: the sha256 of the
// body stored under files/, or empty when there is none.
const fileShaColumn = "SalesCompelFileSha256"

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
func ExtractFileObject(ctx context.Context, c *Client, w *bundle.Writer, o Object) (DataResult, []bundle.InaccessibleEntry, error) {
	bodyField, where := "Body", ""
	if o.Name == "ContentVersion" {
		bodyField, where = "VersionData", " WHERE IsLatest = true"
	}
	soql := "SELECT " + strings.Join(o.Fields, ",") + " FROM " + o.Name + where
	inacc := func(reason string) (DataResult, []bundle.InaccessibleEntry, error) {
		return DataResult{Inaccessible: &bundle.InaccessibleEntry{Area: "data", Object: o.Name, Reason: reason}}, nil, nil
	}
	if len(soql) > maxSOQL {
		return inacc("query too long")
	}
	tmp, err := os.CreateTemp("", "salescompel-extract-*.csv")
	if err != nil {
		return DataResult{}, nil, err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if err := tmp.Chmod(0o600); err != nil {
		return DataResult{}, nil, err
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
		return DataResult{}, nil, err
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return DataResult{}, nil, err
	}
	cr := csv.NewReader(tmp)
	cr.FieldsPerRecord = -1
	header, err := cr.Read()
	if err != nil {
		return DataResult{}, nil, err
	}
	idCol, urlCol := indexOf(header, "Id"), indexOf(header, "ContentUrl")
	rel := "data/" + o.Name + ".csv"
	f, err := w.Create(rel)
	if err != nil {
		return DataResult{}, nil, err
	}
	cw := csv.NewWriter(f)
	fail := func(err error) (DataResult, []bundle.InaccessibleEntry, error) {
		f.Close()
		return DataResult{}, nil, err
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
		isLink := urlCol >= 0 && row[urlCol] != ""
		if idCol >= 0 && row[idCol] != "" && !isLink {
			var reason string
			sha, reason, err = downloadBody(ctx, c, w, "sobjects/"+o.Name+"/"+row[idCol]+"/"+bodyField)
			if err != nil {
				return fail(err)
			}
			if reason != "" {
				failed[reason]++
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
		return DataResult{}, nil, err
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
	return DataResult{Rows: n}, entries, nil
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
	quote := strings.NewReplacer(`\`, `\\`, `'`, `\'`)
	var total int64
	for len(docIDs) > 0 {
		var list strings.Builder
		count := 0
		for count < len(docIDs) && count < maxLinkIDs {
			q := "'" + quote.Replace(docIDs[count]) + "'"
			if count > 0 {
				q = "," + q
			}
			if count > 0 && len(prefix)+list.Len()+len(q)+1 > maxSOQL {
				break
			}
			list.WriteString(q)
			count++
		}
		docIDs = docIDs[count:]
		first := true
		n, err := WriteRows(ctx, c, prefix+list.String()+")", o.Fields, func(row []string) error {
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
