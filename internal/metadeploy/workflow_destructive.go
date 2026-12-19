package metadeploy

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/contract"
	"salescompel/internal/mdapi"
	"salescompel/internal/workflow"
)

func destructiveWorkflow(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	obj, name, _ := strings.Cut(c.FullName, ".")
	if o, err := s.Object(obj); err == nil {
		obj = o.Name
	}
	kind := strings.TrimPrefix(c.Type, "Workflow")
	inspect := func(tx pgx.Tx, scheduled map[string]bool) (bool, error) {
		if kind == "" {
			var exists bool
			var active string
			err := tx.QueryRow(ctx, `select exists(select from sc_setup.metadata_components where tenant_id=$1 and type='Workflow' and lower(full_name)=lower($2)),coalesce((select name from sc_setup.workflow_rules where tenant_id=$1 and lower(sobject_type)=lower($2) and active order by position limit 1),'')`, s.Tenant, obj).Scan(&exists, &active)
			if err == nil && active != "" {
				return false, fmt.Errorf("Cannot delete the active workflow rule %s.", active)
			}
			return exists, err
		}
		if kind == "Rule" {
			var active bool
			err := tx.QueryRow(ctx, "select active from sc_setup.workflow_rules where tenant_id=$1 and lower(sobject_type)=lower($2) and lower(name)=lower($3)", s.Tenant, obj, name).Scan(&active)
			if err == pgx.ErrNoRows {
				return false, nil
			}
			if err == nil && active {
				return false, fmt.Errorf("Cannot delete the active workflow rule %s.", name)
			}
			return true, err
		}
		var exists bool
		err := tx.QueryRow(ctx, "select exists(select from sc_setup.workflow_actions where tenant_id=$1 and lower(sobject_type)=lower($2) and kind=$3 and lower(name)=lower($4))", s.Tenant, obj, kind, name).Scan(&exists)
		if err != nil || !exists {
			return exists, err
		}
		rows, err := tx.Query(ctx, `select distinct r.name from sc_setup.workflow_rules r join sc_setup.workflow_action_refs a on (a.tenant_id,a.rule_id)=(r.tenant_id,r.id) where r.tenant_id=$1 and lower(r.sobject_type)=lower($2) and a.kind=$3 and lower(a.name)=lower($4) order by r.name`, s.Tenant, obj, kind, name)
		if err != nil {
			return false, err
		}
		defer rows.Close()
		for rows.Next() {
			var rule string
			if err := rows.Scan(&rule); err != nil {
				return false, err
			}
			if !scheduled[strings.ToLower(obj+"."+rule)] {
				return false, fmt.Errorf("%s is used by workflow rule %s.%s", c.FullName, obj, rule)
			}
		}
		return true, rows.Err()
	}
	exists, err := inspect(s.Tx, s.workflowDeletes)
	if err != nil {
		return failure(c, err.Error())
	}
	if !exists {
		return missingComponent(c)
	}
	if kind == "Rule" {
		s.workflowDeletes[strings.ToLower(c.FullName)] = true
	}
	return nil, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		exists, err := inspect(tx, nil)
		if err != nil {
			return false, false, contract.Invalid("DELETE_FAILED", err.Error())
		}
		if !exists {
			return false, false, nil
		}
		if kind != "" {
			if err := workflow.Remove(ctx, tx, obj, kind, name); err != nil {
				return false, false, err
			}
			return true, false, refreshWorkflow(ctx, tx, s.Tenant, s.User, obj)
		}
		set, err := workflow.Load(ctx, tx, obj)
		if err != nil {
			return false, false, err
		}
		for _, r := range set.Rules {
			if err := workflow.Remove(ctx, tx, obj, "Rule", r.Name); err != nil {
				return false, false, err
			}
		}
		_, err = tx.Exec(ctx, "delete from sc_setup.workflow_actions where tenant_id=$1 and lower(sobject_type)=lower($2)", s.Tenant, obj)
		if err == nil {
			_, err = tx.Exec(ctx, "delete from sc_setup.metadata_components where tenant_id=$1 and type='Workflow' and lower(full_name)=lower($2)", s.Tenant, obj)
		}
		return true, false, err
	}}
}
