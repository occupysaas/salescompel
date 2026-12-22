package platform

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"salescompel/internal/records"
)

// serveProcessApprovals is the Process Approvals resource (Plan 75): GET
// lists the active approval processes by object, POST submits, approves,
// rejects or recalls. Each POST request runs on its own; one that fails
// rolls back alone and answers with its errors.
func serveProcessApprovals(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request) {
	if !method(w, r, "GET", "POST") {
		return
	}
	if r.Method == "GET" {
		out := map[string][]map[string]any{}
		err := s.within(ctx, p, func(s *Store, p Principal) error {
			defs, err := s.recordTx(p).ApprovalDefinitions(ctx)
			for _, d := range defs {
				if !d.Active {
					continue
				}
				var description any
				if d.Description != "" {
					description = d.Description
				}
				out[d.Object] = append(out[d.Object], map[string]any{"description": description, "id": d.ID, "name": d.Label, "object": d.Object, "sortOrder": d.Order})
			}
			return err
		})
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"approvals": out})
		return
	}
	requests, err := approvalRequests(r)
	if err != nil {
		writeError(w, err)
		return
	}
	results := make([]map[string]any, len(requests))
	now := time.Now().UTC()
	err = s.within(ctx, p, func(s *Store, p Principal) error {
		tx := s.recordTx(p)
		for i, req := range requests {
			res, err := tx.ProcessApproval(ctx, req, now)
			var api *APIError
			if errors.As(err, &api) && api.Status < 500 {
				failed := itemFailure(api, "")
				results[i] = map[string]any{"actorIds": nil, "entityId": nil, "errors": failed["errors"], "instanceId": nil,
					"instanceStatus": nil, "newWorkitemIds": []string{}, "success": false}
				continue
			}
			if err != nil {
				return err
			}
			var actors any
			if len(res.ActorIDs) > 0 {
				actors = res.ActorIDs
			}
			results[i] = map[string]any{"actorIds": actors, "entityId": res.EntityID, "errors": nil, "instanceId": res.InstanceID,
				"instanceStatus": res.InstanceStatus, "newWorkitemIds": res.NewWorkitemIDs, "success": true}
		}
		return nil
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, results)
}

// approvalRequests reads {"requests":[...]}. skipEntryCriteria may be a
// boolean or the string "true" or "false", as the documented example sends.
func approvalRequests(r *http.Request) ([]records.ApprovalRequest, error) {
	bad := invalid("JSON_PARSER_ERROR", "The request body must be {\"requests\":[...]} with at least one request.")
	data, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, bad
	}
	var envelope struct {
		Requests []map[string]json.RawMessage `json:"requests"`
	}
	if json.Unmarshal(data, &envelope) != nil || len(envelope.Requests) == 0 {
		return nil, bad
	}
	if len(envelope.Requests) > 200 {
		return nil, invalid("LIMIT_EXCEEDED", "A request can carry at most 200 approval requests.")
	}
	out := make([]records.ApprovalRequest, 0, len(envelope.Requests))
	for _, raw := range envelope.Requests {
		var req records.ApprovalRequest
		text := func(key string, dst *string) error {
			v, ok := raw[key]
			if !ok || string(v) == "null" {
				return nil
			}
			if json.Unmarshal(v, dst) != nil {
				return invalid("JSON_PARSER_ERROR", key+" must be a string.")
			}
			return nil
		}
		for key, dst := range map[string]*string{"actionType": &req.ActionType, "contextId": &req.ContextID, "contextActorId": &req.ContextActorID,
			"comments": &req.Comments, "processDefinitionNameOrId": &req.Process} {
			if err := text(key, dst); err != nil {
				return nil, err
			}
		}
		if v, ok := raw["nextApproverIds"]; ok && string(v) != "null" {
			if json.Unmarshal(v, &req.NextApproverIDs) != nil {
				return nil, invalid("JSON_PARSER_ERROR", "nextApproverIds must be a list of IDs.")
			}
		}
		if v, ok := raw["skipEntryCriteria"]; ok && string(v) != "null" {
			var b bool
			var s string
			switch {
			case json.Unmarshal(v, &b) == nil:
			case json.Unmarshal(v, &s) == nil && (strings.EqualFold(s, "true") || strings.EqualFold(s, "false")):
				b = strings.EqualFold(s, "true")
			default:
				return nil, invalid("JSON_PARSER_ERROR", "skipEntryCriteria must be true or false.")
			}
			req.SkipEntryCriteria = b
		}
		out = append(out, req)
	}
	return out, nil
}
