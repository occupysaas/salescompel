package metadeploy

import (
	"context"
	"encoding/json"
	"errors"
	"log"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
	"salescompel/internal/workflow"
)

// The outcomes of a workflow rule activation job (Plan 73).
const (
	WorkflowActivated   = "activated"
	WorkflowDeactivated = "deactivated"
	WorkflowRefused     = "refused"
	WorkflowNotFound    = "notFound"
	WorkflowFailed      = "failed"
)

// WorkflowActivation is the state of a workflow rule activation job.
// Report is set when the support check ran (activated or refused).
type WorkflowActivation struct {
	Done    bool           `json:"done"`
	Outcome string         `json:"outcome"`
	Report  WorkflowReport `json:"report"`
}

type workflowActivationOptions struct {
	RuleID string `json:"ruleId"`
	Active bool   `json:"active"`
}

// SubmitWorkflowActivation queues Setup's Activate (active) or Deactivate
// of a workflow rule for the metadata worker, which holds the owner
// role. q is the caller's tenant-scoped records transaction; the
// notification becomes visible on the same commit as the job.
func SubmitWorkflowActivation(ctx context.Context, q Querier, tenant, user, ruleID string, active bool) (string, error) {
	id, err := recordid.New("0Af")
	if err != nil {
		return "", err
	}
	_, err = q.Exec(ctx, `WITH inserted AS (INSERT INTO sc_setup.metadata_jobs(id,tenant_id,kind,created_by,status,options,zip) VALUES($1,$2,'workflow-activation',$3,'Pending',$4,NULL) RETURNING id) SELECT pg_notify('sc_metadata_jobs','') FROM inserted`,
		id, tenant, user, workflowActivationOptions{RuleID: ruleID, Active: active})
	if err != nil {
		return "", err
	}
	return id, nil
}

// WorkflowActivationResult reads a workflow rule activation job. Done is
// false while it is Pending or InProgress. Other kinds of job are ErrNotFound.
func WorkflowActivationResult(ctx context.Context, q Querier, tenant, id string) (WorkflowActivation, error) {
	var r WorkflowActivation
	var status string
	var data []byte
	err := q.QueryRow(ctx, `SELECT status,result FROM sc_setup.metadata_jobs WHERE tenant_id=$1 AND id=$2 AND kind='workflow-activation'`, tenant, id).Scan(&status, &data)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, err
	}
	if status == "Pending" || status == "InProgress" {
		return WorkflowActivation{}, nil
	}
	if len(data) > 0 {
		if err = json.Unmarshal(data, &r); err != nil {
			return r, err
		}
	}
	r.Done = true
	if r.Outcome == "" {
		// An interrupted job carries only an error message.
		r.Outcome = WorkflowFailed
	}
	return r, nil
}

// runWorkflowActivation runs a claimed workflow rule activation job in
// the owner transaction. A rule is turned on only when the support check
// passes in that transaction; a refused activation writes nothing.
func (e *Engine) runWorkflowActivation(ctx context.Context, j job) error {
	var opts workflowActivationOptions
	r := WorkflowActivation{Done: true}
	err := json.Unmarshal(j.options, &opts)
	if err == nil {
		err = metadata.OwnerTx(ctx, e.Pool, j.tenant, func(tx pgx.Tx) error {
			var obj string
			var wasActive bool
			err := tx.QueryRow(ctx, "select sobject_type,active from sc_setup.workflow_rules where tenant_id=$1 and id=$2", j.tenant, opts.RuleID).Scan(&obj, &wasActive)
			if err != nil {
				return err
			}
			if opts.Active {
				snap, err := metadata.LoadSnapshot(ctx, tx, j.tenant)
				if err != nil {
					return err
				}
				set, err := workflow.Load(ctx, tx, obj)
				if err != nil {
					return err
				}
				var report WorkflowReport
				found := false
				for _, rule := range set.Rules {
					if rule.ID == opts.RuleID {
						found = true
						report = CheckWorkflowRule(&snap, set, rule)
						break
					}
				}
				if !found {
					return pgx.ErrNoRows
				}
				r.Report = report
				if !report.Runs {
					r.Outcome = WorkflowRefused
					return nil
				}
				r.Outcome = WorkflowActivated
			} else {
				r.Outcome = WorkflowDeactivated
			}
			if wasActive == opts.Active {
				return nil
			}
			if err := workflow.SetActive(ctx, tx, opts.RuleID, opts.Active); err != nil {
				return err
			}
			return refreshWorkflow(ctx, tx, j.tenant, j.user, obj)
		})
	}
	switch {
	case err == nil:
	case errors.Is(err, pgx.ErrNoRows):
		r = WorkflowActivation{Done: true, Outcome: WorkflowNotFound}
	default:
		log.Printf("metadata worker: workflow rule activation job %s: %v", j.id, err)
		r = WorkflowActivation{Done: true, Outcome: WorkflowFailed}
	}
	return e.finishWorkflowActivation(ctx, j, r)
}

func (e *Engine) finishWorkflowActivation(ctx context.Context, j job, r WorkflowActivation) error {
	status := "Succeeded"
	if r.Outcome == WorkflowFailed {
		status = "Failed"
	}
	return e.scoped(ctx, j.tenant, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE sc_setup.metadata_jobs SET status=$3,result=$4,completed_at=$5,state_detail=NULL,zip=NULL WHERE tenant_id=$1 AND id=$2`, j.tenant, j.id, status, r, e.now())
		return err
	})
}
