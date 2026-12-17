package platform

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"salescompel/internal/mail"
)

// mailer is the configured sender; nil means sending is off.
func (o Options) mailer() mail.Sender {
	if o.Mailer == nil {
		return mail.Disabled{}
	}
	return o.Mailer
}

// serveActions dispatches the standard and custom action groups.
func serveActions(s *Store, ctx context.Context, p Principal, o Options, w http.ResponseWriter, r *http.Request, parts []string) {
	switch {
	case len(parts) == 1:
		if method(w, r, "GET") {
			writeJSON(w, 200, map[string]string{"standard": apiBase + "actions/standard", "custom": apiBase + "actions/custom"})
		}
	case len(parts) == 2 && parts[1] == "custom":
		if method(w, r, "GET") {
			writeJSON(w, 200, map[string]string{"flow": apiBase + "actions/custom/flow"})
		}
	case len(parts) == 3 && parts[1] == "custom" && parts[2] == "flow":
		serveFlowActionList(s, ctx, p, w, r)
	case len(parts) == 4 && parts[1] == "custom" && parts[2] == "flow":
		serveFlowAction(s, ctx, p, o, w, r, parts[3])
	case len(parts) == 2 && parts[1] == "standard":
		if method(w, r, "GET") {
			writeJSON(w, 200, map[string]any{"actions": []any{map[string]any{
				"label": "Send Email", "name": "emailSimple", "type": "EMAILSIMPLE", "url": apiBase + "actions/standard/emailSimple"}}})
		}
	case len(parts) == 3 && parts[1] == "standard" && parts[2] == "emailSimple":
		if !method(w, r, "GET", "POST") {
			return
		}
		if r.Method == "GET" {
			writeJSON(w, 200, emailSimpleDescribe())
			return
		}
		inputs, ok := actionInputs(r)
		if !ok {
			writeError(w, invalid("BAD_REQUEST", "Invalid Request Body"))
			return
		}
		results, status := make([]map[string]any, 0, len(inputs)), 200
		for _, raw := range inputs {
			in, failure := parseEmailInput(raw)
			switch {
			case failure != nil:
			case ctx.Err() != nil:
				// The request bound is spent or the client left: fail the
				// rest without a transaction or a reservation.
				failure = errEmailNotSent
			default:
				failure = s.SendEmail(ctx, p, o.mailer(), in, o.now())
			}
			if failure != nil {
				status = 400
			}
			results = append(results, actionResult(failure))
		}
		writeJSON(w, status, results)
	default:
		writeError(w, problem(404, "NOT_FOUND", "The requested resource does not exist"))
	}
}

// actionInputs reads the body's inputs array; false when the body isn't
// JSON with an inputs array of objects.
func actionInputs(r *http.Request) ([]map[string]json.RawMessage, bool) {
	data, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, false
	}
	var envelope map[string]json.RawMessage
	if json.Unmarshal(data, &envelope) != nil || envelope["inputs"] == nil {
		return nil, false
	}
	var inputs []map[string]json.RawMessage
	if json.Unmarshal(envelope["inputs"], &inputs) != nil || inputs == nil {
		return nil, false
	}
	for _, in := range inputs {
		if in == nil {
			return nil, false
		}
	}
	return inputs, true
}

// actionResult is one input's result entry (D52-02).
func actionResult(failure *actionError) map[string]any {
	out := map[string]any{"actionName": "emailSimple", "errors": nil, "expectedError": false, "invocationId": nil, "isSuccess": failure == nil,
		"outcome": nil, "outputValues": nil, "sortOrder": -1, "version": 1}
	if failure != nil {
		out["errors"] = []any{map[string]any{"statusCode": failure.StatusCode, "message": failure.Message, "fields": []string{}}}
	}
	return out
}

// emailSimpleDescribe is the action's describe (D52-01) with SalesCompel's
// own descriptions.
func emailSimpleDescribe() map[string]any {
	inputs := make([]map[string]any, 0, len(emailParams))
	for _, param := range emailParams {
		inputs = append(inputs, map[string]any{"name": param.name, "label": param.label, "description": param.description, "type": param.typ,
			"maxOccurs": param.maxOccurs, "required": false, "byteLength": 0, "picklistValues": nil, "sobjectType": nil})
	}
	return map[string]any{"name": "emailSimple", "label": "Send Email", "type": "EMAILSIMPLE", "category": "Email", "standard": true,
		"description": "Sends an email and can log it as an activity.", "targetEntityName": nil, "inputs": inputs, "outputs": []any{}}
}
