package platform

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow"
	"salescompel/internal/metadeploy"
)

// flowReason is one thing the runtime can't run, as the Setup page shows it.
type flowReason struct {
	Element string `json:"element"`
	Name    string `json:"name"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// flowReport is the outcome of the support check; Reasons is never null.
type flowReport struct {
	Supported bool         `json:"supported"`
	Reasons   []flowReason `json:"reasons"`
}

type flowSummary struct {
	APIName       string `json:"apiName"`
	Label         string `json:"label"`
	Description   string `json:"description"`
	ActiveVersion *int   `json:"activeVersion"`
	LatestVersion int    `json:"latestVersion"`
	ProcessType   string `json:"processType"`
	TriggerType   string `json:"triggerType"`
}

type flowVersionView struct {
	Number         int        `json:"number"`
	Status         string     `json:"status"`
	DeclaredStatus string     `json:"declaredStatus"`
	Label          string     `json:"label"`
	ProcessType    string     `json:"processType"`
	TriggerType    string     `json:"triggerType"`
	DeployedBy     string     `json:"deployedBy"`
	DeployedAt     time.Time  `json:"deployedAt"`
	Report         flowReport `json:"report"`
}

type flowDetail struct {
	flowSummary
	Versions []flowVersionView `json:"versions"`
}

// flowRefusal is the 409 body of an activation the support check refused.
type flowRefusal struct {
	ErrorCode string     `json:"errorCode"`
	Message   string     `json:"message"`
	Report    flowReport `json:"report"`
}

func viewFlowReport(r flow.Report) flowReport {
	out := flowReport{Supported: r.Supported, Reasons: make([]flowReason, 0, len(r.Reasons))}
	for _, x := range r.Reasons {
		out.Reasons = append(out.Reasons, flowReason{x.Element, x.Name, x.Code, x.Message})
	}
	return out
}

func viewFlowSummary(d flow.Definition) flowSummary {
	return flowSummary{APIName: d.APIName, Label: d.Label, Description: d.Description, ActiveVersion: d.ActiveVersion, LatestVersion: d.Latest,
		ProcessType: d.ProcessType, TriggerType: d.TriggerType}
}

func viewFlowDetail(d flow.Definition, vs []flow.Version) flowDetail {
	out := flowDetail{flowSummary: viewFlowSummary(d), Versions: make([]flowVersionView, 0, len(vs))}
	for _, v := range vs {
		status := "Inactive"
		if d.ActiveVersion != nil && *d.ActiveVersion == v.Number {
			status = "Active"
		}
		out.Versions = append(out.Versions, flowVersionView{Number: v.Number, Status: status, DeclaredStatus: v.DeclaredStatus,
			Label: v.Label, ProcessType: v.ProcessType, TriggerType: v.TriggerType, DeployedBy: v.DeployedBy,
			DeployedAt: v.DeployedAt.UTC(), Report: viewFlowReport(flow.Check(v.Content))})
	}
	return out
}

// flowVersionNumber reads a version number from the path: decimal digits
// without a leading zero, 1 to 2147483647.
func flowVersionNumber(s string) (int, bool) {
	if s == "" || s[0] == '0' || len(s) > 10 {
		return 0, false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	n, e := strconv.ParseInt(s, 10, 64)
	if e != nil || n < 1 || n > math.MaxInt32 {
		return 0, false
	}
	return int(n), true
}

// readFlowDetail reads one flow in tx; a missing flow is a 404.
func readFlowDetail(ctx context.Context, tx pgx.Tx, apiName string) (flowDetail, error) {
	d, vs, found, e := flow.Get(ctx, tx, apiName)
	if e != nil {
		return flowDetail{}, e
	}
	if !found {
		return flowDetail{}, problem(404, "NOT_FOUND", "Flow not found")
	}
	return viewFlowDetail(d, vs), nil
}

// serveFlows is candidate/flows, the Setup page's flows API. It needs Modify
// All Data. Writes go only through flow.Activate and flow.Deactivate, which
// the metadata worker runs (writeFlow).
func serveFlows(s *Store, p Principal, w http.ResponseWriter, r *http.Request, rest []string) {
	if !p.Perms.System().ModifyAllData {
		writeError(w, problem(403, "INSUFFICIENT_ACCESS", "Modify All Data is required"))
		return
	}
	notFound := problem(404, "NOT_FOUND", "The requested resource does not exist")
	if len(rest) >= 2 && rest[1] == "scheduled" && len(rest) <= 3 && rest[0] != "" {
		serveFlowScheduled(s, p, w, r, rest)
		return
	}
	var action, apiName string
	n := 0
	switch {
	case len(rest) == 0:
		action = "list"
	case len(rest) == 1:
		action, apiName = "get", rest[0]
	case len(rest) == 2 && rest[1] == "deactivate":
		action, apiName = "deactivate", rest[0]
	case len(rest) == 4 && rest[1] == "versions" && rest[3] == "activate":
		action, apiName = "activate", rest[0]
	default:
		writeError(w, notFound)
		return
	}
	if apiName == "" && action != "list" {
		writeError(w, notFound)
		return
	}
	verb := "GET"
	if action == "activate" || action == "deactivate" {
		verb = "POST"
	}
	if !method(w, r, verb) {
		return
	}
	if action == "activate" {
		var ok bool
		if n, ok = flowVersionNumber(rest[2]); !ok {
			writeError(w, problem(404, "NOT_FOUND", "Flow version not found"))
			return
		}
	}
	ctx := r.Context()
	var out any
	status := 200
	var err error
	switch action {
	case "list", "get":
		err = s.withinTx(ctx, p, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(sc *Store, p Principal) error {
			if action == "get" {
				d, e := readFlowDetail(ctx, sc.tx, apiName)
				out = d
				return e
			}
			defs, e := flow.List(ctx, sc.tx)
			if e != nil {
				return e
			}
			list := make([]flowSummary, 0, len(defs))
			for _, d := range defs {
				list = append(list, viewFlowSummary(d))
			}
			out = list
			return nil
		})
	default:
		out, status, err = writeFlow(ctx, s, p, apiName, n)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, status, out)
}

// readOnlyFlowTx runs fn in a read-only request transaction.
func readOnlyFlowTx(ctx context.Context, s *Store, p Principal, fn func(tx pgx.Tx) error) error {
	return s.withinTx(ctx, p, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(sc *Store, p Principal) error {
		return fn(sc.tx)
	})
}

// writeFlow activates version n of a flow, or deactivates it when n is 0.
// The runtime login can't take the owner role, so it checks the request
// read-only, queues a flow activation job for the metadata worker and waits
// for it as validation rule writes do (deployRuleChange).
func writeFlow(ctx context.Context, s *Store, p Principal, apiName string, n int) (any, int, error) {
	err := readOnlyFlowTx(ctx, s, p, func(tx pgx.Tx) error {
		d, e := readFlowDetail(ctx, tx, apiName)
		if e != nil || n == 0 {
			return e
		}
		for _, v := range d.Versions {
			if v.Number == n {
				return nil
			}
		}
		return problem(404, "NOT_FOUND", "Flow version not found")
	})
	if err != nil {
		return nil, 0, err
	}
	res, err := runFlowJob(ctx, s, p, apiName, n)
	if err != nil {
		return nil, 0, err
	}
	switch res.Outcome {
	case metadeploy.FlowActivated, metadeploy.FlowDeactivated:
	case metadeploy.FlowRefused:
		return flowRefusal{"FLOW_NOT_SUPPORTED", "This flow version can't be activated", viewFlowReport(res.Report)}, 409, nil
	case metadeploy.FlowNotFound:
		return nil, 0, problem(404, "NOT_FOUND", "Flow not found")
	case metadeploy.FlowVersionNotFound:
		return nil, 0, problem(404, "NOT_FOUND", "Flow version not found")
	default:
		return nil, 0, errors.New("flow activation failed")
	}
	var out flowDetail
	err = readOnlyFlowTx(ctx, s, p, func(tx pgx.Tx) (e error) {
		out, e = readFlowDetail(ctx, tx, apiName)
		return e
	})
	return out, 200, err
}

// runFlowJob queues the job and waits until the worker finishes it, at most
// ruleDeployWait.
func runFlowJob(ctx context.Context, s *Store, p Principal, apiName string, n int) (metadeploy.FlowActivation, error) {
	ctx, cancel := context.WithTimeout(ctx, ruleDeployWait)
	defer cancel()
	var id string
	err := inMetadataTx(ctx, s, p, func(q metadeploy.Querier) (e error) {
		id, e = metadeploy.SubmitFlowActivation(ctx, q, p.Tenant, p.User, apiName, n)
		return e
	})
	if err != nil {
		return metadeploy.FlowActivation{}, dbError(err)
	}
	for {
		var res metadeploy.FlowActivation
		err = inMetadataTx(ctx, s, p, func(q metadeploy.Querier) (e error) {
			res, e = metadeploy.FlowActivationResult(ctx, q, p.Tenant, id)
			return e
		})
		if err != nil && ctx.Err() == nil {
			return res, dbError(err)
		}
		if err == nil && res.Done {
			return res, nil
		}
		select {
		case <-ctx.Done():
			return res, problem(503, "SERVER_UNAVAILABLE", "The change was queued but hasn't been applied yet. Check that the metadata worker is running, then reload the page.")
		case <-time.After(ruleDeployPoll):
		}
	}
}
