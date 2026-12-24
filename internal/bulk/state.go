package bulk

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// moves lists every legal state change. A new job starts Open (ingest) or
// UploadComplete (query, or an ingest job created with its upload).
var moves = map[State][]State{
	"":                  {StateOpen, StateUploadComplete},
	StateOpen:           {StateUploadComplete, StateAborted, StateJobComplete},
	StateUploadComplete: {StateInProgress, StateAborted},
	StateInProgress:     {StateJobComplete, StateFailed, StateAborted},
}

func legal(from, to State) bool {
	for _, s := range moves[from] {
		if s == to {
			return true
		}
	}
	return false
}

// transition is the only writer of a job's state. It checks the move, writes
// the row (inserting it when j.State is empty, i.e. a new job), and appends
// the outbox event, all in tx. j is updated to match the row.
func transition(ctx context.Context, tx pgx.Tx, j *Job, to State, now time.Time) error {
	from := j.State
	if !legal(from, to) {
		return errBadStateChange(to)
	}
	var finished *time.Time
	if terminal(to) {
		finished = &now
	}
	if from == "" {
		if len(j.Options) == 0 {
			j.Options = []byte("{}")
		}
		_, e := tx.Exec(ctx, `INSERT INTO sc_bulk.jobs(tenant_id,id,kind,object,operation,external_id_field,soql,column_delimiter,line_ending,content_type,
 api_version,options,created_by_id,creator_role,state,created_date,system_modstamp)
 VALUES($1,$2,$3,$4,$5,nullif($6,''),nullif($7,''),$8,$9,$10,$11,$12,nullif($13,''),nullif($14,''),$15,$16,$16)`,
			j.Tenant, j.ID, string(j.Kind), j.Object, j.Operation, j.ExternalIDField, j.Query, j.ColumnDelimiter, j.LineEnding, j.ContentType,
			j.APIVersion, j.Options, j.CreatedByID, j.CreatorRole, string(to), now)
		if e != nil {
			return e
		}
		j.CreatedDate = now
	} else {
		tag, e := tx.Exec(ctx, `UPDATE sc_bulk.jobs SET state=$4,system_modstamp=$5,finished_date=coalesce($6,finished_date)
 WHERE tenant_id=$1 AND id=$2 AND state=$3`, j.Tenant, j.ID, string(from), string(to), now, finished)
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return fmt.Errorf("bulk: job %s is no longer %s", j.ID, from)
		}
	}
	j.State, j.SystemModstamp = to, now
	if finished != nil {
		j.FinishedDate = finished
	}
	return appendEvent(ctx, tx, j.Tenant, j.ID, to, now)
}

// errLeaseLost stops a run whose job was reclaimed by another worker after
// this worker's lease expired. The run writes nothing more to the job.
var errLeaseLost = errors.New("bulk: the job was reclaimed by another worker")

// lockRunning locks a running job's row in tx before a write of the run.
// It fences the run: a job claimed by someone other than j.ClaimedBy is
// errLeaseLost, and one that is no longer InProgress (or no longer exists)
// errStopped.
func lockRunning(ctx context.Context, tx pgx.Tx, j *Job) error {
	var state, owner string
	e := tx.QueryRow(ctx, "SELECT state,coalesce(claimed_by,'') FROM sc_bulk.jobs WHERE tenant_id=$1 AND id=$2 FOR UPDATE", j.Tenant, j.ID).Scan(&state, &owner)
	if errors.Is(e, pgx.ErrNoRows) {
		return errStopped
	} else if e != nil {
		return e
	}
	if owner != j.ClaimedBy {
		return errLeaseLost
	}
	if State(state) != StateInProgress {
		return errStopped
	}
	return nil
}
