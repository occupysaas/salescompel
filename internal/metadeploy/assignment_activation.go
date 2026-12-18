package metadeploy

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/assignment"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
)

// The outcomes of an assignment rule activation job (Plan 76).
const (
	AssignmentActivated   = "activated"
	AssignmentDeactivated = "deactivated"
	AssignmentRefused     = "refused"
	AssignmentNotFound    = "notFound"
	AssignmentFailed      = "failed"
)

// AssignmentActivation is the state of an assignment rule activation job.
// Report is set when the support check ran (activated or refused).
type AssignmentActivation struct {
	Done    bool             `json:"done"`
	Outcome string           `json:"outcome"`
	Report  AssignmentReport `json:"report"`
}

type assignmentActivationOptions struct {
	RuleID string `json:"ruleId"`
	Active bool   `json:"active"`
}

// SubmitAssignmentActivation queues Setup's Activate (active) or Deactivate
// of a Lead assignment rule for the metadata worker, which holds the owner
// role. q is the caller's tenant-scoped records transaction; the
// notification becomes visible on the same commit as the job.
func SubmitAssignmentActivation(ctx context.Context, q Querier, tenant, user, ruleID string, active bool) (string, error) {
	id, err := recordid.New("0Af")
	if err != nil {
		return "", err
	}
	_, err = q.Exec(ctx, `WITH inserted AS (INSERT INTO sc_setup.metadata_jobs(id,tenant_id,kind,created_by,status,options,zip) VALUES($1,$2,'assignment-activation',$3,'Pending',$4,NULL) RETURNING id) SELECT pg_notify('sc_metadata_jobs','') FROM inserted`,
		id, tenant, user, assignmentActivationOptions{RuleID: ruleID, Active: active})
	if err != nil {
		return "", err
	}
	return id, nil
}

// AssignmentActivationResult reads an assignment rule activation job. Done is
// false while it is Pending or InProgress. Other kinds of job are ErrNotFound.
func AssignmentActivationResult(ctx context.Context, q Querier, tenant, id string) (AssignmentActivation, error) {
	var r AssignmentActivation
	var status string
	var data []byte
	err := q.QueryRow(ctx, `SELECT status,result FROM sc_setup.metadata_jobs WHERE tenant_id=$1 AND id=$2 AND kind='assignment-activation'`, tenant, id).Scan(&status, &data)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, err
	}
	if status == "Pending" || status == "InProgress" {
		return AssignmentActivation{}, nil
	}
	if len(data) > 0 {
		if err = json.Unmarshal(data, &r); err != nil {
			return r, err
		}
	}
	r.Done = true
	if r.Outcome == "" {
		// An interrupted job carries only an error message.
		r.Outcome = AssignmentFailed
	}
	return r, nil
}

// runAssignmentActivation runs a claimed assignment rule activation job in
// the owner transaction. A rule is turned on only when the support check
// passes in that transaction (D76-05); a refused activation writes nothing.
// A rule of another object than Lead is not found: only Lead rules run.
func (e *Engine) runAssignmentActivation(ctx context.Context, j job) error {
	var opts assignmentActivationOptions
	r := AssignmentActivation{Done: true}
	err := json.Unmarshal(j.options, &opts)
	if err == nil {
		err = metadata.OwnerTx(ctx, e.Pool, j.tenant, func(tx pgx.Tx) error {
			rule, found, err := assignment.Get(ctx, tx, opts.RuleID)
			if err != nil {
				return err
			}
			if !found || !strings.EqualFold(rule.Object, assignmentObject) {
				return assignment.ErrNoSuchRule
			}
			if opts.Active {
				snap, err := metadata.LoadSnapshot(ctx, tx, j.tenant)
				if err != nil {
					return err
				}
				report, err := checkAssignment(ctx, tx, &snap, rule, true)
				if err != nil {
					return err
				}
				r.Report = report
				if !report.Runs {
					r.Outcome = AssignmentRefused
					return nil
				}
				if err := assignment.SetActive(ctx, tx, rule.ID, true); err != nil {
					return err
				}
				r.Outcome = AssignmentActivated
			} else {
				if err := assignment.SetActive(ctx, tx, rule.ID, false); err != nil {
					return err
				}
				r.Outcome = AssignmentDeactivated
			}
			return metadata.BumpRevisionTx(ctx, tx, j.tenant)
		})
	}
	switch {
	case err == nil:
	case errors.Is(err, assignment.ErrNoSuchRule):
		r = AssignmentActivation{Done: true, Outcome: AssignmentNotFound}
	default:
		log.Printf("metadata worker: assignment rule activation job %s: %v", j.id, err)
		r = AssignmentActivation{Done: true, Outcome: AssignmentFailed}
	}
	return e.finishAssignmentActivation(ctx, j, r)
}

func (e *Engine) finishAssignmentActivation(ctx context.Context, j job, r AssignmentActivation) error {
	status := "Succeeded"
	if r.Outcome == AssignmentFailed {
		status = "Failed"
	}
	return e.scoped(ctx, j.tenant, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE sc_setup.metadata_jobs SET status=$3,result=$4,completed_at=$5,state_detail=NULL,zip=NULL WHERE tenant_id=$1 AND id=$2`, j.tenant, j.id, status, r, e.now())
		return err
	})
}
