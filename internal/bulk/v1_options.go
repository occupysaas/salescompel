package bulk

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
)

// The Bulk API 1.0 facade (Plan 91) stores its jobs in the same sc_bulk.jobs
// table as 2.0 jobs, marked in the options JSON. A 1.0 job is a parent row
// that is never processed, and each 1.0 batch is an ordinary 2.0 job row run
// by the existing worker. No schema change is needed.

// v1API is the options value that marks a row as a 1.0 job or batch.
const v1API = "1.0"

// v1Options is the 1.0 part of a job's options, stored flat so SQL can read
// one key (options->>'hold') without JSON path tricks.
type v1Options struct {
	API             string `json:"api"`
	Role            string `json:"role"` // "job" (parent) or "batch" (child)
	Parent          string `json:"parent,omitempty"`
	Seq             int    `json:"seq,omitempty"`
	Hold            bool   `json:"hold,omitempty"`
	ConcurrencyMode string `json:"concurrencyMode,omitempty"`
	Closed          bool   `json:"closed,omitempty"`
}

const (
	v1RoleJob   = "job"
	v1RoleBatch = "batch"
)

// v1 decodes the 1.0 marker of a job. ok is false for 2.0 jobs.
func (j Job) v1() (v1Options, bool) {
	var o v1Options
	if len(j.Options) == 0 || json.Unmarshal(j.Options, &o) != nil || o.API != v1API {
		return v1Options{}, false
	}
	return o, true
}

// isV1 reports whether the row belongs to the 1.0 facade.
func (j Job) isV1() bool {
	_, ok := j.v1()
	return ok
}

// v1Parent reports whether j is a 1.0 batch row, with its parent id.
func (j Job) v1Parent() (string, bool) {
	o, ok := j.v1()
	return o.Parent, ok && o.Role == v1RoleBatch && o.Parent != ""
}

// v1JSON renders the options of a 1.0 row.
func v1JSON(o v1Options) json.RawMessage {
	o.API = v1API
	b, _ := json.Marshal(o)
	return b
}

// mergeOptions merges extra into base, extra's keys winning.
func mergeOptions(base, extra json.RawMessage) json.RawMessage {
	if len(extra) == 0 {
		return base
	}
	if len(base) == 0 {
		return extra
	}
	m := map[string]any{}
	if json.Unmarshal(base, &m) != nil {
		return extra
	}
	var x map[string]any
	if json.Unmarshal(extra, &x) != nil {
		return base
	}
	for k, v := range x {
		m[k] = v
	}
	b, e := json.Marshal(m)
	if e != nil {
		return base
	}
	return b
}

// V1Parent is the 1.0 job id of a 1.0 batch ("" for other rows).
func (j Job) V1Parent() string {
	p, _ := j.v1Parent()
	return p
}

// V1ConcurrencyMode is a 1.0 job's Serial or Parallel mode ("" otherwise).
func (j Job) V1ConcurrencyMode() string {
	if o, ok := j.v1(); ok {
		return o.ConcurrencyMode
	}
	return ""
}

// AssignmentRuleID is the assignment rule kept in the job's options.
func (j Job) AssignmentRuleID() string { return assignmentRule(&j) }

// v1SetHold writes the hold flag of one batch row.
func v1SetHold(ctx context.Context, tx pgx.Tx, tenant, id string, hold bool) error {
	holdJSON := `{"hold":false}`
	if hold {
		holdJSON = `{"hold":true}`
	}
	_, e := tx.Exec(ctx, `UPDATE sc_bulk.jobs SET options=options||$3::jsonb WHERE tenant_id=$1 AND id=$2`, tenant, id, holdJSON)
	return e
}

// v1ChildCount counts a parent's batches, optionally only those still
// running, leaving out one id.
func v1ChildCount(ctx context.Context, tx pgx.Tx, tenant, parent string, activeOnly bool, exclude string) (int, error) {
	q := `SELECT count(*) FROM sc_bulk.jobs WHERE tenant_id=$1 AND options->>'parent'=$2 AND id<>$3`
	if activeOnly {
		q += ` AND state IN ('UploadComplete','InProgress') AND coalesce(options->>'hold','false')<>'true'`
	}
	var n int
	e := tx.QueryRow(ctx, q, tenant, parent, exclude).Scan(&n)
	return n, e
}
