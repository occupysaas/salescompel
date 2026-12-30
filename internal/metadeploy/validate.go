package metadeploy

import (
	"context"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"slices"
	"sort"
	"strings"
)

func (e *Engine) validate(ctx context.Context, j job, a *mdapi.Archive, cs []mdapi.Component, d *mdapi.DeployDetails) ([]operation, error) {
	var ops []operation
	err := pgx.BeginTxFunc(ctx, e.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var err error
		ops, err = e.validateTx(ctx, tx, j, a, cs, d, nil)
		return err
	})
	return ops, err
}

// validateTx validates cs inside tx. When seen is not nil it receives every
// component with its outcome, the children of wholly stored objects included.
// A job without an id (Check) records no progress.
func (e *Engine) validateTx(ctx context.Context, tx pgx.Tx, j job, a *mdapi.Archive, cs []mdapi.Component, d *mdapi.DeployDetails, seen func(Checked)) ([]operation, error) {
	var ops []operation
	// Approval processes name fields and workflow actions: they come after
	// the objects and workflow files of the same deploy (Plan 75).
	cs = slices.Clone(cs)
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].Type != "ApprovalProcess" && cs[j].Type == "ApprovalProcess" })
	err := func() error {
		if _, err := tx.Exec(ctx, "select set_config('salescompel.tenant_id',$1,true)", j.tenant); err != nil {
			return err
		}
		catalog, err := metadata.LoadSnapshot(ctx, tx, j.tenant)
		if err != nil {
			return err
		}
		if seen != nil { // Check, for a dry run.
			if err := AddUncheckedMessages(ctx, tx, &catalog); err != nil {
				return err
			}
		}
		s := &Snapshot{Snapshot: catalog, workflows: map[string]workflowPreview{}, workflowMembers: manifestMembers(a.Manifest), ruleExists: map[string]bool{}, User: j.user, Tx: tx, Files: a.Files, whole: map[string]bool{}, RecordTypes: map[string]string{}, storedElements: map[string][]string{}, deployingFlows: map[string]bool{}, flowDefinitions: map[string]bool{}, computed: map[string]bool{}, creds: &credentialState{keys: e.Keys}, holdOutbound: j.hold}
		for _, c := range cs {
			if c.Type == "Flow" {
				base, _, err := flowName(c.FullName)
				if err != nil {
					return err
				}
				s.deployingFlows[strings.ToLower(base)] = true
			}
			if c.Type == "FlowDefinition" {
				s.flowDefinitions[strings.ToLower(c.FullName)] = true
			}
			if c.Type == "CustomField" && computedNode(c.Node) {
				s.computed[strings.ToLower(c.Parent+"."+c.Node.Value("fullName"))] = true
			}
		}
		rows, err := tx.Query(ctx, "select sobject_type||'.'||developer_name,id from sc_setup.record_types where tenant_id=$1", j.tenant)
		if err != nil {
			return err
		}
		for rows.Next() {
			var name, id string
			if err := rows.Scan(&name, &id); err != nil {
				rows.Close()
				return err
			}
			s.RecordTypes[name] = id
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return err
		}
		last := ""
		visit := func(c mdapi.Component, del bool) error {
			if !del && s.whole[c.Parent] {
				if seen != nil {
					seen(Checked{Component: c, Outcome: OutcomeStored, Messages: info(c)})
				}
				return nil
			}
			if last != c.Type && j.id != "" {
				last = c.Type
				err := e.scoped(ctx, j.tenant, func(t pgx.Tx) error {
					_, err := t.Exec(ctx, "update sc_setup.metadata_jobs set state_detail=$3 where tenant_id=$1 and id=$2", j.tenant, j.id, "Processing Type: "+c.Type)
					return err
				})
				if err != nil {
					return err
				}
			}
			v := appliers[c.Type]
			if del {
				v = validator(destructive)
			} else if v == nil {
				v = StoredApplier()
			}
			ms, step := v.Validate(ctx, s, c)
			ms = s.credentialWarnings(c, ms)
			if len(ms) == 0 {
				ms = []mdapi.DeployMessage{message(c)}
			}
			index := len(d.ComponentSuccesses)
			for _, m := range ms {
				if m.Success {
					d.ComponentSuccesses = append(d.ComponentSuccesses, m)
				} else {
					d.ComponentFailures = append(d.ComponentFailures, m)
				}
			}
			if seen != nil {
				checked := Checked{Component: c, Outcome: outcome(ms), Messages: ms}
				if !del {
					checked.StoredElements = s.storedElements[storedKey(c)]
				}
				if !del && (c.Type == "Flow" || c.Type == "FlowDefinition") {
					if err := s.checkFlowTargets(ctx, &checked); err != nil {
						return err
					}
				}
				if c.Type == "Workflow" {
					checked.Catalog = &s.Snapshot
					preview := s.workflows[strings.ToLower(c.FullName)]
					checked.Workflow, checked.HeldMessages, checked.UnsentMessages = preview.deployed, preview.held, preview.unsent
				}
				seen(checked)
				if !del && c.Type == "CustomObject" && s.whole[c.FullName] {
					embedded(c, seen)
				}
			}
			if step != nil {
				op := operation{c: c, step: step, index: index, deletion: del}
				if !del && c.Type == "Workflow" {
					op.messages = s.workflows[strings.ToLower(c.FullName)].carried
				}
				if !del && c.Type == "CustomObject" && s.whole[c.FullName] {
					_, catalogErr := s.Object(c.FullName)
					op.storedObject = catalogErr != nil
					// Split detached the validation rules. Index the children of the stored wire document.
					op.c.Node, err = mdapi.ParseTree(c.FileName, s.Files[c.FileName])
					if err != nil {
						return err
					}
				}
				if op.storedObject {
					object := op.c
					for _, rule := range named(object.Node, "validationRules") {
						s.ruleExists[strings.ToLower(c.FullName+"."+rule.Value("fullName"))] = true
					}
					op.step = &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
						return storeObjectRules(ctx, tx, j, object, s.Files[c.FileName])
					}}
				}
				if !del && c.Type == "ValidationRule" && missingStandard(s, c.Parent) {
					op.step = &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) { return writeStoredRule(ctx, tx, j, c, false) }}
				}
				if !del && c.Type != "ValidationRule" && c.Type != "Flow" && c.Type != "FlowDefinition" && c.Type != "AssignmentRules" && c.Type != "ApprovalProcess" && c.Type != "EmailTemplate" && c.Type != "EmailFolder" && c.Type != "EmailTemplateFolder" && c.Type != "Workflow" && !contains(territoryTypes, c.Type) && !credentialType(c.Type) && c.Type != externalServiceType && !s.whole[c.FullName] && (appliers[c.Type] != nil || c.Parent != "") {
					if c.Parent == "" && c.Type != "CustomObject" {
						op.xml = withoutPrincipalAccess(c, s.Files[c.FileName])
					} else {
						op.xml = string(c.Node.Marshal())
					}
				}
				if c.Type == "ValidationRule" {
					s.ruleExists[strings.ToLower(c.FullName)] = !del
				}
				ops = append(ops, op)
			}
			return nil
		}
		deletes := func(p *mdapi.Package, path string) error {
			if p != nil {
				// Resolve rule references in this destructive manifest before its actions.
				types := slices.Clone(p.Types)
				sort.SliceStable(types, func(i, j int) bool { return types[i].Name == "WorkflowRule" && types[j].Name != "WorkflowRule" })
				types = destructiveOrder(types)
				for _, typ := range types {
					for _, name := range typ.Members {
						if err := visit(mdapi.Component{Type: typ.Name, FullName: name, FileName: path}, true); err != nil {
							return err
						}
					}
				}
			}
			return nil
		}
		if err := deletes(a.Pre, "destructiveChangesPre.xml"); err != nil {
			return err
		}
		if err := s.planFlows(ctx, cs); err != nil {
			return err
		}
		for _, c := range cs {
			if err := visit(c, false); err != nil {
				return err
			}
		}
		orderLaunches(ops, s.launchDeps)
		path := "destructiveChangesPost.xml"
		if _, ok := a.Files[path]; !ok {
			path = "destructiveChanges.xml"
		}
		return deletes(a.Post, path)
	}()
	return ops, err
}
