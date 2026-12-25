package metadeploy

import (
	"context"
	"fmt"
	"github.com/jackc/pgx/v5"
	"maps"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"slices"
	"strings"
)

func generatePermissions(ctx context.Context, tx pgx.Tx, s metadata.Snapshot, p mdapi.FileProperties, scope selection, r *mdapi.Node) (*mdapi.Node, error) {
	live := node(p.Type)
	profile := p.Type == "Profile"
	var id, label, desc string
	var values map[string]any
	query := "select id,label,coalesce(description,''),to_jsonb(ps) from sc_setup.permission_sets ps where tenant_id=$1 and id=$2"
	if profile {
		query = "select id,label,coalesce(description,''),to_jsonb(ps) from sc_setup.permission_sets ps where tenant_id=$1 and profile_id=$2"
	}
	err := tx.QueryRow(ctx, query, s.Tenant, p.ID).Scan(&id, &label, &desc, &values)
	if err != nil {
		return nil, err
	}
	if !profile {
		live = node(p.Type, "label", label)
		if desc != "" {
			live.Children = append(live.Children, &mdapi.Node{Name: "description", Text: desc})
		}
	}
	for _, key := range slices.Sorted(maps.Keys(systemColumns)) {
		live.Children = append(live.Children, node("userPermissions", "name", key, "enabled", fmt.Sprint(values[systemColumns[key]])))
	}
	inScope := func(kind, key string) bool {
		obj, _, _ := strings.Cut(key, ".")
		return scope[kind][key] || ((kind == "CustomField" || kind == "RecordType") && scope["CustomObject"][obj])
	}
	type source struct {
		kind, tag, key, query string
		attrs                 []string
	}
	sources := []source{
		{"CustomObject", "objectPermissions", "object", "select sobject_type,permissions_read,permissions_create,permissions_edit,permissions_delete,permissions_view_all_records,permissions_modify_all_records from sc_setup.object_permissions where tenant_id=$1 and parent_id=$2 order by sobject_type", []string{"allowRead", "allowCreate", "allowEdit", "allowDelete", "viewAllRecords", "modifyAllRecords"}},
		{"CustomField", "fieldPermissions", "field", "select field,permissions_read,permissions_edit from sc_setup.field_permissions where tenant_id=$1 and parent_id=$2 order by field", []string{"readable", "editable"}},
		{"RecordType", "recordTypeVisibilities", "recordType", "select r.sobject_type||'.'||r.developer_name,v.visible,v.is_default from sc_setup.record_type_visibilities v join sc_setup.record_types r on (r.tenant_id,r.id)=(v.tenant_id,v.record_type_id) where v.tenant_id=$1 and v.parent_id=$2 order by 1", []string{"visible", "default"}},
	}
	sources = append(sources, source{"ExternalCredential", accessTag, "externalCredentialPrincipal", `select e.name||'-'||p.name,true,e.name from sc_setup.external_credential_principal_access a
 join sc_setup.external_credential_principals p on (p.tenant_id,p.id)=(a.tenant_id,a.principal_id)
 join sc_setup.external_credentials e on (e.tenant_id,e.id)=(p.tenant_id,p.credential_id)
 where a.tenant_id=$1 and a.permission_set_id=$2 order by (e.name||'-'||p.name) COLLATE "C"`, []string{"enabled"}})
	if profile {
		sources = append(sources, source{"Layout", "layoutAssignments", "layout", `select o.api_name||'-'||l.name from sc_setup.layout_assignments a join sc_setup.layouts l on (l.tenant_id,l.id)=(a.tenant_id,a.layout_id) join sc_catalog.objects o on (o.tenant_id,o.id)=(a.tenant_id,a.object_id) where a.tenant_id=$1 and a.profile_id=(select profile_id from sc_setup.permission_sets where tenant_id=$1 and id=$2) order by 1`, nil})
	}
	for _, src := range sources {
		rows, err := tx.Query(ctx, src.query, s.Tenant, id)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			vals, err := rows.Values()
			if err != nil {
				rows.Close()
				return nil, err
			}
			key := vals[0].(string)
			if src.kind == "Layout" {
				obj, name, _ := strings.Cut(key, "-")
				key = layoutFullName(obj, name)
			}
			scoped := key
			if src.kind == "ExternalCredential" {
				// Principal access is in scope with its External Credential
				// (D104-08), read from its own column, not cut from the key.
				scoped = vals[len(src.attrs)+1].(string)
			}
			if !inScope(src.kind, scoped) {
				continue
			}
			n := node(src.tag, src.key, key)
			for i, k := range src.attrs {
				if k == "default" && !profile {
					continue
				}
				n.Children = append(n.Children, &mdapi.Node{Name: k, Text: fmt.Sprint(vals[i+1])})
			}
			live.Children = append(live.Children, n)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	// Keep unknown references, and keep extra XML on matched live entries.
	if r != nil {
		liveKeys := map[string]bool{}
		for _, src := range sources {
			for _, n := range named(live, src.tag) {
				liveKeys[src.tag+"|"+n.Value(src.key)] = true
			}
			known := map[string]bool{}
			if src.kind == "Layout" || src.kind == "RecordType" {
				all, err := ListMetadata(ctx, tx, s.Tenant, []mdapi.ListQuery{{Type: src.kind}})
				if err != nil {
					return nil, err
				}
				for _, v := range all {
					known[v.FullName] = true
				}
			}
			r.Children = slices.DeleteFunc(r.Children, func(n *mdapi.Node) bool {
				if n.Name != src.tag || src.kind == "Layout" && n.Value("recordType") != "" {
					return false
				}
				key := n.Value(src.key)
				if liveKeys[src.tag+"|"+key] {
					return false
				}
				// Known references come from the live rows. A reference to a
				// custom component that no longer exists is dropped too, as
				// Salesforce does, so the file deploys back; others are kept.
				obj, rest, _ := strings.Cut(key, ".")
				if src.kind == "Layout" {
					obj, rest, _ = splitLayout(key)
				}
				switch src.kind {
				case "ExternalCredential":
					// Entries are never kept in the remainder (D104-08): the
					// table is their only source.
					return true
				case "CustomObject":
					_, err := s.Object(key)
					return err == nil || strings.HasSuffix(key, "__c")
				case "CustomField":
					if _, err := s.Object(obj); err != nil {
						return strings.HasSuffix(obj, "__c")
					}
					_, err := s.Field(obj, rest)
					return err == nil || strings.HasSuffix(rest, "__c")
				default:
					return known[key] || strings.HasSuffix(obj, "__c")
				}
			})
		}
	}
	return live, nil
}
