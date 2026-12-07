package platform

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"salescompel/internal/mdapi"
	"salescompel/internal/metadeploy"
)

const deployRequestPath = apiBase + "metadata/deployRequest"

type deployEntity struct {
	DeployOptions *mdapi.DeployOptions `json:"deployOptions"`
}

// readDeployParts streams the multipart body: the zip in `file` and the options
// in `entity_content` or `json`.
func readDeployParts(r *http.Request) ([]byte, mdapi.DeployOptions, error) {
	var opts mdapi.DeployOptions
	bad := invalid("INVALID_REQUEST", "Expected multipart/form-data with the parts file and entity_content")
	kind, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || kind != "multipart/form-data" || params["boundary"] == "" {
		return nil, opts, bad
	}
	// fail reports a body over the limit as 413 and any other read error as 400.
	fail := func(err error) error {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			return problem(413, "REQUEST_ENTITY_TOO_LARGE", "The deployment package is too large")
		}
		return bad
	}
	var zip []byte
	haveZip := false
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, opts, bad
	}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, opts, fail(err)
		}
		switch part.FormName() {
		case "file":
			zip, err = io.ReadAll(part)
			haveZip = true
		case "entity_content", "json":
			var raw []byte
			if raw, err = io.ReadAll(io.LimitReader(part, 1<<20)); err == nil {
				var entity deployEntity
				if err = json.Unmarshal(raw, &entity); err == nil && entity.DeployOptions != nil {
					opts = *entity.DeployOptions
				}
			}
		default:
			_, err = io.Copy(io.Discard, part)
		}
		if err != nil {
			return nil, opts, fail(err)
		}
	}
	if !haveZip {
		return nil, opts, bad
	}
	return zip, opts, nil
}

func serveDeployRequest(s *Store, p Principal, w http.ResponseWriter, r *http.Request, id string) {
	if !metadataAccess(p) {
		writeError(w, problem(403, "INSUFFICIENT_ACCESS", "Insufficient access to the Metadata API"))
		return
	}
	ctx := r.Context()
	if id == "" {
		if !method(w, r, "POST") {
			return
		}
		zip, opts, e := readDeployParts(r)
		if e != nil {
			writeError(w, e)
			return
		}
		var newID string
		e = inMetadataTx(ctx, s, p, func(q metadeploy.Querier) (err error) {
			newID, err = metadeploy.StartDeploy(ctx, q, p.Tenant, p.User, zip, opts)
			return err
		})
		if e != nil {
			writeError(w, dbError(e))
			return
		}
		writeDeployRequest(ctx, w, 201, s, p, newID, &opts, false)
		return
	}
	if !method(w, r, "GET") {
		return
	}
	writeDeployRequest(ctx, w, 200, s, p, id, nil, r.URL.Query().Get("includeDetails") == "true")
}

func writeDeployRequest(ctx context.Context, w http.ResponseWriter, status int, s *Store, p Principal, id string, opts *mdapi.DeployOptions, details bool) {
	var result mdapi.DeployResult
	e := inMetadataTx(ctx, s, p, func(q metadeploy.Querier) (err error) {
		result, err = metadeploy.DeployStatus(ctx, q, p.Tenant, id, details)
		return err
	})
	if errors.Is(e, metadeploy.ErrNotFound) {
		writeError(w, problem(404, "NOT_FOUND", "The requested resource does not exist"))
		return
	}
	if e != nil {
		writeError(w, dbError(e))
		return
	}
	writeJSON(w, status, map[string]any{"id": id, "deployOptions": opts, "deployResult": result.REST(), "validatedDeployRequestId": nil})
}

// sourceMemberDescribe matches the Tooling API describe of SourceMember. An org
// without source tracking answers it with the 404 below, word for word, and the
// Salesforce CLI then retrieves without tracking; any other text fails the
// retrieve (docs/compat/plan-35-metadata-subset.md).
func sourceMemberDescribe(parts []string) bool {
	return len(parts) == 4 && parts[0] == "tooling" && parts[1] == "sobjects" && parts[2] == "SourceMember" && parts[3] == "describe"
}
