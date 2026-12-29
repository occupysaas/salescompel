package listviews

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/contract"
	"salescompel/internal/metadata"
	"salescompel/internal/recentviews"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
	"salescompel/internal/search"
)

const selection = `id,developer_name,label,coalesce(owner_user_id,''),visibility,coalesce(builtin,''),filter_scope,filters,columns,sort_field,sort_direction`

func missing() error { return contract.Problem(404, "NOT_FOUND", "List view not found") }
func denied() error {
	return contract.Problem(403, "INSUFFICIENT_ACCESS_OR_READONLY", "Insufficient access to list view")
}
func object(p records.Principal, name string) (metadata.Object, error) {
	if p.Catalog == nil {
		return metadata.Object{}, missing()
	}
	o, e := p.Catalog.Object(name)
	if e != nil || !o.Searchable || !records.Readable(p, o.Name) {
		return metadata.Object{}, missing()
	}
	return o, nil
}
func scan(row pgx.Row, o metadata.Object) (View, error) {
	v := View{Object: o.Name}
	var filters, columns []byte
	e := row.Scan(&v.ID, &v.DeveloperName, &v.Label, &v.OwnerID, &v.Visibility, &v.Builtin, &v.FilterScope, &filters, &columns, &v.SortField, &v.SortDirection)
	if errors.Is(e, pgx.ErrNoRows) {
		return v, missing()
	}
	if e != nil {
		return v, e
	}
	if e = json.Unmarshal(filters, &v.Filters); e == nil {
		e = json.Unmarshal(columns, &v.Columns)
	}
	return v, e
}
func List(ctx context.Context, db search.DB, p records.Principal, name string) ([]View, error) {
	o, e := object(p, name)
	if e != nil {
		return nil, e
	}
	rows, e := db.Query(ctx, `SELECT `+selection+` FROM sc_ui.list_views WHERE tenant_id=$1 AND object_id=$2 AND (visibility='Everyone' OR owner_user_id=$3) ORDER BY (builtin IS NULL),developer_name,id`, p.Tenant, o.ID, p.User)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []View{}
	for rows.Next() {
		v, e := scan(rows, o)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func Get(ctx context.Context, db search.DB, p records.Principal, name, id string) (View, error) {
	o, e := object(p, name)
	if e != nil {
		return View{}, e
	}
	id, e = recordid.Normalize("00B", id)
	if e != nil {
		return View{}, missing()
	}
	v, e := scan(db.QueryRow(ctx, `SELECT `+selection+` FROM sc_ui.list_views WHERE tenant_id=$1 AND object_id=$2 AND id=$3 AND (visibility='Everyone' OR owner_user_id=$4)`, p.Tenant, o.ID, id, p.User), o)
	return withRecent(ctx, db, p, o, v, e)
}

// RecentName is the API name of the Recent built-in in the UI API.
const RecentName = "__Recent"

// GetByName finds a list view by its developer name, matched exactly with
// case, among the views the caller may see, as Get does by id. RecentName
// names the object's Recent built-in. An unknown name, or the name of another
// user's private view, is missing().
func GetByName(ctx context.Context, db search.DB, p records.Principal, name, apiName string) (View, error) {
	o, e := object(p, name)
	if e != nil {
		return View{}, e
	}
	match, arg := `developer_name=$3`, apiName
	if apiName == RecentName {
		match, arg = `builtin=$3`, "Recent"
	}
	v, e := scan(db.QueryRow(ctx, `SELECT `+selection+` FROM sc_ui.list_views WHERE tenant_id=$1 AND object_id=$2 AND `+match+` AND (visibility='Everyone' OR owner_user_id=$4) ORDER BY id LIMIT 1`, p.Tenant, o.ID, arg, p.User), o)
	return withRecent(ctx, db, p, o, v, e)
}

// withRecent loads the caller's recent ids of the object into the Recent
// built-in, newest first, at most the 200 the store keeps.
func withRecent(ctx context.Context, db search.DB, p records.Principal, o metadata.Object, v View, e error) (View, error) {
	if e != nil || v.Builtin != "Recent" {
		return v, e
	}
	v.RecentIDs, e = recentviews.IDs(ctx, db, p.Tenant, p.User, o.ID, 200)
	return v, e
}

var developerName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,79}$`)

func validateStored(o metadata.Object, v View) error {
	if v.Builtin == "" && (!developerName.MatchString(v.DeveloperName) || strings.TrimSpace(v.Label) == "" || len(v.Label) > 80 || strings.ContainsRune(v.Label, 0)) {
		return integrity("name or label")
	}
	if v.Visibility != "Private" && v.Visibility != "Everyone" {
		return integrity("visibility")
	}
	return Validate(o, v)
}
func storeError(e error) error {
	var pg *pgconn.PgError
	if errors.As(e, &pg) && pg.Code == "23505" {
		return integrity("developer name")
	}
	return e
}
func Create(ctx context.Context, db search.DB, p records.Principal, v View) (string, error) {
	// New caller-created views cannot claim a server-owned builtin identity.
	v.Builtin = ""
	o, e := object(p, v.Object)
	if e != nil {
		return "", e
	}
	if v.Visibility == "" {
		v.Visibility = "Private"
	}
	if v.FilterScope == "" {
		v.FilterScope = "Everything"
	}
	if v.SortDirection == "" {
		v.SortDirection = "ASC"
	}
	if v.SortField == "" && len(v.Columns) > 0 {
		v.SortField = v.Columns[0]
	}
	if v.Visibility == "Everyone" && !p.Perms.System().ManagePublicListViews {
		return "", denied()
	}
	if e = validateStored(o, v); e != nil {
		return "", e
	}
	id, e := recordid.New("00B")
	if e != nil {
		return "", e
	}
	if v.Filters == nil {
		v.Filters = []Filter{}
	}
	filters, _ := json.Marshal(v.Filters)
	columns, _ := json.Marshal(v.Columns)
	_, e = db.Exec(ctx, `INSERT INTO sc_ui.list_views(tenant_id,id,object_id,developer_name,label,owner_user_id,visibility,builtin,filter_scope,filters,columns,sort_field,sort_direction,created_by_id,last_modified_by_id) VALUES($1,$2,$3,$4,$5,$6,$7,NULL,$8,$9,$10,$11,$12,$6,$6)`, p.Tenant, id, o.ID, v.DeveloperName, v.Label, p.User, v.Visibility, v.FilterScope, filters, columns, v.SortField, v.SortDirection)
	return id, storeError(e)
}
func editable(p records.Principal, v View) bool {
	if v.Visibility == "Private" {
		return v.OwnerID == p.User
	}
	return p.Perms.System().ManagePublicListViews
}
func Update(ctx context.Context, db search.DB, p records.Principal, v View) error {
	old, e := Get(ctx, db, p, v.Object, v.ID)
	if e != nil {
		return e
	}
	if !editable(p, old) || ((v.Visibility != old.Visibility) && !p.Perms.System().ManagePublicListViews) {
		return denied()
	}
	if old.Builtin != "" && (old.DeveloperName != v.DeveloperName || old.Label != v.Label || v.Visibility != old.Visibility || v.FilterScope != old.FilterScope) {
		return denied()
	}
	v.Builtin = old.Builtin
	o, _ := object(p, v.Object)
	if e = validateStored(o, v); e != nil {
		return e
	}
	if v.Filters == nil {
		v.Filters = []Filter{}
	}
	filters, _ := json.Marshal(v.Filters)
	columns, _ := json.Marshal(v.Columns)
	_, e = db.Exec(ctx, `UPDATE sc_ui.list_views SET developer_name=$4,label=$5,visibility=$6,filter_scope=$7,filters=$8,columns=$9,sort_field=$10,sort_direction=$11,last_modified_date=now(),last_modified_by_id=$12 WHERE tenant_id=$1 AND object_id=$2 AND id=$3`, p.Tenant, o.ID, old.ID, v.DeveloperName, v.Label, v.Visibility, v.FilterScope, filters, columns, v.SortField, v.SortDirection, p.User)
	return storeError(e)
}
func Delete(ctx context.Context, db search.DB, p records.Principal, name, id string) error {
	v, e := Get(ctx, db, p, name, id)
	if e != nil {
		return e
	}
	if v.Builtin != "" || !editable(p, v) {
		return denied()
	}
	_, e = db.Exec(ctx, `DELETE FROM sc_ui.list_views WHERE tenant_id=$1 AND id=$2`, p.Tenant, v.ID)
	return e
}
