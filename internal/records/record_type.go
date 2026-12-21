package records

import (
	"context"
	"fmt"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"slices"
)

func customRecordTypes(ctx context.Context, q policy.Querier, p Principal, object string) ([]metadata.RecordTypeInfo, error) {
	arg := p.User
	sets := `
 SELECT p.permission_set_id AS id,true AS profile FROM sc_setup.users u
 JOIN sc_setup.profiles p ON p.tenant_id=u.tenant_id AND p.id=u.profile_id
 WHERE u.tenant_id=$1 AND u.id=$2
 UNION ALL SELECT permission_set_id,false FROM sc_setup.permission_set_assignments WHERE tenant_id=$1 AND assignee_id=$2
 `
	if p.Role != "" {
		profile, err := policy.ProvisionedProfile(p.Role)
		if err != nil {
			return nil, err
		}
		arg = profile
		sets = `SELECT permission_set_id AS id,true AS profile FROM sc_setup.profiles WHERE tenant_id=$1 AND name=$2`
	}
	rows, e := q.Query(ctx, `WITH sets AS (`+sets+`), flags AS (
 SELECT v.record_type_id,bool_or(v.visible) AS available,bool_or(s.profile AND v.visible AND v.is_default) AS def
 FROM sc_setup.record_type_visibilities v JOIN sets s ON s.id=v.parent_id
 WHERE v.tenant_id=$1 AND v.sobject_type=$3 GROUP BY v.record_type_id
 )
 SELECT r.id,r.name,r.developer_name,r.is_person_type,r.is_active,r.is_active AND coalesce(f.available,false),r.is_active AND coalesce(f.def,false)
 FROM sc_setup.record_types r LEFT JOIN flags f ON f.record_type_id=r.id
 WHERE r.tenant_id=$1 AND r.sobject_type=$3 ORDER BY r.developer_name`, p.Tenant, arg, object)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var infos []metadata.RecordTypeInfo
	for rows.Next() {
		var i metadata.RecordTypeInfo
		if e := rows.Scan(&i.RecordTypeID, &i.Name, &i.DeveloperName, &i.Person, &i.Active, &i.Available, &i.Default); e != nil {
			return nil, e
		}
		infos = append(infos, i)
	}
	return infos, rows.Err()
}

func RecordTypeInfos(ctx context.Context, q policy.Querier, p Principal, object string) ([]metadata.RecordTypeInfo, error) {
	custom, err := customRecordTypes(ctx, q, p, object)
	if err != nil {
		return nil, err
	}
	infos := []metadata.RecordTypeInfo{{RecordTypeID: metadata.MasterRecordTypeID, Name: "Master", DeveloperName: "Master", Master: true, Active: true, Available: true, Default: true}}
	for _, i := range custom {
		if i.Available {
			infos[0].Available = false
		}
		if i.Default {
			infos[0].Default = false
		}
	}
	infos = append(infos, custom...)
	for n := range infos {
		infos[n].URLs = map[string]string{"layout": "/services/data/v65.0/sobjects/" + object + "/describe/layouts/" + infos[n].RecordTypeID}
	}
	return infos, nil
}

func AvailableRecordTypes(ctx context.Context, q policy.Querier, tenant, user, object string) (ids []string, defaultID string, err error) {
	return availableForPrincipal(ctx, q, Principal{Tenant: tenant, User: user}, object)
}

func availableForPrincipal(ctx context.Context, q policy.Querier, p Principal, object string) (ids []string, defaultID string, err error) {
	infos, err := customRecordTypes(ctx, q, p, object)
	if err != nil {
		return nil, "", err
	}
	for _, i := range infos {
		if i.Available {
			ids = append(ids, i.RecordTypeID)
		}
		if i.Default {
			defaultID = i.RecordTypeID
		}
	}
	return ids, defaultID, nil
}

func applyRecordType(ctx context.Context, db database, p Principal, object string, data map[string]any, create bool) error {
	if _, e := p.Catalog.Field(object, "RecordTypeId"); e != nil {
		return nil
	}
	value := data["RecordTypeId"]
	if value == nil && !create {
		return nil
	}
	ids, def, e := availableForPrincipal(ctx, db, p, object)
	if e != nil {
		return e
	}
	if value == nil {
		if def != "" {
			data["RecordTypeId"] = def
		}
		return nil
	}
	if raw, ok := value.(string); ok {
		if id, e := normalizeID(p, "RecordType", raw); e == nil && slices.Contains(ids, id) {
			data["RecordTypeId"] = id
			return nil
		}
	}
	return fieldProblem("INVALID_CROSS_REFERENCE_KEY", fmt.Sprintf("Record Type ID: this ID value isn't valid for the user: %v", value), "RecordTypeId")
}
