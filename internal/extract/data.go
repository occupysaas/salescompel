package extract

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"salescompel/internal/bundle"
)

// maxSOQL is the longest query text the REST query endpoint accepts.
const maxSOQL = 100000

// DataResult is one object's outcome: the rows written, or why the object
// could not be read.
type DataResult struct {
	Rows         int64
	Inaccessible *bundle.InaccessibleEntry
}

// ExtractObject writes data/<Name>.csv with the object's fields as columns.
// where is an optional SOQL WHERE clause body. It returns an error only for
// ErrUnauthorized, ErrLimit, cancellation and writer failures; any other API
// error removes the partial file and reports the object inaccessible.
func ExtractObject(ctx context.Context, c *Client, w *bundle.Writer, o Object, where string) (DataResult, error) {
	soql := "SELECT " + strings.Join(o.Fields, ",") + " FROM " + o.Name
	if where != "" {
		soql += " WHERE " + where
	}
	inacc := func(reason string) DataResult {
		return DataResult{Inaccessible: &bundle.InaccessibleEntry{Area: "data", Object: o.Name, Reason: reason}}
	}
	if len(soql) > maxSOQL {
		return inacc("query too long"), nil
	}
	rel := "data/" + o.Name + ".csv"
	f, err := w.Create(rel)
	if err != nil {
		return DataResult{}, err
	}
	cw := csv.NewWriter(f)
	n, err := WriteRows(ctx, c, soql, o.Fields, func(row []string) error { return cw.Write(row) })
	if err == nil {
		cw.Flush()
		err = cw.Error()
	}
	if err != nil {
		f.Close()
		var ae *APIError
		if errors.As(err, &ae) && !errors.Is(err, ErrUnauthorized) && !errors.Is(err, ErrLimit) {
			if rerr := w.Remove(rel); rerr != nil {
				return DataResult{}, rerr
			}
			return inacc(ae.Code), nil
		}
		return DataResult{}, err
	}
	if err := f.Close(); err != nil {
		return DataResult{}, err
	}
	return DataResult{Rows: n}, nil
}

// WriteRows runs the query, follows nextRecordsUrl, and calls emit with the
// header first (the first emit call is always the header, even for zero
// rows) and then one row per record, in header order. It returns the number
// of records, not counting the header. A cancelled context returns the
// context error; a malformed or looping paging chain is a BAD_RESPONSE
// APIError.
func WriteRows(ctx context.Context, c *Client, soql string, header []string, emit func(row []string) error) (int64, error) {
	if err := emit(header); err != nil {
		return 0, err
	}
	var n int64
	path := "query?q=" + url.QueryEscape(soql)
	followed := map[string]bool{}
	for path != "" {
		rc, err := c.GetBody(ctx, path)
		if err != nil {
			return n, err
		}
		var page struct {
			Done           *bool            `json:"done"`
			Records        []map[string]any `json:"records"`
			NextRecordsURL string           `json:"nextRecordsUrl"`
		}
		dec := json.NewDecoder(rc)
		dec.UseNumber()
		err = dec.Decode(&page)
		rc.Close()
		if err != nil {
			if cerr := ctx.Err(); cerr != nil {
				return n, cerr
			}
			return n, &APIError{Status: 200, Code: "BAD_RESPONSE", Op: opName(path)}
		}
		for _, rec := range page.Records {
			row := make([]string, len(header))
			for i, h := range header {
				row[i] = cell(rec[h])
			}
			if err := emit(row); err != nil {
				return n, err
			}
			n++
		}
		next := page.NextRecordsURL
		if (next == "" && page.Done != nil && !*page.Done) || (next != "" && followed[next]) {
			return n, &APIError{Status: 200, Code: "BAD_RESPONSE", Op: opName(path)}
		}
		followed[next] = true
		path = next
	}
	return n, nil
}

// cell formats one JSON value as a CSV cell. Nested objects are not columns.
func cell(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case bool:
		if x {
			return "true"
		}
		return "false"
	case json.Number:
		return x.String()
	case string:
		return strings.ReplaceAll(x, "\x00", "")
	}
	return ""
}
