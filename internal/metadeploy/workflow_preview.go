package metadeploy

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/workflow"
)

// A preview follows successful validation steps in Pre, package, Post order.
type workflowPreview struct {
	set    workflow.Set
	parent bool
	// deployed is set with the rules of the file this deploy carries, for
	// Checked.Workflow.
	deployed *workflow.Set
	// held names the file's messages that can be sent but whose switch is off
	// after the deploy.
	held []string
	// unsent names those with a field that can't be sent.
	unsent []string
	// carried names all messages of the file.
	carried []string
}

func readWorkflowPreview(ctx context.Context, tx pgx.Tx, tenant, obj string) (workflowPreview, error) {
	set, err := workflow.Load(ctx, tx, obj)
	p := workflowPreview{set: set}
	if err == nil {
		err = tx.QueryRow(ctx, "select exists(select from sc_setup.metadata_components where tenant_id=$1 and type='Workflow' and lower(full_name)=lower($2))", tenant, obj).Scan(&p.parent)
	}
	return p, err
}

func (p *workflowPreview) remove(kind, name, fullName string) (bool, error) {
	s := &p.set
	for i, r := range s.Rules {
		if kind == "" || kind == "Rule" && strings.EqualFold(r.Name, name) {
			if r.Active {
				return false, fmt.Errorf("Cannot delete the active workflow rule %s.", r.Name)
			}
			if kind == "Rule" {
				s.Rules = slices.Delete(s.Rules, i, i+1)
				return true, nil
			}
		}
		used := func(refs []workflow.ActionRef) bool {
			return slices.ContainsFunc(refs, func(a workflow.ActionRef) bool { return a.Type == kind && strings.EqualFold(a.Name, name) })
		}
		if used(r.Actions) || slices.ContainsFunc(r.Timed, func(t workflow.TimeTrigger) bool { return used(t.Actions) }) {
			return false, fmt.Errorf("%s is used by workflow rule %s.%s", fullName, s.Object, r.Name)
		}
	}
	if kind == "" {
		exists := p.parent
		*p = workflowPreview{set: workflow.Set{Object: s.Object}}
		return exists, nil
	}
	for n := range s.Updates {
		if kind == "FieldUpdate" && strings.EqualFold(n, name) {
			delete(s.Updates, n)
			return true, nil
		}
	}
	for n := range s.Tasks {
		if kind == "Task" && strings.EqualFold(n, name) {
			delete(s.Tasks, n)
			return true, nil
		}
	}
	for k, a := range s.Others {
		if kind == a.Type && strings.EqualFold(name, a.Name) {
			delete(s.Others, k)
			if kind == "OutboundMessage" {
				maps.DeleteFunc(s.Messages, func(n string, _ workflow.OutboundMessage) bool { return strings.EqualFold(n, name) })
			}
			return true, nil
		}
	}
	return false, nil
}
