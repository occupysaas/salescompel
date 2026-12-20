package metadeploy

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/mdapi"
	"salescompel/internal/workflow"
)

var workflowTags = map[string]string{"WorkflowAlert": "alerts", "WorkflowFieldUpdate": "fieldUpdates", "WorkflowOutboundMessage": "outboundMessages", "WorkflowRule": "rules", "WorkflowTask": "tasks"}

const workflowRoot = `<Workflow xmlns="http://soap.sforce.com/2006/04/metadata">`

func generateWorkflow(ctx context.Context, tx pgx.Tx, tenant, obj string, scope selection) ([]byte, error) {
	rows, err := tx.Query(ctx, `select kind,name,source,active from (
 select kind,name,source,null::boolean active,0 pos from sc_setup.workflow_actions where tenant_id=$1 and lower(sobject_type)=lower($2)
 union all select 'Rule',name,source,active,position from sc_setup.workflow_rules where tenant_id=$1 and lower(sobject_type)=lower($2)
 ) w order by kind collate "C",pos,name collate "C"`, tenant, obj)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var b strings.Builder
	b.WriteString(workflowRoot)
	for rows.Next() {
		var kind, name, source string
		var active *bool
		if err := rows.Scan(&kind, &name, &source, &active); err != nil {
			return nil, err
		}
		if scope != nil && !scope["Workflow"][obj] && !scope["Workflow"+kind][obj+"."+name] {
			continue
		}
		tag := workflowTags["Workflow"+kind]
		if tag == "" {
			tag = map[string]string{"FlowAction": "flowActions", "KnowledgePublish": "knowledgePublishes", "Send": "send", "FlowAutomation": "flowAutomation"}[kind]
		}
		element, err := workflow.RenderElement(source, tag, active)
		if err != nil {
			return nil, fmt.Errorf("render Workflow%s %s.%s: %w", kind, obj, name, err)
		}
		b.WriteString(element)
	}
	b.WriteString("</Workflow>")
	return []byte(b.String()), rows.Err()
}
func refreshWorkflow(ctx context.Context, tx pgx.Tx, tenant, user, obj string) error {
	raw, err := generateWorkflow(ctx, tx, tenant, obj, nil)
	if err != nil {
		return err
	}
	_, _, err = storeBytes(ctx, tx, tenant, user, mdapi.Component{Type: "Workflow", FullName: obj, FileName: "workflows/" + obj + ".workflow"}, raw)
	return err
}
func workflowContent(ctx context.Context, tx pgx.Tx, tenant string, p mdapi.FileProperties, scope selection) ([]byte, error) {
	obj, _, _ := strings.Cut(p.FullName, ".")
	if scope["Workflow"][obj] {
		var raw []byte
		// Backfilled rules start inactive even if the original file says otherwise.
		err := tx.QueryRow(ctx, `select content from sc_setup.metadata_components where tenant_id=$1 and type='Workflow' and full_name=$2 and not exists(select from sc_setup.workflow_rules where tenant_id=$1 and lower(sobject_type)=lower($2) and active<>declared_active)`, tenant, obj).Scan(&raw)
		if err == nil {
			return raw, nil
		}
		if err != pgx.ErrNoRows {
			return nil, err
		}
	}
	return generateWorkflow(ctx, tx, tenant, obj, scope)
}
