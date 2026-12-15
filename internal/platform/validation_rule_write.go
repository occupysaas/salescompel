package platform

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadeploy"
	"salescompel/internal/validation"
)

// ruleDeployWait bounds how long a Setup write waits for the metadata worker.
var ruleDeployWait = 30 * time.Second

// ruleDeployPoll is how often the write checks its deploy job.
const ruleDeployPoll = 100 * time.Millisecond

// writeValidationRule creates, changes or deletes a rule for the Validation
// Rules Setup page (#136). It checks the change read-only as the runtime
// login, then queues it as a Metadata API deploy and waits for the metadata
// worker, the only process that holds the owner role.
func writeValidationRule(ctx context.Context, s *Store, p Principal, r *http.Request, name string) (out any, status int, err error) {
	status = 200
	var zip []byte
	var full string
	err = s.withinTx(ctx, p, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(sc *Store, p Principal) error {
		var fields ruleFields
		if name != "" {
			old, e := validation.Get(ctx, sc.tx, p.Tenant, name)
			if e != nil {
				return e
			}
			name = old.FullName()
			if r.Method == "DELETE" {
				zip, e = metadeploy.RuleChangeZip(nil, name)
				return e
			}
			fields = viewRule(p.Catalog, old).ruleFields
		}
		if e := readRuleBody(r, &fields); e != nil {
			return e
		}
		row := validation.Rule{Object: fields.Object, Name: fields.Name, Active: fields.Active, Description: fields.Description, Formula: fields.Formula, Message: fields.Message, DisplayField: fields.DisplayField}
		if e := validation.Validate(p.Catalog, &row); e != nil {
			var api *APIError
			if errors.As(e, &api) {
				return e
			}
			return invalid("INVALID_FIELD", e.Error())
		}
		_, ps := validation.Check(p.Catalog, row)
		for _, pr := range ps {
			if !validation.DeferredFeature(pr.Code) {
				out = map[string]any{"message": pr.Message, "problems": ruleDiagnostics(ps)}
				status = 400
				return nil
			}
		}
		full = row.FullName()
		remove := ""
		if !strings.EqualFold(name, full) {
			_, e := validation.Get(ctx, sc.tx, p.Tenant, full)
			if e == nil {
				return invalid("DUPLICATE_VALUE", "A validation rule with this name already exists")
			}
			if !errors.Is(e, pgx.ErrNoRows) {
				return e
			}
			remove = name
		}
		var e error
		zip, e = metadeploy.RuleChangeZip(&row, remove)
		return e
	})
	if err != nil || status == 400 {
		return out, status, err
	}
	if err = deployRuleChange(ctx, s, p, zip); err != nil {
		return nil, 0, err
	}
	if r.Method == "DELETE" {
		return nil, 204, nil
	}
	if name == "" {
		status = 201
	}
	err = s.withinTx(ctx, p, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(sc *Store, p Principal) error {
		row, e := validation.Get(ctx, sc.tx, p.Tenant, full)
		if e != nil {
			return e
		}
		out = viewRule(p.Catalog, row)
		return nil
	})
	return out, status, err
}

// deployRuleChange queues zip and waits until the worker finishes it. A
// failed deploy becomes a 400 carrying the first component problem.
func deployRuleChange(ctx context.Context, s *Store, p Principal, zip []byte) error {
	ctx, cancel := context.WithTimeout(ctx, ruleDeployWait)
	defer cancel()
	var id string
	err := inMetadataTx(ctx, s, p, func(q metadeploy.Querier) (e error) {
		id, e = metadeploy.StartDeploy(ctx, q, p.Tenant, p.User, zip, mdapi.DeployOptions{RollbackOnError: true})
		return e
	})
	if err != nil {
		return dbError(err)
	}
	for {
		var res mdapi.DeployResult
		err = inMetadataTx(ctx, s, p, func(q metadeploy.Querier) (e error) {
			res, e = metadeploy.DeployStatus(ctx, q, p.Tenant, id, true)
			return e
		})
		if err != nil && ctx.Err() == nil {
			return dbError(err)
		}
		if err == nil && res.Done {
			if res.Success {
				return nil
			}
			msg := strings.TrimSpace(res.ErrorMessage)
			if res.Details != nil && len(res.Details.ComponentFailures) > 0 {
				msg = res.Details.ComponentFailures[0].Problem
			}
			return invalid("INVALID_FIELD", msg)
		}
		select {
		case <-ctx.Done():
			return problem(503, "SERVER_UNAVAILABLE", "The change was queued but hasn't been applied yet. Check that the metadata worker is running, then reload the page.")
		case <-time.After(ruleDeployPoll):
		}
	}
}
