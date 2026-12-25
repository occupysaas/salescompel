package platform

import (
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"

	"salescompel/internal/bulk"
)

// Bulk API 1.0 (Plan 91): batch handlers.

// readV1BatchBody reads a batch body, refusing more than the guide's
// 10,000,000-character limit (counted in bytes).
func readV1BatchBody(r io.Reader) ([]byte, error) {
	body, e := io.ReadAll(io.LimitReader(r, bulk.V1MaxBatchBytes+1))
	if e != nil {
		return nil, uploadFault(e)
	}
	if len(body) > bulk.V1MaxBatchBytes {
		return nil, v1Fault(http.StatusRequestEntityTooLarge, "ExceededQuota",
			fmt.Sprintf("The batch exceeds the limit of %d characters", bulk.V1MaxBatchBytes))
	}
	return body, nil
}

func addV1Batch(svc *bulk.Service, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, jobID string, fail func(error)) {
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	body, e := readV1BatchBody(r.Body)
	if e != nil {
		fail(e)
		return
	}
	j, e := svc.AddV1Batch(ctx, p, jobID, mt, body)
	if e != nil {
		fail(e)
		return
	}
	v, e := svc.GetV1(ctx, p, jobID)
	if e != nil {
		fail(e)
		return
	}
	writeV1Batch(w, 201, j, v.JSONResponse())
}

func getV1Batch(svc *bulk.Service, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, jobID, batchID string, fail func(error)) {
	j, e := svc.GetV1Batch(ctx, p, jobID, batchID)
	if e != nil {
		fail(e)
		return
	}
	v, e := svc.GetV1(ctx, p, jobID)
	if e != nil {
		fail(e)
		return
	}
	writeV1Batch(w, 200, j, v.JSONResponse())
}

func listV1Batches(svc *bulk.Service, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, jobID string, fail func(error)) {
	v, e := svc.GetV1(ctx, p, jobID)
	if e != nil {
		fail(e)
		return
	}
	if v.JSONResponse() {
		items := make([]map[string]any, len(v.Batches))
		for i, b := range v.Batches {
			items[i] = v1BatchJSON(b)
		}
		writeV1JSON(w, 200, map[string]any{"batchInfo": items})
		return
	}
	out := v1BatchInfoListXML{XMLNS: v1NS}
	for _, b := range v.Batches {
		x := v1BatchXML(b)
		x.XMLNS = ""
		out.Items = append(out.Items, x)
	}
	writeV1XML(w, 200, out)
}

func getV1Request(svc *bulk.Service, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, jobID, batchID string, fail func(error)) {
	ctx, cancel := downloadContext(ctx)
	defer cancel()
	rd, ctype, e := svc.V1Request(ctx, p, jobID, batchID)
	if e != nil {
		fail(e)
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, rd)
}
