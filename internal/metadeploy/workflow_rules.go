package metadeploy

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/workflow"
)

func workflowRules(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	obj, err := s.Object(c.FullName)
	if err != nil {
		return stored(ctx, s, c)
	}
	raw := s.Files[c.FileName]
	if names := s.workflowMembers["Workflow"]; !names["*"] && !names[c.FullName] {
		var b strings.Builder
		b.WriteString(workflowRoot)
		err := workflow.Elements(raw, func(tag, name, source string) error {
			for kind, t := range workflowTags {
				if t == tag {
					members := s.workflowMembers[kind]
					if members["*"] || members[c.FullName+".*"] || members[c.FullName+"."+name] {
						b.WriteString(source)
					}
					break
				}
			}
			return nil
		})
		if err != nil {
			return failure(c, err.Error())
		}
		b.WriteString("</Workflow>")
		raw = []byte(b.String())
	}
	file, err := workflow.Parse(obj.Name, raw)
	if err != nil {
		return failure(c, err.Error())
	}
	old, err := workflow.Load(ctx, s.Tx, obj.Name)
	if err != nil {
		return failure(c, err.Error())
	}
	set, _ := workflow.Merged(old, file)
	included := map[string]bool{}
	for _, r := range file.Rules {
		included[r.Name] = true
	}
	active := map[string]bool{}
	storedInactive := false
	var msgs []mdapi.DeployMessage
	for _, r := range set.Rules {
		declared := included[r.Name]
		if !declared && !r.Active {
			continue
		}
		report, hard := checkWorkflow(&s.Snapshot, set, r)
		if declared {
			if hard != "" {
				return failure(c, hard)
			}
			if !r.DeclaredActive {
				continue
			}
			active[r.Name] = report.Runs
			if !report.Runs {
				storedInactive = true
				msgs = append(msgs, warning(c, fmt.Sprintf("Workflow rule %s was stored inactive: %s", r.Name, workflowReasons(report.Reasons))))
			}
		}
		for _, m := range report.Missing {
			msgs = append(msgs, warning(c, fmt.Sprintf("Workflow rule %s: %s", r.Name, workflowReasons([]WorkflowReason{m}))))
		}
	}
	// An action can be deployed ahead of the first rule that uses it.
	// Salesforce rejects invalid targets and currency literals on that deploy too.
	for _, name := range slices.Sorted(maps.Keys(file.Updates)) {
		_, msg, hard := workflowUpdate(&s.Snapshot, obj, file.Updates[name])
		if hard {
			return failure(c, msg)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(file.Tasks)) {
		if msg := workflowOffsetError(&s.Snapshot, obj.Name, file.Tasks[name].OffsetField); msg != "" {
			return failure(c, msg)
		}
	}
	if storedInactive {
		msgs = append(info(c), msgs...)
	} else if len(msgs) > 0 {
		msgs = append([]mdapi.DeployMessage{message(c)}, msgs...)
	}
	return msgs, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		before, err := workflow.Load(ctx, tx, obj.Name)
		if err != nil {
			return false, false, err
		}
		c.FullName = obj.Name
		c.FileName = "workflows/" + obj.Name + ".workflow"
		tag, err := tx.Exec(ctx, "delete from sc_setup.metadata_components where tenant_id=$1 and type=$2 and lower(full_name)=lower($3) and full_name<>$3", s.Tenant, c.Type, c.FullName)
		if err != nil {
			return false, false, err
		}
		if err = workflow.Merge(ctx, tx, file, s.User); err != nil {
			return false, false, err
		}
		after, err := workflow.Load(ctx, tx, obj.Name)
		if err != nil {
			return false, false, err
		}
		for i, r := range after.Rules {
			if active[r.Name] {
				if err = workflow.SetActive(ctx, tx, r.ID, true); err != nil {
					return false, false, err
				}
				after.Rules[i].Active = true
			}
		}
		if storedInactive || len(after.Rules) != len(file.Rules) || len(after.Updates) != len(file.Updates) || len(after.Tasks) != len(file.Tasks) || len(after.Others) != len(file.Others) {
			raw, err = generateWorkflow(ctx, tx, s.Tenant, obj.Name, nil)
			if err != nil {
				return false, false, err
			}
		}
		changed, created, err := storeBytes(ctx, tx, s.Tenant, s.User, c, raw)
		if err != nil {
			return false, false, err
		}
		return changed || tag.RowsAffected() > 0 || !reflect.DeepEqual(before, after), created, nil
	}}
}

func workflowReasons(rs []WorkflowReason) string {
	texts := make([]string, 0, len(rs))
	for _, r := range rs {
		text := r.Message
		if r.Action != "" {
			text = r.Action + ": " + text
		}
		texts = append(texts, text+" ("+r.Code+")")
	}
	return strings.Join(texts, "; ")
}

func recheckWorkflow(ctx context.Context, tx pgx.Tx, tenant string) error {
	rows, err := tx.Query(ctx, "select distinct sobject_type from sc_setup.workflow_rules where tenant_id=$1 and active order by sobject_type", tenant)
	if err != nil {
		return err
	}
	objects, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(objects) == 0 {
		return err
	}
	snap, err := metadata.LoadSnapshot(ctx, tx, tenant)
	if err != nil {
		return err
	}
	for _, obj := range objects {
		set, err := workflow.Load(ctx, tx, obj)
		if err != nil {
			return err
		}
		for _, r := range set.Rules {
			if r.Active {
				report := CheckWorkflowRule(&snap, set, r)
				if !report.Runs {
					return fmt.Errorf("the active workflow rule %s.%s would no longer run after this deploy: %s", obj, r.Name, workflowReasons(report.Reasons))
				}
			}
		}
	}
	return nil
}
