package metadeploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
)

// The outcomes of a flow activation job.
const (
	FlowActivated       = "activated"
	FlowDeactivated     = "deactivated"
	FlowRefused         = "refused"
	FlowNotFound        = "notFound"
	FlowVersionNotFound = "versionNotFound"
	FlowFailed          = "failed"
)

// FlowActivation is the state of a flow activation job. Report is set when
// the support check ran (activated or refused).
type FlowActivation struct {
	Done    bool        `json:"done"`
	Outcome string      `json:"outcome"`
	Report  flow.Report `json:"report"`
}

type flowActivationOptions struct {
	APIName string `json:"apiName"`
	Version int    `json:"version"`
}

// SubmitFlowActivation queues the app's Activate (version > 0) or Deactivate
// (version 0) for the metadata worker, which holds the owner role. A negative
// version is refused and queues nothing. q is the caller's tenant-scoped
// records transaction; the notification becomes visible on the same commit
// as the job.
func SubmitFlowActivation(ctx context.Context, q Querier, tenant, user, apiName string, version int) (string, error) {
	if version < 0 {
		return "", fmt.Errorf("flow activation: version %d: %w", version, flow.ErrNoSuchVersion)
	}
	id, err := recordid.New("0Af")
	if err != nil {
		return "", err
	}
	_, err = q.Exec(ctx, `WITH inserted AS (INSERT INTO sc_setup.metadata_jobs(id,tenant_id,kind,created_by,status,options,zip) VALUES($1,$2,'flow-activation',$3,'Pending',$4,NULL) RETURNING id) SELECT pg_notify('sc_metadata_jobs','') FROM inserted`,
		id, tenant, user, flowActivationOptions{APIName: apiName, Version: version})
	if err != nil {
		return "", err
	}
	return id, nil
}

// FlowActivationResult reads a flow activation job. Done is false while it
// is Pending or InProgress. Other kinds of job are ErrNotFound.
func FlowActivationResult(ctx context.Context, q Querier, tenant, id string) (FlowActivation, error) {
	var r FlowActivation
	var status string
	var data []byte
	err := q.QueryRow(ctx, `SELECT status,result FROM sc_setup.metadata_jobs WHERE tenant_id=$1 AND id=$2 AND kind='flow-activation'`, tenant, id).Scan(&status, &data)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, err
	}
	if status == "Pending" || status == "InProgress" {
		return FlowActivation{}, nil
	}
	if len(data) > 0 {
		if err = json.Unmarshal(data, &r); err != nil {
			return r, err
		}
	}
	r.Done = true
	if r.Outcome == "" {
		// An interrupted job carries only an error message.
		r.Outcome = FlowFailed
	}
	return r, nil
}

// runFlowActivation runs a claimed flow activation job in the owner
// transaction. flow.Activate and flow.Deactivate are the only writers.
func (e *Engine) runFlowActivation(ctx context.Context, j job) error {
	var opts flowActivationOptions
	r := FlowActivation{Done: true}
	err := json.Unmarshal(j.options, &opts)
	if err == nil && opts.Version < 0 {
		err = flow.ErrNoSuchVersion
	}
	if err == nil {
		err = metadata.OwnerTx(ctx, e.Pool, j.tenant, func(tx pgx.Tx) error {
			if opts.Version > 0 {
				report, err := flow.Activate(ctx, tx, opts.APIName, opts.Version)
				if err != nil {
					return err
				}
				r.Report = report
				if !report.Supported {
					r.Outcome = FlowRefused
					return nil
				}
				r.Outcome = FlowActivated
			} else {
				if err := flow.Deactivate(ctx, tx, opts.APIName); err != nil {
					return err
				}
				r.Outcome = FlowDeactivated
			}
			return metadata.BumpRevisionTx(ctx, tx, j.tenant)
		})
	}
	switch {
	case err == nil:
	case errors.Is(err, flow.ErrNoSuchVersion):
		r = FlowActivation{Done: true, Outcome: FlowVersionNotFound}
	case errors.Is(err, flow.ErrNoSuchFlow):
		r = FlowActivation{Done: true, Outcome: FlowNotFound}
	default:
		log.Printf("metadata worker: flow activation job %s: %v", j.id, err)
		r = FlowActivation{Done: true, Outcome: FlowFailed}
	}
	return e.finishFlowActivation(ctx, j, r)
}

func (e *Engine) finishFlowActivation(ctx context.Context, j job, r FlowActivation) error {
	status := "Succeeded"
	if r.Outcome == FlowFailed {
		status = "Failed"
	}
	return e.scoped(ctx, j.tenant, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE sc_setup.metadata_jobs SET status=$3,result=$4,completed_at=$5,state_detail=NULL,zip=NULL WHERE tenant_id=$1 AND id=$2`, j.tenant, j.id, status, r, e.now())
		return err
	})
}
