package metadeploy

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/mdapi"
	"salescompel/internal/recordid"
	"time"
)

type Querier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

var ErrNotFound = errors.New("metadata job not found")

// q is the caller's tenant-scoped records transaction. The notification becomes
// visible on the same commit as the job.
func StartDeploy(ctx context.Context, q Querier, tenant, user string, zip []byte, opts mdapi.DeployOptions) (string, error) {
	return startDeploy(ctx, q, tenant, user, zip, opts, false)
}

// StartHeldDeploy queues a deploy whose new outbound messages start with their
// switch off, and that turns off those whose endpoint, fields or user to send as
// it changes, whichever engine runs it: import load's (D98-04).
func StartHeldDeploy(ctx context.Context, q Querier, tenant, user string, zip []byte, opts mdapi.DeployOptions) (string, error) {
	return startDeploy(ctx, q, tenant, user, zip, opts, true)
}

func startDeploy(ctx context.Context, q Querier, tenant, user string, zip []byte, opts mdapi.DeployOptions, hold bool) (string, error) {
	id, err := recordid.New("0Af")
	if err != nil {
		return "", err
	}
	_, err = q.Exec(ctx, `WITH inserted AS (INSERT INTO sc_setup.metadata_jobs(id,tenant_id,kind,created_by,status,options,zip,hold_outbound) VALUES($1,$2,'deploy',$3,'Pending',$4,$5,$6) RETURNING id) SELECT pg_notify('sc_metadata_jobs','') FROM inserted`, id, tenant, user, opts, zip, hold)
	if err != nil {
		return "", err
	}
	return id, nil
}
func DeployStatus(ctx context.Context, q Querier, tenant, id string, includeDetails bool) (mdapi.DeployResult, error) {
	var r mdapi.DeployResult
	var data []byte
	var opts mdapi.DeployOptions
	var status, user, detail string
	var created time.Time
	var started, completed *time.Time
	err := q.QueryRow(ctx, `SELECT status,created_by,options,result,coalesce(state_detail,''),created_at,started_at,completed_at FROM sc_setup.metadata_jobs WHERE tenant_id=$1 AND id=$2 AND kind='deploy'`, tenant, id).Scan(&status, &user, &opts, &data, &detail, &created, &started, &completed)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, err
	}
	if data != nil {
		if err = json.Unmarshal(data, &r); err != nil {
			return r, err
		}
	}
	r.ID = id
	r.Status = status
	r.StateDetail = detail
	r.CreatedBy = user
	r.CreatedDate = &created
	r.StartDate = started
	r.CompletedDate = completed
	r.LastModifiedDate = completed
	r.CheckOnly = opts.CheckOnly
	r.RollbackOnError = opts.RollbackOnError
	r.IgnoreWarnings = opts.IgnoreWarnings
	if !includeDetails {
		r.Details = nil
	} else if r.Details == nil && status == "InProgress" {
		r.Details = details()
	}
	return r, nil
}
func details() *mdapi.DeployDetails {
	return &mdapi.DeployDetails{ComponentSuccesses: []mdapi.DeployMessage{}, ComponentFailures: []mdapi.DeployMessage{}}
}
