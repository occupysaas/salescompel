package metadeploy

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/contract"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/validation"
	"salescompel/internal/workflow"
	"slices"
	"strings"
)

func destructive(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	if unavailableWorkflowChild(c.Type) {
		return failure(c, unavailableType(c.Type))
	}
	if c.Type == "Workflow" || workflowTags[c.Type] != "" {
		return destructiveWorkflow(ctx, s, c)
	}
	obj, name, _ := strings.Cut(c.FullName, ".")
	o, _ := s.Object(obj)
	var guard func(context.Context, pgx.Tx, *metadata.Snapshot) error
	var remove func(context.Context, pgx.Tx) error
	switch c.Type {
	case "Flow", "FlowDefinition":
		return destructiveFlow(ctx, s, c)
	case "ApprovalProcess":
		return destructiveApproval(ctx, s, c)
	case "MatchingRule", "MatchingRules":
		return destroyMatchingRules(ctx, s, c)
	case "EmailTemplate", "EmailFolder", "EmailTemplateFolder":
		if m, step, ok := destructiveEmail(ctx, s, c); ok {
			return m, step
		}
	case "AssignmentRules":
		if m, step, ok := destructiveAssignment(ctx, s, c); ok {
			return m, step
		}
	case "Territory2Type", "Territory2Model", "Territory2", "Territory2Rule":
		return destructiveTerritory(ctx, s, c)
	case "NamedCredential", "ExternalCredential":
		if m, step, ok := destructiveCredential(ctx, s, c); ok {
			return m, step
		}
	case externalServiceType:
		if m, step, ok := destructiveExternalService(ctx, s, c); ok {
			return m, step
		}
	case "CustomObject":
		if o.Name != "" {
			if o.Standard {
				return failure(c, "only custom objects can be deleted")
			}
			guard = func(ctx context.Context, tx pgx.Tx, snap *metadata.Snapshot) error {
				if err := validation.GuardObjectDelete(ctx, tx, snap, obj); err != nil {
					return err
				}
				return metadata.GuardRollupObjectDelete(*snap, obj)
			}
			if err := guard(ctx, s.Tx, &s.Snapshot); err != nil {
				return failure(c, deleteProblem(err))
			}
			s.Objects = slices.DeleteFunc(s.Objects, func(o metadata.Object) bool { return o.Name == obj })
			// Its workflow rules go with it: an object this deploy recreates
			// starts without them, and without its outbound messages.
			s.workflows[strings.ToLower(obj)] = workflowPreview{set: workflow.Set{Object: obj}}
			s.setMessages(obj, nil)
			for key := range s.RecordTypes {
				if strings.HasPrefix(key, obj+".") {
					delete(s.RecordTypes, key)
				}
			}
			remove = func(ctx context.Context, tx pgx.Tx) error {
				if err := validation.DeleteObjectRules(ctx, tx, s.Tenant, obj); err != nil {
					return err
				}
				return metadata.DeleteObjectTx(ctx, tx, s.Tenant, obj)
			}
		}
	case "CustomField":
		stored := slices.IndexFunc(s.Stored, func(f metadata.StoredField) bool { return f.Object == obj && f.Name == name })
		f, err := s.Field(obj, name)
		if err == nil || stored >= 0 {
			guard = func(ctx context.Context, tx pgx.Tx, snap *metadata.Snapshot) error {
				if err := validation.GuardFieldDelete(ctx, tx, snap, obj, name); err != nil {
					return err
				}
				if err := metadata.GuardTerritoryFieldDelete(ctx, tx, snap.Tenant, obj, name); err != nil {
					return err
				}
				if err := metadata.GuardRuleFieldDelete(ctx, tx, snap.Tenant, obj, name); err != nil {
					return err
				}
				return metadata.GuardRollupFieldDelete(*snap, obj, name)
			}
		}
		formulaField := err == nil && f.Formula != nil && stored >= 0
		if formulaField {
			// A live formula field is a stored definition: there is no column to drop.
			err = errors.New("formula field")
		}
		if err == nil {
			if !strings.HasSuffix(f.Name, "__c") {
				return failure(c, "only custom fields can be deleted")
			}
			if err := guard(ctx, s.Tx, &s.Snapshot); err != nil {
				return failure(c, deleteProblem(err))
			}
			for i := range s.Objects {
				if s.Objects[i].Name == obj {
					s.Objects[i].Fields = slices.DeleteFunc(s.Objects[i].Fields, func(f metadata.Field) bool { return f.Name == name })
				}
			}
			remove = func(ctx context.Context, tx pgx.Tx) error {
				return metadata.DeleteFieldTx(ctx, tx, s.Tenant, obj, name)
			}
		} else if stored >= 0 {
			if err := guard(ctx, s.Tx, &s.Snapshot); err != nil {
				return failure(c, deleteProblem(err))
			}
			s.Stored = slices.Delete(s.Stored, stored, stored+1)
			for i := range s.Objects {
				if formulaField && s.Objects[i].Name == obj {
					s.Objects[i].Fields = slices.DeleteFunc(slices.Clone(s.Objects[i].Fields), func(f metadata.Field) bool { return f.Name == name })
				}
			}
			remove = func(ctx context.Context, tx pgx.Tx) error {
				if formulaField {
					return metadata.DeleteFormulaFieldTx(ctx, tx, s.Tenant, obj, name)
				}
				_, err := tx.Exec(ctx, "delete from sc_catalog.artifacts where tenant_id=$1 and object_id=$2 and api_name=$3 and not active", s.Tenant, o.ID, name)
				return err
			}
		}
	case "ValidationRule":
		exists, known := s.ruleExists[strings.ToLower(c.FullName)]
		if known && !exists {
			return missingComponent(c)
		}
		if known && missingStandard(s, obj) {
			return nil, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
				return writeStoredRule(ctx, tx, job{tenant: s.Tenant, user: s.User}, c, true)
			}}
		}
		if !known {
			_, err := validation.Get(ctx, s.Tx, s.Tenant, c.FullName)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return failure(c, err.Error())
			}
			exists = err == nil
		}
		if exists {
			remove = func(ctx context.Context, tx pgx.Tx) error { return validation.Delete(ctx, tx, s.Tenant, c.FullName) }
		}
	case "RecordType":
		if id, ok := s.RecordTypes[c.FullName]; ok {
			if f, err := s.Field(obj, "RecordTypeId"); err == nil {
				var used bool
				err = s.Tx.QueryRow(ctx, "select exists(select from "+o.TableSQL()+" where tenant_id=$1 and "+pgx.Identifier{f.Column}.Sanitize()+"=$2)", s.Tenant, id).Scan(&used)
				if err != nil {
					return failure(c, err.Error())
				}
				if used {
					return failure(c, "This record type is in use and can't be deleted")
				}
			}
			delete(s.RecordTypes, c.FullName)
			remove = func(ctx context.Context, tx pgx.Tx) error {
				_, err := tx.Exec(ctx, "delete from sc_setup.record_types where tenant_id=$1 and id=$2", s.Tenant, id)
				return err
			}
		}
	}
	if remove == nil {
		if m, step, ok := destructiveSetup(ctx, s, c); ok {
			return m, step
		}
		var exists bool
		err := s.Tx.QueryRow(ctx, "select exists(select from sc_setup.metadata_components where tenant_id=$1 and type=$2 and full_name=$3)", s.Tenant, c.Type, c.FullName).Scan(&exists)
		if err != nil {
			return failure(c, err.Error())
		}
		if !exists {
			return missingComponent(c)
		}
		remove = func(ctx context.Context, tx pgx.Tx) error {
			if c.Type == "ValidationRule" {
				_, _, err := writeStoredRule(ctx, tx, job{tenant: s.Tenant, user: s.User}, c, true)
				return err
			}
			_, err := tx.Exec(ctx, "delete from sc_setup.metadata_components where tenant_id=$1 and type=$2 and full_name=$3", s.Tenant, c.Type, c.FullName)
			return err
		}
	}
	return nil, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		if guard != nil {
			snap, err := metadata.LoadSnapshot(ctx, tx, s.Tenant)
			if err != nil {
				return false, false, err
			}
			if err := guard(ctx, tx, &snap); err != nil {
				return false, false, err
			}
		}
		err := remove(ctx, tx)
		return err == nil, false, err
	}}
}

func deleteProblem(err error) string {
	var api *contract.APIError
	if errors.As(err, &api) {
		return api.Message
	}
	return err.Error()
}

func missingComponent(c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	m := message(c)
	m.ProblemType = "Warning"
	m.Problem = "No " + c.Type + " named: " + c.FullName + " found"
	return []mdapi.DeployMessage{m}, nil
}
