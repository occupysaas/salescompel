package metadeploy

import (
	"context"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/validation"
	"slices"
	"strings"
)

func node(name string, kvs ...string) *mdapi.Node {
	n := &mdapi.Node{Name: name}
	for i := 0; i < len(kvs); i += 2 {
		n.Children = append(n.Children, &mdapi.Node{Name: kvs[i], Text: kvs[i+1]})
	}
	return n
}
func remainder(ctx context.Context, tx pgx.Tx, tenant, kind, name string) (*mdapi.Node, error) {
	var raw []byte
	err := tx.QueryRow(ctx, "select xml from sc_setup.metadata_remainders where tenant_id=$1 and type=$2 and full_name=$3", tenant, kind, name).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return mdapi.ParseTree(name, raw)
}

// defaultOwned is mdapi.Merge's liveOwned callback for a field that can carry
// a default formula: the catalog owns defaultValue, so a stale remainder's
// never comes back.
func defaultOwned(p []string) bool { return len(p) == 1 && p[0] == "defaultValue" }

func generate(ctx context.Context, tx pgx.Tx, tenant string, p mdapi.FileProperties, scope selection) ([]byte, error) {
	if p.Type == "Workflow" || workflowTags[p.Type] != "" {
		return workflowContent(ctx, tx, tenant, p, scope)
	}
	if isFlowType(p.Type) {
		return flowContent(ctx, tx, p)
	}
	if p.Type == "EmailTemplate" {
		return emailContent(ctx, tx, tenant, p)
	}
	if isLeadRules(p.Type, p.FullName) {
		return assignmentContent(ctx, tx, tenant, p)
	}
	if credentialType(p.Type) {
		return credentialContent(ctx, tx, tenant, p)
	}
	if p.Type == externalServiceType {
		if content, ok, err := serviceContent(ctx, tx, tenant, p); ok || err != nil {
			return content, err
		}
	}
	var raw []byte
	kinds := []string{p.Type}
	if p.Type == "MatchingRule" || p.Type == "MatchingRules" {
		kinds = matchingTypes // one file per object, under either name
	}
	err := tx.QueryRow(ctx, "select content from sc_setup.metadata_components where tenant_id=$1 and type=any($2) and full_name=$3 order by modified_at desc limit 1", tenant, kinds, p.FullName).Scan(&raw)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if content, ok, e := ruleContent(p.Type, p.FullName, raw); ok || e != nil {
		return content, e
	}
	if err == nil && childTags[p.Type] == "" {
		return raw, nil
	}
	kind, name := p.Type, p.FullName
	if childTags[kind] != "" {
		kind = "CustomObject"
		name, _, _ = strings.Cut(name, ".")
		if p.Type == "ValidationRule" && raw != nil && !scope["CustomObject"][name] {
			return storedRuleMembers(ctx, tx, tenant, name, scope)
		}
		// A child of a stored-whole object (Case, __mdt, custom settings) has no
		// catalog object; return the stored object content as is.
		var stored []byte
		err := tx.QueryRow(ctx, "select content from sc_setup.metadata_components where tenant_id=$1 and type='CustomObject' and full_name=$2", tenant, name).Scan(&stored)
		if err == nil {
			return stored, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
	}
	r, err := remainder(ctx, tx, tenant, kind, name)
	if err != nil {
		return nil, err
	}
	s, err := metadata.LoadSnapshot(ctx, tx, tenant)
	if err != nil {
		return nil, err
	}
	var live *mdapi.Node
	switch kind {
	case "CustomObject":
		live, err = generateObject(ctx, tx, s, name, scope, r)
	case "Layout":
		live, err = generateLayout(ctx, tx, s, name, r)
		r = nil
	case "Profile", "PermissionSet":
		live, err = generatePermissions(ctx, tx, s, p, scope, r)
	default:
		return nil, fmt.Errorf("missing stored component %s", p.FullName)
	}
	if err != nil {
		return nil, err
	}
	return mdapi.Merge(r, live, nil).Marshal(), nil
}
func generateObject(ctx context.Context, tx pgx.Tx, s metadata.Snapshot, name string, scope selection, r *mdapi.Node) (*mdapi.Node, error) {
	o, err := s.Object(name)
	if err != nil {
		return nil, err
	}
	live := node("CustomObject")
	whole := scope["CustomObject"][name]
	if r != nil {
		r.Children = slices.DeleteFunc(r.Children, func(n *mdapi.Node) bool { return n.Name == "validationRules" })
	}
	if r != nil && !whole {
		r.Children = slices.DeleteFunc(r.Children, func(n *mdapi.Node) bool {
			for kind, tag := range childTags {
				if n.Name == tag {
					return !scope[kind][name+"."+n.Value("fullName")]
				}
			}
			return true
		})
	}
	if whole {
		if !o.Standard {
			live = node("CustomObject", "label", o.Label, "pluralLabel", o.PluralLabel)
			if f, err := s.Field(name, "Name"); err == nil {
				live.Children = append(live.Children, node("nameField", "type", string(f.Kind()), "label", f.Label))
			}
		}
		var access string
		err := tx.QueryRow(ctx, "select internal_access from sc_sharing.object_settings where tenant_id=$1 and object_id=$2", s.Tenant, o.ID).Scan(&access)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		if model := map[string]string{"Read": "Read", "Edit": "ReadWrite", "None": "Private"}[access]; model != "" {
			live.Children = append(live.Children, &mdapi.Node{Name: "sharingModel", Text: model})
		}
	}
	for _, f := range o.Fields {
		full := name + "." + f.Name
		if !whole && !scope["CustomField"][full] {
			continue
		}
		if f.Formula != nil {
			continue // returned from its stored definition, below
		}
		n := node("fields", "fullName", f.Name)
		if strings.HasSuffix(f.Name, "__c") {
			rem, err := remainder(ctx, tx, s.Tenant, "CustomField", full)
			if err != nil {
				return nil, err
			}
			if f.Options.Summary != nil {
				live.Children = append(live.Children, mdapi.Merge(rem, rollupNode(f), summaryOwned))
				continue
			}
			typ := string(f.Kind())
			if typ == "Url" {
				typ = "URL"
			}
			if rem != nil && rem.Value("type") != "" {
				typ = rem.Value("type")
			}
			n = node("fields", "fullName", f.Name, "label", f.Label, "type", typ)
			if f.Length > 0 && typ == "Text" {
				n.Children = append(n.Children, &mdapi.Node{Name: "length", Text: fmt.Sprint(f.Length)})
			}
			if len(f.PicklistValues) > 0 {
				vs := node("valueSet")
				def := node("valueSetDefinition")
				for _, v := range f.PicklistValues {
					def.Children = append(def.Children, node("value", "fullName", v.Value, "label", v.Label, "default", fmt.Sprint(v.DefaultValue), "isActive", fmt.Sprint(v.Active)))
				}
				vs.Children = append(vs.Children, def)
				n.Children = append(n.Children, vs)
			}
			if f.DefaultValueFormula != nil {
				n.Children = append(n.Children, &mdapi.Node{Name: "defaultValue", Text: *f.DefaultValueFormula})
			}
			if metadata.DefaultFormulaKind(f.Kind()) {
				n = mdapi.Merge(rem, n, defaultOwned)
			} else {
				n = mdapi.Merge(rem, n, nil)
			}
		}
		live.Children = append(live.Children, n)
	}
	for _, f := range s.Stored {
		full := name + "." + f.Name
		if f.Object != name || (!whole && !scope["CustomField"][full]) {
			continue
		}
		n, err := remainder(ctx, tx, s.Tenant, "CustomField", full)
		if err != nil {
			return nil, err
		}
		if n != nil {
			live.Children = append(live.Children, n)
		}
	}
	rows, err := tx.Query(ctx, "select developer_name,name,coalesce(description,''),is_active from sc_setup.record_types where tenant_id=$1 and sobject_type=$2 order by developer_name", s.Tenant, name)
	if err != nil {
		return nil, err
	}
	type rt struct {
		name, label, desc string
		active            bool
	}
	records, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (rt, error) {
		var v rt
		err := row.Scan(&v.name, &v.label, &v.desc, &v.active)
		return v, err
	})
	if err != nil {
		return nil, err
	}
	for _, v := range records {
		full := name + "." + v.name
		if !whole && !scope["RecordType"][full] {
			continue
		}
		rem, err := remainder(ctx, tx, s.Tenant, "RecordType", full)
		if err != nil {
			return nil, err
		}
		n := node("recordTypes", "fullName", v.name, "label", v.label, "description", v.desc, "active", fmt.Sprint(v.active))
		live.Children = append(live.Children, mdapi.Merge(rem, n, nil))
	}
	rules, err := validation.List(ctx, tx, s.Tenant, name)
	if err != nil {
		return nil, err
	}
	for _, rule := range rules {
		if whole || scope["ValidationRule"][rule.FullName()] {
			live.Children = append(live.Children, ruleNode(rule))
		}
	}
	return live, nil
}
