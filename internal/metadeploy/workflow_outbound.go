package metadeploy

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/workflow"
)

// Codes of the warnings about a message that deploys (D98-01, D98-03, D98-04).
const (
	outboundPlainHTTP      = "outbound-plain-http"
	outboundSessionIgnored = "outbound-session-ignored"
	outboundHeld           = "outbound-held"
)

// CheckOutbound checks one message of set and returns the problem that a
// report names: the first that makes it incomplete, or else the first.
func CheckOutbound(snap *metadata.Snapshot, obj metadata.Object, m workflow.OutboundMessage) (bool, workflow.OutboundProblem) {
	runs, problems := workflow.CheckOutbound(snap, obj, m)
	if runs {
		return true, workflow.OutboundProblem{}
	}
	if i := slices.IndexFunc(problems, func(p workflow.OutboundProblem) bool { return p.Code == workflow.OutboundIncomplete }); i >= 0 {
		return false, problems[i]
	}
	return false, problems[0]
}

// checkMessages checks every message of a file, used by a rule or not. An
// incomplete one refuses the file (D98-13). sends tells whether a message's
// switch will be on after the deploy, and why the deploy turns it off, if it
// does. No text holds the endpoint.
func checkMessages(snap *metadata.Snapshot, obj metadata.Object, file workflow.Set, sends func(name string) (on bool, stopped string)) (refusal string, warnings, held, unsent []string) {
	for _, name := range slices.Sorted(maps.Keys(file.Messages)) {
		m := file.Messages[name]
		warn := func(code, text string) {
			warnings = append(warnings, fmt.Sprintf("Outbound message %s: %s (%s)", name, text, code))
		}
		runs, p := CheckOutbound(snap, obj, m)
		if !runs {
			if p.Code == workflow.OutboundIncomplete {
				return fmt.Sprintf("Outbound message %s: %s (%s)", name, p.Message, p.Code), nil, nil, nil
			}
			warn(p.Code, p.Message+", so the message is not sent")
			unsent = append(unsent, name)
		}
		if u, err := url.Parse(m.Endpoint); err == nil && u.Scheme == "http" {
			warn(outboundPlainHTTP, "The endpoint uses http and is only called when the operator allows it")
		}
		if m.IncludeSession {
			warn(outboundSessionIgnored, "No session id is ever sent")
		}
		if on, stopped := sends(name); !on {
			text := "Sending is off until an administrator turns it on in Setup"
			if stopped != "" {
				text = stopped + ", so sending is turned off until an administrator turns it on in Setup"
			}
			warn(outboundHeld, text)
			if runs {
				held = append(held, name)
			}
		}
	}
	return "", warnings, held, unsent
}

// messageSwitches reads which messages of an object have their switch on, by
// lower-case name.
func messageSwitches(ctx context.Context, q Querier, tenant, object string) (map[string]bool, error) {
	rows, err := q.Query(ctx, "select lower(name) from sc_flow.outbound_messages where tenant_id=$1 and lower(sobject_type)=lower($2) and sending", tenant, object)
	if err != nil {
		return nil, err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	on := map[string]bool{}
	for _, name := range names {
		on[name] = true
	}
	return on, err
}

func hasMessage(set workflow.Set, name string) bool {
	for n := range set.Messages {
		if strings.EqualFold(n, name) {
			return true
		}
	}
	return false
}

type messageRow struct {
	ID, Object, Name string
	Runs             *bool
}

// messageRows lists a tenant's messages: all, one object's, or only those that
// nothing has checked yet.
func messageRows(ctx context.Context, q Querier, tenant, object string, unchecked bool) ([]messageRow, error) {
	rows, err := q.Query(ctx, `select id,sobject_type,name,runs from sc_flow.outbound_messages
 where tenant_id=$1 and ($2='' or lower(sobject_type)=lower($2)) and (not $3 or runs is null) order by lower(sobject_type),lower(name)`, tenant, object, unchecked)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[messageRow])
}

// messageCheck is what a message's stored definition says now.
type messageCheck struct {
	messageRow
	runs    bool
	problem workflow.OutboundProblem
	rule    string // The first active rule that uses the message.
}

func checkRows(ctx context.Context, tx pgx.Tx, snap *metadata.Snapshot, rows []messageRow) ([]messageCheck, error) {
	sets := map[string]workflow.Set{}
	var out []messageCheck
	for _, r := range rows {
		key := strings.ToLower(r.Object)
		set, ok := sets[key]
		if !ok {
			var err error
			if set, err = workflow.Load(ctx, tx, r.Object); err != nil {
				return nil, err
			}
			sets[key] = set
		}
		c := messageCheck{messageRow: r, rule: activeRuleWith(set, r.Name),
			problem: workflow.OutboundProblem{Code: workflow.OutboundIncomplete, Message: "The message has no definition"}}
		if obj, err := snap.Object(r.Object); err == nil {
			for name, m := range set.Messages {
				if strings.EqualFold(name, r.Name) {
					c.runs, c.problem = CheckOutbound(snap, obj, m)
				}
			}
		}
		out = append(out, c)
	}
	return out, nil
}

// messagesBefore is what a deploy finds before it changes anything, by id.
type messagesBefore struct {
	runs map[string]bool // The messages that can be sent.
	// idle holds the active rules that have nothing left to run, because a
	// message of theirs can't be sent. Flows need no such list: no deploy checks
	// an active flow again at its end.
	idle map[string]bool
}

// runningMessages reads what a deploy finds. It checks the messages, because an
// older server changes a field or a message without storing the result in runs.
func runningMessages(ctx context.Context, tx pgx.Tx, tenant string) (messagesBefore, error) {
	out := messagesBefore{runs: map[string]bool{}, idle: map[string]bool{}}
	rows, err := messageRows(ctx, tx, tenant, "", false)
	if err != nil || len(rows) == 0 {
		return out, err
	}
	snap, err := metadata.LoadSnapshot(ctx, tx, tenant)
	if err != nil {
		return out, err
	}
	checks, err := checkRows(ctx, tx, &snap, rows)
	if err != nil {
		return out, err
	}
	seen := map[string]bool{}
	for _, c := range checks {
		out.runs[c.ID] = c.runs
		if key := strings.ToLower(c.Object); !c.runs && c.rule != "" && !seen[key] {
			seen[key] = true
			set, err := workflow.Load(ctx, tx, c.Object)
			if err != nil {
				return out, err
			}
			for _, r := range set.Rules {
				if r.Active && lostToMessage(CheckWorkflowRule(&snap, set, r)) {
					out.idle[r.ID] = true
				}
			}
		}
	}
	return out, nil
}

// lostToMessage tells whether a rule doesn't run for one reason only: it has no
// runnable action, and one of its actions is a message that can't be sent.
func lostToMessage(r WorkflowReport) bool {
	return len(r.Reasons) == 1 && r.Reasons[0].Code == "no-runnable-action" && slices.ContainsFunc(r.Missing, func(m WorkflowReason) bool {
		return m.Code == workflow.OutboundIncomplete || m.Code == workflow.OutboundFieldUnsupported
	})
}

// carriedMessages names the messages in the Workflow files of a deploy.
func carriedMessages(ops []operation) map[string]bool {
	out := map[string]bool{}
	for _, op := range ops {
		for _, name := range op.messages {
			out[messageKey(op.c.FullName, name)] = true
		}
	}
	return out
}

func messageKey(object, name string) string { return strings.ToLower(object + "." + name) }

// writeMessageRuns checks the listed messages and stores each result that
// changed. It refuses when a message that is in before can no longer be sent
// while an active rule or a flow that can still run uses it (D98-15), and when
// one that the deploy carried has become incomplete, such as by a field that the
// same deploy deletes (D98-13).
func writeMessageRuns(ctx context.Context, tx pgx.Tx, tenant string, snap *metadata.Snapshot, rows []messageRow, before, carried map[string]bool) error {
	checks, err := checkRows(ctx, tx, snap, rows)
	if err != nil {
		return err
	}
	var flows []messageFlow // Read once, and only when a message stops being sent.
	read := false
	for _, c := range checks {
		if !c.runs && before[c.ID] && c.rule != "" {
			return fmt.Errorf("the outbound message %s.%s, which the active workflow rule %s uses, could no longer be sent after this deploy: %s (%s)", c.Object, c.Name, c.rule, c.problem.Message, c.problem.Code)
		}
		if !c.runs && before[c.ID] {
			if !read {
				if flows, err = storedMessageFlows(ctx, tx, tenant); err != nil {
					return err
				}
				read = true
			}
			if user := messageUser(flows, c.Object, c.Name); user != "" {
				return fmt.Errorf("the outbound message %s.%s, which the flow %s uses, could no longer be sent after this deploy: %s (%s)", c.Object, c.Name, user, c.problem.Message, c.problem.Code)
			}
		}
		if !c.runs && carried[messageKey(c.Object, c.Name)] && c.problem.Code == workflow.OutboundIncomplete {
			return fmt.Errorf("the outbound message %s.%s of this deploy would be incomplete after it: %s (%s)", c.Object, c.Name, c.problem.Message, c.problem.Code)
		}
		if c.Runs != nil && *c.Runs == c.runs {
			continue
		}
		if _, err := tx.Exec(ctx, "update sc_flow.outbound_messages set runs=$3 where tenant_id=$1 and id=$2", tenant, c.ID, c.runs); err != nil {
			return err
		}
	}
	return nil
}

// checkObjectMessages stores the results for one object right after its file is
// merged, for what follows in the same deploy. It refuses nothing:
// recheckWorkflow does, when the deploy is complete.
func checkObjectMessages(ctx context.Context, tx pgx.Tx, tenant, object string) error {
	rows, err := messageRows(ctx, tx, tenant, object, false)
	if err != nil || len(rows) == 0 {
		return err
	}
	snap, err := metadata.LoadSnapshot(ctx, tx, tenant)
	if err != nil {
		return err
	}
	return writeMessageRuns(ctx, tx, tenant, &snap, rows, nil, nil)
}

// activeRuleWith names the first active rule that uses the message, at once or
// at a later time.
func activeRuleWith(set workflow.Set, message string) string {
	used := func(refs []workflow.ActionRef) bool {
		return slices.ContainsFunc(refs, func(a workflow.ActionRef) bool {
			return a.Type == "OutboundMessage" && strings.EqualFold(a.Name, message)
		})
	}
	for _, r := range set.Rules {
		if r.Active && (used(r.Actions) || slices.ContainsFunc(r.Timed, func(t workflow.TimeTrigger) bool { return used(t.Actions) })) {
			return r.Name
		}
	}
	return ""
}

// CheckStoredMessages checks the messages that nothing has checked yet, in
// every tenant: those stored before Plan 98 (D98-05). It also removes the rows
// of messages that an older server deleted. A tenant that fails is
// logged and checked at the next start or by its next deploy, so the worker
// still starts. logf nil logs with the standard logger.
func CheckStoredMessages(ctx context.Context, pool *pgxpool.Pool, logf func(format string, args ...any)) error {
	if logf == nil {
		logf = log.Printf
	}
	rows, err := pool.Query(ctx, `select id from public.tenants order by id COLLATE "C"`)
	if err != nil {
		return err
	}
	tenants, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, tenant := range tenants {
		if err := CheckTenantMessages(ctx, pool, tenant); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			logf("the check of tenant %s's outbound messages failed, retried at the next start: %s", tenant, serviceErrorText(err))
		}
	}
	return nil
}

// CheckTenantMessages is CheckStoredMessages for one tenant; import load calls
// it for the tenant it loads.
func CheckTenantMessages(ctx context.Context, pool *pgxpool.Pool, tenant string) (err error) {
	// A stored definition comes from outside, so a panic fails only this tenant.
	defer func() {
		if recover() != nil {
			err = errors.New("the check stopped on an internal error")
		}
	}()
	// Most tenants have nothing to check, so look before taking the lock.
	var open bool
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "select set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
			return err
		}
		rows, err := messageRows(ctx, tx, tenant, "", true)
		if err != nil {
			return err
		}
		orphans, err := workflow.OrphanMessages(ctx, tx)
		open = len(rows) > 0 || orphans
		return err
	})
	if err != nil || !open {
		return err
	}
	return metadata.OwnerTx(ctx, pool, tenant, func(tx pgx.Tx) error {
		if err := workflow.RemoveOrphanMessages(ctx, tx); err != nil {
			return err
		}
		rows, err := messageRows(ctx, tx, tenant, "", true)
		if err != nil {
			return err
		}
		snap, err := metadata.LoadSnapshot(ctx, tx, tenant)
		if err != nil {
			return err
		}
		if err := writeMessageRuns(ctx, tx, tenant, &snap, rows, nil, nil); err != nil {
			return err
		}
		return metadata.BumpRevisionTx(ctx, tx, tenant)
	})
}

// deliveriesGone is the text of a delete that took queued deliveries with it.
func deliveriesGone(n int64) string {
	switch n {
	case 0:
		return ""
	case 1:
		return "1 outbound message delivery was deleted too."
	}
	return fmt.Sprintf("%d outbound message deliveries were deleted too.", n)
}

func outboundWarnings(c mdapi.Component, texts []string) []mdapi.DeployMessage {
	var out []mdapi.DeployMessage
	for _, text := range texts {
		out = append(out, warning(c, text))
	}
	return out
}
