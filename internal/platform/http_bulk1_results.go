package platform

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"salescompel/internal/bulk"
)

// Bulk API 1.0 (Plan 91): the result and request resources.

// getV1Result serves a batch's result: for an ingest batch every record's
// outcome, for a query batch the result id list (no id) or one result page.
func getV1Result(svc *bulk.Service, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, jobID, batchID, resultID string, fail func(error)) {
	parent, e := svc.GetV1(ctx, p, jobID)
	if e != nil {
		fail(e)
		return
	}
	child, e := svc.GetV1Batch(ctx, p, jobID, batchID)
	if e != nil {
		fail(e)
		return
	}
	if child.Kind == bulk.KindQuery {
		serveV1QueryResult(svc, ctx, p, w, r, parent, jobID, batchID, resultID, fail)
		return
	}
	serveV1IngestResult(svc, ctx, p, w, r, parent, jobID, batchID, resultID, fail)
}

func serveV1QueryResult(svc *bulk.Service, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, parent bulk.V1Job, jobID, batchID, resultID string, fail func(error)) {
	ctx, cancel := downloadContext(ctx)
	defer cancel()
	pages, e := svc.V1QueryResultPages(ctx, p, jobID, batchID)
	if e != nil {
		fail(e)
		return
	}
	if resultID == "" {
		ids := make([]string, len(pages))
		for i, n := range pages {
			ids[i] = strconv.Itoa(n)
		}
		if parent.JSONResponse() {
			writeV1JSON(w, 200, map[string]any{"result": ids})
			return
		}
		writeV1XML(w, 200, v1ResultListXML{XMLNS: v1NS, Results: ids})
		return
	}
	page, e := strconv.Atoi(resultID)
	if e != nil {
		fail(v1Fault(404, "InvalidJob", "The requested resource does not exist"))
		return
	}
	rd, e := svc.V1QueryPage(ctx, p, jobID, batchID, page)
	if e != nil {
		fail(e)
		return
	}
	switch parent.ContentType() {
	case bulk.V1XML:
		w.Header().Set("Content-Type", "application/xml; charset=UTF-8")
		w.WriteHeader(200)
		e = v1CSVToXML(w, rd)
	case bulk.V1JSON:
		w.Header().Set("Content-Type", "application/json; charset=UTF-8")
		w.WriteHeader(200)
		e = v1CSVToJSON(w, rd)
	default:
		w.Header().Set("Content-Type", "text/csv; charset=UTF-8")
		w.WriteHeader(200)
		_, e = io.Copy(w, rd)
	}
	if e != nil {
		panic(http.ErrAbortHandler)
	}
}

func serveV1IngestResult(svc *bulk.Service, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, parent bulk.V1Job, jobID, batchID, resultID string, fail func(error)) {
	ctx, cancel := downloadContext(ctx)
	defer cancel()
	// Check the batch before the first byte so a fault still answers as one.
	child, e := svc.GetV1Batch(ctx, p, jobID, batchID)
	if e != nil {
		fail(e)
		return
	}
	switch bulk.V1BatchStateOf(child) {
	case bulk.V1Completed, bulk.V1Failed:
	default:
		fail(v1Fault(400, "InvalidJobState", "The batch has not finished"))
		return
	}
	sink := newV1ResultSink(w, parent.ContentType())
	if resultID != "" {
		no, e := strconv.Atoi(resultID)
		if e != nil {
			fail(v1Fault(404, "InvalidJob", "The requested resource does not exist"))
			return
		}
		row, e := svc.V1IngestResultRow(ctx, p, jobID, batchID, no)
		if e != nil {
			fail(e)
			return
		}
		sink.begin()
		_ = sink.row(row)
		_ = sink.end()
		return
	}
	if e := sink.begin(); e != nil {
		panic(http.ErrAbortHandler)
	}
	e = svc.V1IngestResults(ctx, p, jobID, batchID, sink.row)
	if e != nil {
		if !sink.started() {
			fail(e)
			return
		}
		panic(http.ErrAbortHandler)
	}
	_ = sink.end()
}

// v1ResultSink writes ingest results in the batch's content type.
type v1ResultSink interface {
	begin() error
	row(bulk.V1ResultRow) error
	end() error
	started() bool
}

// v1SplitError splits the stored "CODE:message..." text.
func v1SplitError(s string) (code, msg string) {
	if i := strings.IndexByte(s, ':'); i >= 0 {
		return s[:i], s[i+1:]
	}
	return "", s
}

// XML result sink.
type v1XMLResultSink struct {
	w     io.Writer
	began bool
}

func (x *v1XMLResultSink) started() bool { return x.began }
func (x *v1XMLResultSink) begin() error {
	x.began = true
	_, e := io.WriteString(x.w, xml.Header+`<results xmlns="`+v1NS+`">`)
	return e
}
func (x *v1XMLResultSink) row(r bulk.V1ResultRow) error {
	out := v1ResultXML{ID: r.ID, Success: r.Success, Created: r.Created}
	if !r.Success {
		code, msg := v1SplitError(r.Error)
		out.Errors = []v1ResultErrorXML{{Message: msg, StatusCode: code}}
	}
	b, e := xml.Marshal(out)
	if e != nil {
		return e
	}
	_, e = x.w.Write(b)
	return e
}
func (x *v1XMLResultSink) end() error {
	_, e := io.WriteString(x.w, `</results>`)
	return e
}

// JSON result sink.
type v1JSONResultSink struct {
	w     io.Writer
	began bool
	first bool
}

func (x *v1JSONResultSink) started() bool { return x.began }
func (x *v1JSONResultSink) begin() error {
	x.began, x.first = true, true
	_, e := io.WriteString(x.w, "[")
	return e
}
func (x *v1JSONResultSink) row(r bulk.V1ResultRow) error {
	out := map[string]any{"success": r.Success, "created": r.Created, "id": r.ID, "errors": []v1ResultErrorJSON{}}
	if !r.Success {
		code, msg := v1SplitError(r.Error)
		out["errors"] = []v1ResultErrorJSON{{Message: msg, StatusCode: code}}
	}
	b, e := json.Marshal(out)
	if e != nil {
		return e
	}
	if !x.first {
		if _, e = io.WriteString(x.w, ","); e != nil {
			return e
		}
	}
	x.first = false
	_, e = x.w.Write(b)
	return e
}
func (x *v1JSONResultSink) end() error {
	_, e := io.WriteString(x.w, "]")
	return e
}

type v1ResultErrorJSON struct {
	Message    string `json:"message"`
	StatusCode string `json:"statusCode"`
}

// CSV result sink: the guide's "Id","Success","Created","Error".
type v1CSVResultSink struct {
	w     io.Writer
	began bool
}

func (x *v1CSVResultSink) started() bool { return x.began }
func (x *v1CSVResultSink) begin() error {
	x.began = true
	_, e := io.WriteString(x.w, `"Id","Success","Created","Error"`+"\n")
	return e
}
func (x *v1CSVResultSink) row(r bulk.V1ResultRow) error {
	_, e := io.WriteString(x.w, fmt.Sprintf("%s,%s,%s,%s\n", v1CSVCell(r.ID), v1CSVCell(strconv.FormatBool(r.Success)),
		v1CSVCell(strconv.FormatBool(r.Created)), v1CSVCell(r.Error)))
	return e
}
func (x *v1CSVResultSink) end() error { return nil }

func v1CSVCell(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

// newV1ResultSink picks the sink for a content type.
func newV1ResultSink(w http.ResponseWriter, contentType string) v1ResultSink {
	switch contentType {
	case bulk.V1XML:
		w.Header().Set("Content-Type", "application/xml; charset=UTF-8")
		return &v1XMLResultSink{w: w}
	case bulk.V1JSON:
		w.Header().Set("Content-Type", "application/json; charset=UTF-8")
		return &v1JSONResultSink{w: w}
	default:
		w.Header().Set("Content-Type", "text/csv; charset=UTF-8")
		return &v1CSVResultSink{w: w}
	}
}

// v1CSVToXML renders a stored CSV page as the XML sObjects form.
func v1CSVToXML(w io.Writer, rd io.Reader) error {
	r := bulk.NewReader(rd, ',', "LF")
	header, e := r.Header()
	if e == io.EOF {
		_, e = io.WriteString(w, xml.Header+`<sObjects xmlns="`+v1NS+`"></sObjects>`)
		return e
	} else if e != nil {
		return e
	}
	if _, e = io.WriteString(w, xml.Header+`<sObjects xmlns="`+v1NS+`">`); e != nil {
		return e
	}
	for {
		cells, _, e := r.Next()
		if e == io.EOF {
			break
		}
		var re *bulk.RowError
		if e != nil && !errors.As(e, &re) {
			return e
		}
		if _, e := io.WriteString(w, "<sObject>"); e != nil {
			return e
		}
		for i, name := range header {
			cell := ""
			if i < len(cells) {
				cell = cells[i]
			}
			var b strings.Builder
			if e := xml.EscapeText(&b, []byte(cell)); e != nil {
				return e
			}
			if _, e := fmt.Fprintf(w, "<%s>%s</%s>", name, b.String(), name); e != nil {
				return e
			}
		}
		if _, e := io.WriteString(w, "</sObject>"); e != nil {
			return e
		}
	}
	_, e = io.WriteString(w, "</sObjects>")
	return e
}

// v1CSVToJSON renders a stored CSV page as an array of objects.
func v1CSVToJSON(w io.Writer, rd io.Reader) error {
	r := bulk.NewReader(rd, ',', "LF")
	header, e := r.Header()
	if e == io.EOF {
		_, e = io.WriteString(w, "[]")
		return e
	} else if e != nil {
		return e
	}
	if _, e = io.WriteString(w, "["); e != nil {
		return e
	}
	first := true
	for {
		cells, _, e := r.Next()
		if e == io.EOF {
			break
		}
		var re *bulk.RowError
		if e != nil && !errors.As(e, &re) {
			return e
		}
		m := map[string]string{}
		for i, name := range header {
			if i < len(cells) {
				m[name] = cells[i]
			} else {
				m[name] = ""
			}
		}
		b, e := json.Marshal(m)
		if e != nil {
			return e
		}
		if !first {
			if _, e := io.WriteString(w, ","); e != nil {
				return e
			}
		}
		first = false
		if _, e := w.Write(b); e != nil {
			return e
		}
	}
	_, e = io.WriteString(w, "]")
	return e
}
