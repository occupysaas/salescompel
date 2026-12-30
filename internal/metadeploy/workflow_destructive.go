package metadeploy

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/approval"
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
	if kind == "" || kind == "FieldUpdate" || kind == "Task" || kind == "OutboundMessage" {
		processes, err := approval.Load(ctx, s.Tx, obj, false)
		if err != nil {
			return failure(c, err.Error())
		}
		for _, p := range processes {
			for _, action := range p.Actions() {
				if kind == "" || (action.Ref.Type == kind && strings.EqualFold(action.Ref.Name, name)) {
					return failure(c, action.Ref.Type+" "+action.Ref.Name+" is used by approval process "+p.Name)
				}
			}
		}
	}
	key := strings.ToLower(obj)
	preview, ok := s.workflows[key]
	var err error
	if !ok {
		preview, err = readWorkflowPreview(ctx, s.Tx, s.Tenant, obj)
		if err != nil {
			return failure(c, err.Error())
		}
	}
	messages := deletedMessages(preview.set, kind, name)
	if len(messages) > 0 {
		flows, err := s.messageFlows(ctx)
		if err != nil {
			return failure(c, err.Error())
		}
		if text := messageInUse(flows, obj, messages); text != "" {
			return failure(c, text)
		}
	}
	exists, err := preview.remove(kind, name, c.FullName)
	if err != nil {
		return failure(c, err.Error())
	}
	if !exists {
		return missingComponent(c)
	}
	s.workflows[key] = preview
	if len(messages) > 0 {
		s.dropMessages(obj, messages)
	}
	return nil, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		current, err := readWorkflowPreview(ctx, tx, s.Tenant, obj)
		if err != nil {
			return false, false, err
		}
		// A flow can have been activated since the validation.
		if messages := deletedMessages(current.set, kind, name); len(messages) > 0 {
			flows, err := storedMessageFlows(ctx, tx, s.Tenant)
			if err != nil {
				return false, false, err
			}
			if text := messageInUse(flows, obj, messages); text != "" {
				return false, false, contract.Invalid("DELETE_FAILED", text)
			}
		}
		exists, err := current.remove(kind, name, c.FullName)
		if err != nil {
			return false, false, contract.Invalid("DELETE_FAILED", err.Error())
		}
		if !exists {
			return false, false, nil
		}
		var gone int64
		switch kind {
		case "":
			gone, err = workflow.RemoveMessages(ctx, tx, obj)
		case "OutboundMessage":
			gone, err = workflow.RemoveMessage(ctx, tx, obj, name)
		}
		if err != nil {
			return false, false, err
		}
		setNote(ctx, deliveriesGone(gone))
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
