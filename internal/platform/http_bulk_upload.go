package platform

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"salescompel/internal/bulk"
)

// bulkUploadRoute reports whether the request may carry an upload-sized
// body: PUT .../jobs/ingest/{id}/batches, or a multipart create. Every other
// REST body keeps the 1 MiB limit.
func bulkUploadRoute(r *http.Request, path string) bool {
	return r.Method == "PUT" && strings.Contains(path, "/jobs/ingest/") && strings.HasSuffix(path, "/batches") ||
		r.Method == "POST" && strings.HasSuffix(path, "/jobs/ingest")
}

// bulkBodyLimit leaves room for multipart framing over the upload limit.
const bulkBodyLimit = bulk.MaxUploadBytes + 1<<20

// requestBodyLimit is the largest body path may carry: 1 MiB by default, the
// REST deploy limit, the Bulk upload limit for a 2.0 upload or a 1.0 batch,
// or the External Services Setup limit (12 MB).
func requestBodyLimit(r *http.Request, path string) int64 {
	switch {
	case strings.HasPrefix(path, deployRequestPath):
		return restBodyLimit()
	case path == externalServicesPath || strings.HasPrefix(path, externalServicesPath+"/"):
		return externalServiceBodyLimit
	case bulkUploadRoute(r, path) || bulk1UploadRoute(r, path):
		return bulkBodyLimit
	}
	return 1 << 20
}

// jobPartLimit bounds the job part of a multipart create, as readJobBody
// bounds the body of a plain create.
const jobPartLimit = 1 << 20

// streamLimit bounds an upload or a result download.
const streamLimit = 10 * time.Minute

// uploadContext lets an upload run past the server-wide 15 s request bound
// and the 20 s and 30 s connection limits, which stay for every other route.
// It still ends when the client goes away.
func uploadContext(ctx context.Context, w http.ResponseWriter) (context.Context, context.CancelFunc) {
	rc := http.NewResponseController(w)
	deadline := time.Now().Add(streamLimit)
	_ = rc.SetReadDeadline(deadline)
	_ = rc.SetWriteDeadline(deadline)
	return longContext(ctx, streamLimit)
}

// uploadFault turns a failed read of the body into the answer the client gets.
func uploadFault(e error) error {
	var tooBig *http.MaxBytesError
	if errors.As(e, &tooBig) {
		return &bulk.Error{Status: http.StatusRequestEntityTooLarge, Code: "BULK_API_ERROR", Message: "The upload exceeds the limit of 104857600 bytes per upload request"}
	}
	return e
}

func uploadBatch(svc *bulk.Service, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, id string, fail func(error)) {
	ctx, cancel := uploadContext(ctx, w)
	defer cancel()
	if _, e := svc.Get(ctx, p, bulk.KindIngest, id); e != nil {
		fail(e)
		return
	}
	// Any charset parameter is fine (D32-09); other types are 409.
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "text/csv" {
		shown := strings.TrimSpace(strings.SplitN(r.Header.Get("Content-Type"), ";", 2)[0])
		fail(bulkErr(http.StatusConflict, "BULK_API_ERROR", "Wrong content-type for batch (%s), job is of type: text/csv", shown))
		return
	}
	if e := svc.Upload(ctx, p, id, io.LimitReader(r.Body, bulk.MaxUploadBytes+1)); e != nil {
		fail(uploadFault(e))
		return
	}
	w.WriteHeader(http.StatusCreated)
}

// createWithUpload is the multipart create (D32-01): a `job` JSON part, then
// a `content` text/csv part. The job comes back UploadComplete. A second job
// part is refused and the first job aborted, so one request makes one job.
func createWithUpload(svc *bulk.Service, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, fail func(error)) {
	ctx, cancel := uploadContext(ctx, w)
	defer cancel()
	mr, e := r.MultipartReader()
	if e != nil {
		fail(bulkErr(400, "API_ERROR", "Invalid multipart request"))
		return
	}
	var job *bulk.Job
	abort := func(e error) {
		if job != nil {
			// The client may be gone; the job is still closed.
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			defer cancel()
			if ae := svc.AbortCreate(cleanup, p, job.ID); ae != nil {
				// The job may still be open with its upload: say so, not e.
				fail(ae)
				return
			}
		}
		fail(uploadFault(e))
	}
	for {
		part, e := mr.NextPart()
		if e == io.EOF {
			break
		}
		if e != nil {
			abort(bulkErr(400, "API_ERROR", "Invalid multipart request"))
			return
		}
		switch part.FormName() {
		case "job":
			if job != nil {
				abort(bulkErr(400, "API_ERROR", "A multipart request creates one job"))
				return
			}
			// One byte over the limit shows a part that is too long; a
			// prefix of it is never decoded as the job.
			data, e := io.ReadAll(io.LimitReader(part, jobPartLimit+1))
			if e == io.ErrUnexpectedEOF {
				abort(bulkErr(400, "API_ERROR", "Invalid multipart request"))
				return
			}
			if e != nil {
				abort(uploadFault(e))
				return
			}
			if len(data) > jobPartLimit {
				abort(invalid("JSON_PARSER_ERROR", "Request body too large"))
				return
			}
			b, e := decodeJobBody(data, false)
			if e != nil {
				abort(e)
				return
			}
			b.spec.Kind = bulk.KindIngest
			j, e := svc.Create(ctx, p, b.spec)
			if e != nil {
				abort(e)
				return
			}
			job = &j
		case "content":
			if job == nil {
				abort(bulkErr(400, "API_ERROR", "The job part must come before the content part"))
				return
			}
			if e = svc.Upload(ctx, p, job.ID, io.LimitReader(part, bulk.MaxUploadBytes+1)); e != nil {
				abort(e)
				return
			}
		}
	}
	if job == nil {
		fail(bulkErr(400, "API_ERROR", "No content to map due to end-of-input at [line:1, column:0]"))
		return
	}
	done, e := svc.SetState(ctx, p, bulk.KindIngest, job.ID, bulk.StateUploadComplete)
	if e != nil {
		abort(e)
		return
	}
	writeJSON(w, 200, done.InfoView(bulk.ViewCreate))
}
