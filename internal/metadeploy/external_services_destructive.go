package metadeploy

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/contract"
	"salescompel/internal/extsvc"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
)

// A registration's delete (spec "Delete") is refused while a stored flow
// version names one of its actions or types (S14), and a Named Credential's
// while a registration names it. A destructive manifest deletes flows, then
// registrations, then Named Credentials, then External Credentials, so one
// manifest can take a registration with everything that depends on it.
// Validate decides from what the deploy knows; each step checks again in the
// apply transaction, which also sees what this deploy wrote.

func serviceInUseText(service, flow string) string {
	return fmt.Sprintf("Cannot delete %s %s: Flow %s uses it.", externalServiceType, service, flow)
}

func namedInUseText(named, service string) string {
	return fmt.Sprintf("Cannot delete NamedCredential %s: %s %s uses it.", named, externalServiceType, service)
}

// destructiveOrder orders a destructive manifest's types: namedBeforeExternal,
// then registrations before the first Named or External Credential, then
// flows before the first of those three and of the Workflow files and outbound
// messages, which a flow can send. Nothing else moves.
func destructiveOrder(types []mdapi.PackageType) []mdapi.PackageType {
	types = namedBeforeExternal(types)
	types = moveBefore(types, externalServiceType, "NamedCredential", "ExternalCredential")
	return moveBefore(types, "Flow", externalServiceType, "NamedCredential", "ExternalCredential", "Workflow", "WorkflowOutboundMessage")
}

// moveBefore moves the entries of type mover that follow the first entry of
// one of the anchors to just before it, in their order. Nothing else moves.
func moveBefore(types []mdapi.PackageType, mover string, anchors ...string) []mdapi.PackageType {
	first := slices.IndexFunc(types, func(t mdapi.PackageType) bool { return slices.Contains(anchors, t.Name) })
	if first < 0 {
		return types
	}
	out := slices.Clone(types[:first])
	for _, t := range types[first:] {
		if t.Name == mover {
			out = append(out, t)
		}
	}
	for _, t := range types[first:] {
		if t.Name != mover {
			out = append(out, t)
		}
	}
	return out
}

// destructiveExternalService deletes a registration. handled is false for a
// name with no row, which takes the stored component path (rows stored
// before Plan 105) and its missing-component warning, as a credential does.
func destructiveExternalService(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step, bool) {
	st, err := s.serviceState(ctx)
	if err != nil {
		m, _ := failure(c, err.Error())
		return m, nil, true
	}
	key := extsvc.FoldName(c.FullName)
	_, deployed := st.deploy[key]
	_, stored := st.stored[key]
	if !deployed && !stored {
		return nil, nil, false
	}
	users, err := s.flowsUsingService(ctx, c.FullName)
	if err != nil {
		m, _ := failure(c, err.Error())
		return m, nil, true
	}
	if len(users) > 0 {
		m, _ := failure(c, serviceInUseText(c.FullName, users[0]))
		return m, nil, true
	}
	// Gone for what follows: the counts and a Named Credential's delete.
	delete(st.stored, key)
	delete(st.deploy, key)
	st.deleted[key] = true
	tenant := s.Tenant
	return nil, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		return applyServiceDelete(ctx, tx, tenant, c)
	}}, true
}

// applyServiceDelete deletes the registration and the bytes stored under its
// name before Plan 105, and bumps both revisions when anything went
// (D105-16). A flow this deploy wrote that uses it refuses the delete.
func applyServiceDelete(ctx context.Context, tx pgx.Tx, tenant string, c mdapi.Component) (bool, bool, error) {
	users, err := storedFlowsUsing(ctx, tx, tenant, c.FullName, nil)
	if err != nil {
		return false, false, err
	}
	if len(users) > 0 {
		return false, false, contract.Invalid("DELETE_FAILED", serviceInUseText(c.FullName, users[0]))
	}
	deleted, err := extsvc.Delete(ctx, tx, tenant, c.FullName)
	if err != nil {
		return false, false, err
	}
	dropped, err := tx.Exec(ctx, "delete from sc_setup.metadata_components where tenant_id=$1 and type=$2 and lower(full_name)=lower($3)", tenant, c.Type, c.FullName)
	if err != nil {
		return false, false, err
	}
	changed := deleted || dropped.RowsAffected() > 0
	if changed {
		if err := metadata.BumpRevisionTx(ctx, tx, tenant); err != nil {
			return false, false, err
		}
		if err := bumpSetupRevision(ctx, tx, tenant); err != nil {
			return false, false, err
		}
	}
	return changed, false, nil
}

// flowsUsingService lists, sorted, the flows whose versions will still use
// the registration name when this deploy reaches its delete: the stored
// versions of flows this deploy does not touch, and the versions validate
// knows of the flows it does (flowState: deleted ones gone, deployed ones in).
func (s *Snapshot) flowsUsingService(ctx context.Context, name string) ([]string, error) {
	names := map[string]string{}
	users, err := storedFlowsUsing(ctx, s.Tx, s.Tenant, name, func(api string) bool {
		key := strings.ToLower(api)
		names[key] = api
		return s.flows[key] != nil
	})
	if err != nil {
		return nil, err
	}
	for key, st := range s.flows {
		for _, content := range st.versions {
			if flowUsesService(content, name) {
				flow := names[key]
				if flow == "" {
					flow = key
				}
				users = append(users, flow)
				break
			}
		}
	}
	slices.Sort(users)
	return slices.Compact(users), nil
}

// storedFlowsUsing lists, in name order, the flows with a stored version
// that uses the registration name; a flow for which skip reports true is
// left out (nil skips none).
func storedFlowsUsing(ctx context.Context, tx pgx.Tx, tenant, name string, skip func(api string) bool) ([]string, error) {
	rows, err := tx.Query(ctx, `select d.api_name,v.content from sc_catalog.flow_definitions d
 join sc_catalog.flow_versions v on (v.tenant_id,v.definition_id)=(d.tenant_id,d.id)
 where d.tenant_id=$1 order by d.api_name COLLATE "C",v.version_number`, tenant)
	if err != nil {
		return nil, err
	}
	var users []string
	var api string
	var content []byte
	_, err = pgx.ForEachRow(rows, []any{&api, &content}, func() error {
		if skip != nil && skip(api) {
			return nil
		}
		if (len(users) == 0 || users[len(users)-1] != api) && flowUsesService(content, name) {
			users = append(users, api)
		}
		return nil
	})
	return users, err
}

// flowUsesService reports a flow version that names one of the
// registration's actions (an actionCalls element of actionType
// externalService whose actionName is <name>.<operation>) or types (an
// apexClass or objectType starting ExternalService__<name>_), in any case.
// A version that can't be read uses it when it holds the name at all: the
// delete is refused rather than guessed. A registration whose name extends
// another's with an underscore shares the type prefix, so such a flow
// protects both (assumed: the names can't tell the two apart).
func flowUsesService(content []byte, name string) bool {
	lower := strings.ToLower(name)
	n, err := mdapi.ParseTree("flow", content)
	if err != nil {
		return bytes.Contains(bytes.ToLower(content), []byte(lower))
	}
	return nodeUsesService(n, lower)
}

func nodeUsesService(n *mdapi.Node, lower string) bool {
	switch n.Name {
	case "actionCalls":
		if strings.EqualFold(strings.TrimSpace(n.Value("actionType")), "externalService") &&
			strings.HasPrefix(strings.ToLower(strings.TrimSpace(n.Value("actionName"))), lower+".") {
			return true
		}
	case "apexClass", "objectType":
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(n.Text)), "externalservice__"+lower+"_") {
			return true
		}
	}
	return slices.ContainsFunc(n.Children, func(c *mdapi.Node) bool { return nodeUsesService(c, lower) })
}

// namedCredentialUsed fails the delete of the Named Credential c while a
// stored registration names it that this deploy neither deletes nor deploys
// again (a redeploy may name another one; the step decides it).
func (s *Snapshot) namedCredentialUsed(ctx context.Context, c mdapi.Component) ([]mdapi.DeployMessage, bool) {
	services, err := extsvc.UsingNamedCredential(ctx, s.Tx, s.Tenant, c.FullName)
	if err != nil {
		m, _ := failure(c, err.Error())
		return m, true
	}
	for _, name := range services {
		if s.serviceStays(extsvc.FoldName(name)) {
			m, _ := failure(c, namedInUseText(c.FullName, name))
			return m, true
		}
	}
	return nil, false
}

// serviceStays reports a stored registration (key: extsvc.FoldName) that
// this deploy neither deletes nor deploys again. Without serviceState the
// deploy has touched no registration.
func (s *Snapshot) serviceStays(key string) bool {
	st := s.services
	if st == nil || st.stored == nil {
		return true
	}
	if _, deployed := st.deploy[key]; deployed {
		return false
	}
	_, stored := st.stored[key]
	return stored
}

// RefuseNamedCredentialInUse is refuseNamedInUse for the Named Credential
// Setup delete, so Setup refuses what a deploy refuses: 400 DELETE_FAILED
// while a registration names named.
func RefuseNamedCredentialInUse(ctx context.Context, tx pgx.Tx, tenant, named string) error {
	return refuseNamedInUse(ctx, tx, tenant, named)
}

// refuseNamedInUse is the step's check of a Named Credential delete: no
// registration in the table, this deploy's included, may name it.
func refuseNamedInUse(ctx context.Context, tx pgx.Tx, tenant, named string) error {
	services, err := extsvc.UsingNamedCredential(ctx, tx, tenant, named)
	if err != nil {
		return err
	}
	if len(services) > 0 {
		return contract.Invalid("DELETE_FAILED", namedInUseText(named, services[0]))
	}
	return nil
}
