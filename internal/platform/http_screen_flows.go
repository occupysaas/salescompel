package platform

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow"
	"salescompel/internal/flow/interviews"
	"salescompel/internal/flow/value"
	"salescompel/internal/records"
)

// Only this projection reaches a runner, including on a stale revision.
func screenRunView(r interviews.Run) map[string]any {
	return map[string]any{"id": r.ID, "revision": r.Revision, "flowLabel": r.FlowLabel, "recordId": r.RecordID,
		"status": r.Status, "changed": r.Changed, "resumed": r.Resumed, "screen": r.Screen, "pausedText": r.PausedText}
}

func screenFlowError(w http.ResponseWriter, err error) {
	var stale *interviews.StaleError
	var answers *interviews.AnswerError
	var api *APIError
	switch {
	case errors.As(err, &stale):
		writeJSON(w, 409, map[string]any{"errorCode": "STALE_REVISION", "message": stale.Error(), "run": screenRunView(stale.Current)})
	case errors.As(err, &answers):
		writeJSON(w, 400, map[string]any{"errorCode": "INVALID_ANSWERS", "message": answers.Error(), "fields": answers.Fields})
	case errors.Is(err, interviews.ErrNotFound):
		writeError(w, problem(404, "NOT_FOUND", "Screen flow or run not found"))
	case errors.Is(err, interviews.ErrUnavailable):
		writeError(w, problem(409, "FLOW_UNAVAILABLE", "This flow is unavailable."))
	case errors.Is(err, interviews.ErrBusy):
		writeError(w, problem(409, "STEP_IN_PROGRESS", "This step is in progress. Try again shortly."))
	case errors.Is(err, interviews.ErrStepLost):
		writeError(w, problem(409, "STEP_IN_PROGRESS", "The step ran again in another request. Reload the run."))
	case errors.As(err, &api) && (api.Code == "INVALID_INPUT" || api.Code == "BAD_VALUE"):
		writeError(w, invalid("INVALID_INPUT", api.Message))
	default:
		writeError(w, problem(500, "SERVER_UNAVAILABLE", "Request failed"))
	}
}

func screenMenu(ctx context.Context, s *Store, p Principal) (any, error) {
	versions, err := flow.ListActiveScreens(ctx, s.tx)
	if err != nil {
		return nil, err
	}
	items := make([]map[string]string, 0, len(versions))
	for _, v := range versions {
		g, report := flow.Compile(p.Catalog, v.Content)
		if !report.Supported {
			continue
		}
		input := g.Resources["recordId"]
		if input != nil && input.Input && !input.Type.Collection && input.Type.Kind == value.KString {
			items = append(items, map[string]string{"name": v.APIName, "label": v.Label, "description": v.Description})
		}
	}
	return map[string]any{"flows": items}, nil
}

func pausedRunList(ctx context.Context, tx pgx.Tx, c interviews.Caller) (any, error) {
	list, err := interviews.Paused(ctx, tx, c)
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, len(list))
	for i, r := range list {
		items[i] = map[string]any{"id": r.ID, "revision": r.Revision, "flowName": r.FlowName, "flowLabel": r.FlowLabel,
			"reason": r.Reason, "recordId": r.RecordID, "updatedAt": r.UpdatedAt.UTC(), "expiresAt": r.ExpiresAt.UTC()}
	}
	return map[string]any{"runs": items}, nil
}

type startScreenBody struct {
	RequestID string                     `json:"requestId"`
	Inputs    map[string]json.RawMessage `json:"inputs"`
}

type screenStepBody struct {
	Revision *int64                     `json:"revision"`
	Answers  map[string]json.RawMessage `json:"answers"`
	Reason   string                     `json:"reason"`
}

// screenCalloutStep runs a start or next of a callout graph outside any
// request transaction: the screen driver owns the step's transactions, so
// that a callout runs with none open. Its deadline is the request's, moved
// on by the time its callouts take (calloutContext).
func screenCalloutStep(s *Store, p Principal, w http.ResponseWriter, r *http.Request, op, key string, start startScreenBody, step screenStepBody, now time.Time) (any, error) {
	ctx, stop := calloutContext(r.Context(), w)
	defer stop()
	c := interviews.Caller{Tenant: p.Tenant, User: p.User, Now: now}
	var result interviews.Run
	var err error
	if op == "start" {
		result, err = interviews.StartCallouts(ctx, s.screenDriver(p), c, key, start.RequestID, start.Inputs)
	} else {
		result, err = interviews.NextCallouts(ctx, s.screenDriver(p), c, key, *step.Revision, step.Answers)
	}
	if isLimit(err) {
		return nil, invalid("INVALID_INPUT", "The saved run would be too large.")
	}
	return screenRunView(result), err
}

// A flow name can't start with a hyphen. The literal "-" addresses saved runs.
func serveScreenFlows(s *Store, p Principal, w http.ResponseWriter, r *http.Request, parts []string, now time.Time) {
	var op, key string
	var start startScreenBody
	var step screenStepBody
	status := 200
	q := r.URL.Query()
	switch {
	case len(parts) == 0:
		if !method(w, r, "GET") {
			return
		}
		op = "menu"
	case len(parts) == 2 && parts[1] == "runs" && parts[0] != "-":
		if !method(w, r, "POST") {
			return
		}
		if readRuleBody(r, &start) != nil || start.RequestID == "" {
			writeError(w, invalid("INVALID_INPUT", "Expected a start request with a requestId."))
			return
		}
		op, key, status = "start", parts[0], 201
	case len(parts) == 2 && parts[0] == "-" && parts[1] == "runs":
		if !method(w, r, "GET") {
			return
		}
		if q.Get("status") != "paused" {
			writeError(w, invalid("INVALID_INPUT", "Expected status=paused."))
			return
		}
		op = "paused"
	case len(parts) == 3 && parts[0] == "-" && parts[1] == "runs":
		if !method(w, r, "GET", "DELETE") {
			return
		}
		op, key = "get", parts[2]
		if r.Method == "DELETE" {
			op, status = "discard", 204
		}
	case len(parts) == 4 && parts[0] == "-" && parts[1] == "runs":
		op, key = parts[3], parts[2]
		switch op {
		case "lookup":
			if !method(w, r, "GET") {
				return
			}
			if !storableText(q.Get("q")) {
				writeError(w, invalid("INVALID_INPUT", "Invalid search text."))
				return
			}
		case "next", "previous", "pause", "resume":
			if !method(w, r, "POST") {
				return
			}
			if readRuleBody(r, &step) != nil || step.Revision == nil {
				writeError(w, invalid("INVALID_INPUT", "Expected a step with an integer revision."))
				return
			}
		default:
			screenFlowError(w, interviews.ErrNotFound)
			return
		}
	default:
		screenFlowError(w, interviews.ErrNotFound)
		return
	}
	ctx := records.BeginUnit(r.Context())
	var body any
	err := s.withinTx(ctx, p, pgx.TxOptions{}, func(sc *Store, p Principal) error {
		c := interviews.Caller{Tenant: p.Tenant, User: p.User, Catalog: p.Catalog, Now: now}
		tx := sc.tx
		rtx := sc.recordTx(p)
		var err error
		var result interviews.Run
		switch op {
		case "menu":
			body, err = screenMenu(ctx, sc, p)
			return err
		case "paused":
			body, err = pausedRunList(ctx, tx, c)
			return err
		case "lookup":
			rows, err := interviews.Lookup(ctx, rtx, tx, c, key, q.Get("field"), q.Get("q"))
			body = map[string]any{"records": rows}
			return err
		case "discard":
			return interviews.Discard(ctx, tx, c, key)
		case "get":
			result, err = interviews.Get(ctx, rtx, tx, c, key)
		case "start":
			result, err = interviews.Start(ctx, rtx, tx, c, key, start.RequestID, start.Inputs)
		case "next":
			result, err = interviews.Next(ctx, rtx, tx, c, key, *step.Revision, step.Answers)
		case "previous":
			result, err = interviews.Previous(ctx, rtx, tx, c, key, *step.Revision, step.Answers)
		case "pause":
			result, err = interviews.Pause(ctx, rtx, tx, c, key, *step.Revision, step.Answers, step.Reason)
		case "resume":
			result, err = interviews.Resume(ctx, rtx, tx, c, key, *step.Revision)
		}
		if isLimit(err) {
			return invalid("INVALID_INPUT", "The saved run would be too large.")
		}
		body = screenRunView(result)
		return err
	})
	if errors.Is(err, interviews.ErrCallouts) && (op == "start" || op == "next") {
		body, err = screenCalloutStep(s, p, w, r, op, key, start, step, now)
	}
	if err != nil {
		screenFlowError(w, err)
		return
	}
	writeJSON(w, status, body)
}
