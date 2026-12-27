package platform

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"salescompel/internal/callout"
	"salescompel/internal/flow"
	"salescompel/internal/flow/run"
	"salescompel/internal/flow/value"
	"salescompel/internal/records"
)

func serveFlowActionList(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request) {
	if !method(w, r, "GET") {
		return
	}
	var actions []map[string]string
	err := s.within(ctx, p, func(s *Store, _ Principal) error {
		defs, err := flow.ListActive(ctx, s.tx)
		if err != nil {
			return err
		}
		actions = make([]map[string]string, 0, len(defs))
		for _, d := range defs {
			actions = append(actions, map[string]string{"label": d.Label, "name": d.APIName, "type": "FLOW", "url": apiBase + "actions/custom/flow/" + d.APIName})
		}
		return nil
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"actions": actions})
}

func serveFlowAction(s *Store, ctx context.Context, p Principal, o Options, w http.ResponseWriter, r *http.Request, name string) {
	if !method(w, r, "GET", "POST") {
		return
	}
	var inputs []map[string]json.RawMessage
	if r.Method == "POST" {
		var ok bool
		if inputs, ok = actionInputs(r); !ok {
			writeError(w, invalid("BAD_REQUEST", "Invalid Request Body"))
			return
		}
		ctx = records.BeginUnit(ctx)
	}
	now := o.now()
	status := 200
	var body any
	var callouts *calloutFlow
	err := s.within(ctx, p, func(s *Store, p Principal) error {
		version, found, err := flow.Active(ctx, s.tx, name)
		if err != nil {
			return err
		}
		if !found || version.ProcessType != "AutoLaunchedFlow" || version.TriggerType != "" {
			msg := "Action name not found: " + name
			if r.Method == "GET" {
				return invalid("MISSING_RECORD", msg)
			}
			body = []any{flowResult(name, run.Result{Errors: []run.Error{{StatusCode: "MISSING_RECORD", Message: msg}}})}
			status = 400
			return nil
		}
		if r.Method == "POST" && len(inputs) == 0 {
			body = []any{}
			return nil
		}
		origin := run.Origin{DefinitionID: version.DefinitionID, VersionID: version.ID, FlowName: name, Version: version.Number, Source: "api"}
		graph, report := flow.Compile(p.Catalog, version.Content)
		if !report.Supported {
			var reasons []string
			for _, reason := range report.Reasons {
				reasons = append(reasons, reason.Message)
			}
			msg := "The flow can't run: " + strings.Join(reasons, "; ")
			if r.Method == "GET" {
				return invalid("UNKNOWN_EXCEPTION", msg)
			}
			cause := run.Error{StatusCode: "UNKNOWN_EXCEPTION", Message: msg}
			tooMany := len(inputs) > run.MaxRequests
			if tooMany {
				cause = run.TooManyRequests
			}
			failure := flowResult(name, run.Result{Outputs: map[string]any{"Flow__InterviewStatus": "Error"}, Errors: []run.Error{cause}})
			failed := make([]map[string]any, len(inputs))
			tx := s.recordTx(p)
			for i := range failed {
				if !tooMany {
					tx.AddFlowFailure(origin.Failure(i, "", cause, now))
				}
				failed[i] = failure
			}
			status, body = 400, failed
			return nil
		}
		if r.Method == "GET" {
			body = describeFlowAction(name, version, graph)
			return nil
		}
		if graph.Callouts {
			// Its interviews run after this transaction ends, each in a
			// segment driver of its own (flow_callout_driver.go).
			callouts = newCalloutFlow(name, version, graph, origin)
			return nil
		}
		results, err := run.Run(ctx, s.recordTx(p), graph, origin, inputs, now)
		if err != nil {
			return err
		}
		status, body = flowResults(name, results)
		return nil
	})
	if err == nil && callouts != nil {
		cctx, stop := calloutContext(ctx, w)
		var results []run.Result
		results, err = s.runCalloutFlow(cctx, p, callouts, inputs, callout.NewBudget(), now)
		stop()
		if err == nil {
			status, body = flowResults(name, results)
		}
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, status, body)
}

// flowResults is the response to a call's results: 400 when every
// interview failed, else 200.
func flowResults(name string, results []run.Result) (int, []map[string]any) {
	status := 200
	rows := make([]map[string]any, len(results))
	if len(rows) > 0 {
		status = 400
	}
	for i, res := range results {
		rows[i] = flowResult(name, res)
		if res.OK {
			status = 200
		}
	}
	return status, rows
}

func flowResult(name string, result run.Result) map[string]any {
	var errors []map[string]any
	for _, err := range result.Errors {
		errors = append(errors, map[string]any{"fields": []string{}, "statusCode": err.StatusCode, "message": err.Message})
	}
	return map[string]any{
		"actionName": name, "errors": errors, "expectedError": false, "invocationId": nil,
		"isSuccess": result.OK, "outcome": nil, "outputValues": result.Outputs, "sortOrder": -1, "version": 1,
	}
}

func describeFlowAction(name string, v flow.Version, g *flow.Graph) map[string]any {
	inputs := make([]map[string]any, 0, len(g.Inputs))
	for _, n := range g.Inputs {
		inputs = append(inputs, flowParameter(n, g.Resources[n].Type, true))
	}
	outputs := make([]map[string]any, 0, len(g.Outputs)+2)
	for _, n := range g.Outputs {
		outputs = append(outputs, flowParameter(n, g.Resources[n].Type, false))
	}
	status := flowParameter("Flow__InterviewStatus", value.Type{Kind: value.KPicklist}, false)
	status["type"] = "PICKLIST"
	status["label"], status["description"] = "Flow Interview Status", "The current status of the flow interview."
	var choices []map[string]any
	for _, s := range []string{"Created", "Started", "Finished", "Error", "Waiting", "NeedsCommit", "Paused"} {
		choices = append(choices, map[string]any{"active": true, "defaultValue": false, "label": s, "value": s, "validFor": nil})
	}
	status["picklistValues"] = choices
	guid := flowParameter("Flow__InterviewGuid", value.Type{Kind: value.KString}, false)
	guid["label"], guid["description"] = "Flow Interview GUID", "GUID of the flow interview."
	var description any
	if v.Description != "" {
		description = v.Description
	}
	return map[string]any{
		"actionErrorDetail": nil, "allowsTransactionControl": false, "capabilityTypes": nil,
		"category": nil, "configurationEditor": nil, "description": description, "genericTypes": nil,
		"hasCallout": false, "iconId": nil, "iconName": nil, "invalidAction": false, "label": v.Label,
		"methodDescription": "Executes the action.", "methodLabel": "Execute.", "methodName": "Execute.",
		"name": name, "standard": false, "systemGeneratedOuput": false, "targetEntityName": nil,
		"type": "FLOW", "inputs": inputs, "outputs": append(outputs, status, guid),
	}
}

var flowActionTypes = map[value.Kind]string{
	value.KString: "STRING", value.KPicklist: "STRING", value.KMultipicklist: "STRING",
	value.KNumber: "DOUBLE", value.KCurrency: "DOUBLE", value.KBoolean: "BOOLEAN",
	value.KDate: "DATE", value.KDateTime: "DATETIME", value.KRecord: "SOBJECT",
}

func flowParameter(name string, t value.Type, input bool) map[string]any {
	p := map[string]any{"name": name, "label": name, "apexClass": nil, "description": nil, "maxOccurs": 1, "picklistValues": nil, "type": flowActionTypes[t.Kind]}
	if t.Collection {
		p["maxOccurs"] = -1
	}
	var obj any
	if t.Object != "" {
		obj = t.Object
	}
	if input {
		p["bytelength"], p["configuration"], p["defaultValue"], p["placeholderText"] = 0, false, nil, nil
		p["required"], p["sObjectType"], p["setupReferenceType"], p["toolingType"] = false, obj, nil, nil
	} else {
		p["additionalAttributes"], p["sobjectType"] = nil, obj
	}
	return p
}
