package metadeploy

import (
	"context"
	"salescompel/internal/mdapi"
	"sort"
	"strings"
	"time"
)

func ListMetadata(ctx context.Context, q Querier, tenant string, qs []mdapi.ListQuery) ([]mdapi.FileProperties, error) {
	var result []mdapi.FileProperties
	for _, req := range qs {
		kind := req.Type
		byName := map[string]mdapi.FileProperties{}
		propertyQuery := "select full_name,path,modified_by,modified_at from sc_setup.metadata_components where tenant_id=$1 and type=$2"
		args := []any{tenant, kind}
		if kind == "ValidationRule" {
			propertyQuery = "select object||'.'||name,'objects/'||object||'.object',modified_by,modified_at from sc_catalog.validation_rules where tenant_id=$1"
			args = args[:1]
		}
		rows, err := q.Query(ctx, propertyQuery, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			v := mdapi.FileProperties{Type: kind}
			var date time.Time
			if err := rows.Scan(&v.FullName, &v.FileName, &v.LastModifiedByID, &date); err != nil {
				rows.Close()
				return nil, err
			}
			v.LastModifiedDate = date.UTC().Format(time.RFC3339Nano)
			v.CreatedDate = v.LastModifiedDate
			v.CreatedByID = v.LastModifiedByID
			byName[v.FullName] = v
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		query := map[string]string{
			"CustomObject":  "select api_name,case when standard then '' else id end from sc_catalog.objects where tenant_id=$1",
			"CustomField":   `select o.api_name||'.'||f.api_name,f.id from sc_catalog.fields f join sc_catalog.objects o on (o.tenant_id,o.id)=(f.tenant_id,f.object_id) where f.tenant_id=$1 and right(f.api_name,3)='__c' union all select o.api_name||'.'||a.api_name,a.id from sc_catalog.artifacts a join sc_catalog.objects o on (o.tenant_id,o.id)=(a.tenant_id,a.object_id) where a.tenant_id=$1 and not a.active`,
			"RecordType":    "select sobject_type||'.'||developer_name,id from sc_setup.record_types where tenant_id=$1",
			"PermissionSet": "select name,id from sc_setup.permission_sets where tenant_id=$1 and not is_owned_by_profile",
			"Profile":       "select name,id from sc_setup.profiles where tenant_id=$1",
			"Layout":        "select o.api_name||'-'||l.name,l.id from sc_setup.layouts l join sc_catalog.objects o on (o.tenant_id,o.id)=(l.tenant_id,l.object_id) where l.tenant_id=$1",
		}[kind]
		if query != "" {
			rows, err = q.Query(ctx, query, tenant)
			if err != nil {
				return nil, err
			}
			for rows.Next() {
				p := mdapi.FileProperties{Type: kind}
				if err := rows.Scan(&p.FullName, &p.ID); err != nil {
					rows.Close()
					return nil, err
				}
				if kind == "Profile" {
					p.FullName = profileFullName(p.FullName)
				}
				if kind == "Layout" {
					obj, name, _ := strings.Cut(p.FullName, "-")
					p.FullName = layoutFullName(obj, name)
				}
				d := baseTypes[kind]
				base := p.FullName
				if childTags[kind] != "" {
					base, _, _ = strings.Cut(base, ".")
					d = baseTypes["CustomObject"]
				}
				p.FileName = d[0] + "/" + base + "." + d[1]
				if kind == "CustomObject" && p.ID == "" {
					p.CreatedDate = "1970-01-01T00:00:00.000Z"
					p.LastModifiedDate = p.CreatedDate
				}
				byName[p.FullName] = p
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return nil, err
			}
		}
		var items []mdapi.FileProperties
		for _, p := range byName {
			if req.Folder == "" || strings.HasPrefix(p.FullName, req.Folder+"/") {
				items = append(items, p)
			}
		}
		sort.Slice(items, func(i, j int) bool { return items[i].FullName < items[j].FullName })
		result = append(result, items...)
	}
	return result, nil
}
