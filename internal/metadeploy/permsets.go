package metadeploy

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/layout"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
	"slices"
	"strings"
)

var systemColumns = map[string]string{"ModifyAllData": "permissions_modify_all_data", "ViewAllData": "permissions_view_all_data", "ApiEnabled": "permissions_api_enabled", "ManageUsers": "permissions_manage_users", "ManagePublicListViews": "permissions_manage_public_list_views", "ConvertLeads": "permissions_convert_leads", "RunReports": "permissions_run_reports", "CreateCustomizeReports": "permissions_create_customize_reports", "CreateCustomizeDashboards": "permissions_create_customize_dashboards", "ManageReportsInPubFolders": "permissions_manage_reports_in_pub_folders", "ManageDashbdsInPubFolders": "permissions_manage_dashbds_in_pub_folders", "EmailSingle": "permissions_email_single"}

func permissionEntry(ctx context.Context, s *Snapshot, n *mdapi.Node, profile bool, defaults map[string]bool) (permissionWrite, bool, error) {
	yes := func(k string) bool { return n.Value(k) == "true" }
	var query string
	var args []any
	switch n.Name {
	case "label", "description", "userPermissions":
		column := n.Name
		var value any = n.Text
		if column == "userPermissions" {
			column = systemColumns[n.Value("name")]
			if column == "" {
				return nil, true, nil
			}
			value = yes("enabled")
		}
		if profile && n.Name != "userPermissions" {
			return nil, true, nil
		}
		current := column
		if column == "description" {
			current = "coalesce(description,'')"
		}
		query = "update sc_setup.permission_sets set " + column + "=$3 where tenant_id=$1 and id=$2 and " + current + " is distinct from $3"
		args = []any{value}
	case "fieldPermissions", "objectPermissions":
		field := n.Name == "fieldPermissions"
		obj := n.Value("object")
		if field {
			obj, _, _ = strings.Cut(n.Value("field"), ".")
		}
		// The flow views are read-only and their access ignores grants
		// (policy.Object), so a grant on one is skipped, not stored.
		if _, err := s.Object(obj); err != nil || metadata.IsFlowView(obj) {
			if strings.HasSuffix(obj, "__c") {
				return nil, false, missing("object", "CustomObject", obj)
			}
			return nil, true, nil
		}
		prefix := "110"
		if field {
			full := n.Value("field")
			_, name, _ := strings.Cut(full, ".")
			if _, err := s.Field(obj, name); err != nil {
				if slices.ContainsFunc(s.Stored, func(f metadata.StoredField) bool { return f.Object == obj && f.Name == name }) {
					return nil, true, nil // the field has no values to grant
				}
				if strings.HasSuffix(name, "__c") {
					return nil, false, missing("field", "CustomField", full)
				}
				return nil, true, nil
			}
			prefix = "01k"
			query = `insert into sc_setup.field_permissions(tenant_id,parent_id,id,sobject_type,field,permissions_read,permissions_edit) values($1,$2,$3,$4,$5,$6,$7) on conflict(tenant_id,parent_id,field) do update set permissions_read=$6,permissions_edit=$7 where (field_permissions.permissions_read,field_permissions.permissions_edit) is distinct from ($6,$7)`
			args = []any{obj, full, yes("readable"), yes("editable")}
		} else {
			query = `insert into sc_setup.object_permissions(tenant_id,parent_id,id,sobject_type,permissions_read,permissions_create,permissions_edit,permissions_delete,permissions_view_all_records,permissions_modify_all_records) values($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) on conflict(tenant_id,parent_id,sobject_type) do update set (permissions_read,permissions_create,permissions_edit,permissions_delete,permissions_view_all_records,permissions_modify_all_records)=($5,$6,$7,$8,$9,$10) where (object_permissions.permissions_read,object_permissions.permissions_create,object_permissions.permissions_edit,object_permissions.permissions_delete,object_permissions.permissions_view_all_records,object_permissions.permissions_modify_all_records) is distinct from ($5,$6,$7,$8,$9,$10)`
			args = []any{obj, yes("allowRead"), yes("allowCreate"), yes("allowEdit"), yes("allowDelete"), yes("viewAllRecords"), yes("modifyAllRecords")}
		}
		id, err := recordid.New(prefix)
		if err != nil {
			return nil, false, err
		}
		args = append([]any{id}, args...)
	case "recordTypeVisibilities":
		full := n.Value("recordType")
		obj, _, _ := strings.Cut(full, ".")
		def := profile && yes("default")
		if def {
			if defaults[obj] {
				return nil, false, errors.New("Only one default record type is allowed per object")
			}
			defaults[obj] = true
		}
		id := s.RecordTypes[full]
		if id == "" {
			if strings.HasSuffix(obj, "__c") {
				return nil, false, missing("recordType", "RecordType", full)
			}
			return nil, true, nil
		}
		return func(ctx context.Context, tx pgx.Tx, p permissionTarget) (bool, error) {
			if def {
				if _, err := tx.Exec(ctx, "update sc_setup.record_type_visibilities set is_default=false where tenant_id=$1 and parent_id=$2 and sobject_type=$3 and record_type_id<>$4 and is_default", p.tenant, p.set, obj, id); err != nil {
					return false, err
				}
			}
			tag, err := tx.Exec(ctx, `insert into sc_setup.record_type_visibilities values($1,$2,$3,$4,$5,$6) on conflict(tenant_id,parent_id,record_type_id) do update set visible=$5,is_default=$6 where (record_type_visibilities.visible,record_type_visibilities.is_default) is distinct from ($5,$6)`, p.tenant, p.set, id, obj, yes("visible"), def)
			return tag.RowsAffected() > 0, err
		}, false, nil
	case "layoutAssignments":
		if !profile || n.Value("recordType") != "" {
			return nil, true, nil
		}
		full := n.Value("layout")
		obj, name, _ := splitLayout(full)
		var exists bool
		if err := s.Tx.QueryRow(ctx, "select exists(select from sc_setup.layouts l join sc_catalog.objects o on (o.tenant_id,o.id)=(l.tenant_id,l.object_id) where l.tenant_id=$1 and o.api_name=$2 and l.name=$3)", s.Tenant, obj, name).Scan(&exists); err != nil {
			return nil, false, err
		}
		if !exists && !s.layouts[full] {
			if strings.HasSuffix(obj, "__c") {
				return nil, false, missing("layout", "Layout", full)
			}
			return nil, true, nil
		}
		return func(ctx context.Context, tx pgx.Tx, p permissionTarget) (bool, error) {
			var same bool
			err := tx.QueryRow(ctx, `select exists(select from sc_setup.layout_assignments a join sc_setup.layouts l on (l.tenant_id,l.id)=(a.tenant_id,a.layout_id) join sc_catalog.objects o on (o.tenant_id,o.id)=(l.tenant_id,l.object_id) where a.tenant_id=$1 and a.profile_id=$2 and o.api_name=$3 and l.name=$4)`, p.tenant, p.profile, obj, name).Scan(&same)
			if same || err != nil {
				return false, err
			}
			return true, layout.AssignTx(ctx, tx, p.tenant, obj, p.profile, name)
		}, false, nil
	case accessTag:
		return principalAccess(ctx, s, n)
	default:
		return nil, true, nil
	}
	return func(ctx context.Context, tx pgx.Tx, p permissionTarget) (bool, error) {
		tag, err := tx.Exec(ctx, query, append([]any{p.tenant, p.set}, args...)...)
		return tag.RowsAffected() > 0, err
	}, false, nil
}
