package schedule

import (
	"context"
	"errors"
	"fmt"
	"log"
	"runtime/debug"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow/run"
	"salescompel/internal/records"
)

var errWorkflowLeaseLost = errors.New("workflow item reclaimed")

func (w *Worker) runWorkflowGuarded(ctx context.Context, tenant, token string, k pathKey, it item) (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("schedule worker %s: panic in workflow %s: %v\n%s", w.Name, k.definition, r, debug.Stack())
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			err = w.workflowUnavailable(cleanup, tenant, token, it, fmt.Sprintf("internal error: %v", r))
		}
	}()
	var user string
	err = w.scoped(ctx, tenant, func(tx pgx.Tx) error {
		if err := w.renewLease(ctx, tx, tenant, token); err != nil {
			return err
		}
		// A removed trigger no longer requires a running user.
		err := tx.QueryRow(ctx, `SELECT coalesce(u.id,deployer.id,'') FROM sc_setup.workflow_rules r
 JOIN sc_setup.workflow_time_triggers t ON t.tenant_id=r.tenant_id AND t.rule_id=r.id AND t.id=$3
 LEFT JOIN sc_setup.users u ON u.tenant_id=r.tenant_id AND u.id=$4 AND u.is_active
 LEFT JOIN sc_setup.users deployer ON deployer.tenant_id=r.tenant_id AND deployer.id=r.deployed_by AND deployer.is_active
 WHERE r.tenant_id=$1 AND r.id=$2
 AND EXISTS(SELECT FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND id=$5 AND lease_owner=$6)`, tenant, k.definition, k.path, k.user, it.id, token).Scan(&user)
		if errors.Is(err, pgx.ErrNoRows) {
			_, err = tx.Exec(ctx, "DELETE FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND id=$2 AND lease_owner=$3", tenant, it.id, token)
			return err
		}
		if err == nil && user == "" {
			return w.workflowFailure(ctx, tx, tenant, token, it, "Neither the queued user nor the workflow rule deployer is available")
		}
		return err
	})
	if err != nil || user == "" {
		return err
	}
	entered := false
	err = w.Records.Within(ctx, tenant, user, func(tx *records.Tx) error {
		entered = true
		ctx, a := tx.Automation(ctx)
		if _, err := a.FlowTx().Exec(ctx, "SET LOCAL lock_timeout='5s'"); err != nil {
			return err
		}
		now := w.now()
		out, err := tx.RunWorkflowItem(ctx, k.definition, k.path, it.record, now)
		if err != nil {
			return err
		}
		// A lease can expire during the record save. Fence its effects at
		// commit: losing ownership rolls back every action in this transaction.
		ids, err := ownedIDs(ctx, a.FlowTx(), tenant, token, []item{it})
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			return errWorkflowLeaseLost
		}
		switch {
		case out.Err != nil:
			return failWorkflowItem(ctx, a.FlowTx(), tenant, it, workflowFault(out.Err.Code, out.Err.Message), now)
		case !out.Retime.IsZero():
			if removed, err := dropReplacedWorkflow(ctx, a.FlowTx(), tenant, it.id); err != nil || removed {
				return err
			}
			return setPending(ctx, a.FlowTx(), tenant, it.id, "due_at=$3,attempts=0,reclaims=0,last_error=NULL,updated_at=$4", out.Retime, now)
		default:
			return deleteItem(ctx, a.FlowTx(), tenant, it.id)
		}
	})
	if errors.Is(err, errWorkflowLeaseLost) {
		return nil
	}
	if !entered && errors.Is(err, pgx.ErrNoRows) {
		// The user can disappear between the claim's lookup and binding the
		// records transaction. Confirm that cause before reporting it to Setup.
		bindErr := err
		return w.scoped(ctx, tenant, func(tx pgx.Tx) error {
			var active bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM sc_setup.users WHERE tenant_id=$1 AND id=$2 AND is_active)", tenant, user).Scan(&active); err != nil {
				return err
			}
			if active {
				return bindErr
			}
			return w.workflowFailure(ctx, tx, tenant, token, it, "Workflow running user is unavailable")
		})
	}
	return err
}
func (w *Worker) workflowUnavailable(ctx context.Context, tenant, token string, it item, msg string) error {
	return w.scoped(ctx, tenant, func(tx pgx.Tx) error { return w.workflowFailure(ctx, tx, tenant, token, it, msg) })
}
func (w *Worker) workflowFailure(ctx context.Context, tx pgx.Tx, tenant, token string, it item, msg string) error {
	ids, err := ownedIDs(ctx, tx, tenant, token, []item{it})
	if err != nil || len(ids) == 0 {
		return err
	}
	return failWorkflowItem(ctx, tx, tenant, it, workflowFault("WORKFLOW_ERROR", msg), w.now())
}

func failWorkflowItem(ctx context.Context, tx pgx.Tx, tenant string, it item, fault run.Error, now time.Time) error {
	if removed, err := dropReplacedWorkflow(ctx, tx, tenant, it.id); err != nil || removed {
		return err
	}
	return failItem(ctx, tx, tenant, it, fault, now)
}

// dropReplacedWorkflow deletes a claimed workflow item that a later save has
// replaced. Flow items stay: each is its own interview.
func dropReplacedWorkflow(ctx context.Context, tx pgx.Tx, tenant, id string) (bool, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM sc_flow.scheduled_items old USING sc_flow.scheduled_items fresh
 WHERE old.tenant_id=$1 AND old.id=$2 AND old.kind='workflow' AND fresh.state='pending'
 AND (old.tenant_id,old.kind,old.definition_id,old.path_name,old.record_id)=(fresh.tenant_id,fresh.kind,fresh.definition_id,fresh.path_name,fresh.record_id)`, tenant, id)
	return tag.RowsAffected() != 0, err
}

// Bound the entire Setup message, including the prefix failItem adds.
func workflowFault(code, message string) run.Error {
	const maxBytes = 4096
	end := maxBytes - len(code) - 2
	if end >= 0 && len(message) > end {
		for end > 0 && !utf8.RuneStart(message[end]) {
			end--
		}
		message = message[:end]
	}
	return run.Error{StatusCode: code, Message: message}
}
