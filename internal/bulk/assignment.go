package bulk

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/assignment"
	"salescompel/internal/policy"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
)

// assignmentObject is the one object whose assignment rules run (D76-01).
const assignmentObject = "Lead"

// assignmentRulePrefix is the key prefix of AssignmentRule IDs.
const assignmentRulePrefix = "01Q"

// jobOptions is a job's options column. Only assignmentRuleId is written.
type jobOptions struct {
	AssignmentRuleID string `json:"assignmentRuleId,omitempty"`
}

// checkAssignmentRule validates spec's assignmentRuleId at job creation and
// keeps its 18-character form in j.Options (D76-10). The ID must name the
// active Lead rule of p's tenant, on a Lead job; anything else, an inactive
// rule included, is O1's INVALIDJOB with the value as sent. A rule
// deactivated after the job was created fails each row at the records stage
// (D76-09). No ID leaves the options empty.
func (s *Service) checkAssignmentRule(ctx context.Context, p policy.Principal, spec JobSpec, j *Job) error {
	v := strings.TrimSpace(spec.AssignmentRuleID)
	if v == "" {
		return nil
	}
	var invalid error = invalidJob("InvalidJob : Invalid assignment rule id: %s", spec.AssignmentRuleID)
	id, err := recordid.Normalize(assignmentRulePrefix, v)
	if err != nil || !strings.EqualFold(j.Object, assignmentObject) {
		return invalid
	}
	found := false
	err = s.Records.Within(ctx, p, func(tx pgx.Tx, _ func(pgx.Tx) RecordOps) error {
		rule, ok, err := assignment.Get(ctx, tx, id)
		found = ok && rule.Active && strings.EqualFold(rule.Object, assignmentObject)
		return err
	})
	if err != nil {
		return err
	}
	if !found {
		return invalid
	}
	raw, err := json.Marshal(jobOptions{AssignmentRuleID: id})
	if err != nil {
		return err
	}
	j.Options = raw
	return nil
}

// assignmentRule is the rule ID kept in j's options, "" when there is none
// or the options do not parse.
func assignmentRule(j *Job) string {
	var o jobOptions
	if len(j.Options) == 0 || json.Unmarshal(j.Options, &o) != nil {
		return ""
	}
	return o.AssignmentRuleID
}

// assignmentContext sets the assignment rule choice for a chunk's rows: the
// job's rule for a Lead insert or upsert job that names one, no rule for
// every other job, whatever ctx carried before (D76-10).
func assignmentContext(ctx context.Context, j *Job) context.Context {
	id := assignmentRule(j)
	if id == "" || !strings.EqualFold(j.Object, assignmentObject) || (j.Operation != "insert" && j.Operation != "upsert") {
		return records.WithAutoAssign(ctx, records.AutoAssign{Mode: records.AutoAssignNone})
	}
	return records.WithAutoAssign(ctx, records.AutoAssign{Mode: records.AutoAssignRule, RuleID: id})
}
