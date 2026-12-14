package listviews

import (
	"context"

	"salescompel/internal/records"
	"salescompel/internal/search"
)

// Recently used list views (Plan 58, D58-06): one row per user and list
// view in sc_ui.recent_list_views, at most 200 per user and object.

// RecordUse notes that p opened v. It serializes per user and object, as
// recentviews.RecordViews does, so concurrent prunes can't exceed the cap.
func RecordUse(ctx context.Context, db search.DB, p records.Principal, v View) error {
	// Only a user id fits user_id varchar(18); a provisioned-token principal
	// has a longer name and keeps no recent list views, as records.touched.
	if p.User == "" || len(p.User) > 18 {
		return nil
	}
	o, e := object(p, v.Object)
	if e != nil {
		return e
	}
	if _, e = db.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended(json_build_array('list views',$1::text,$2::text,$3::text)::text,0))", p.Tenant, p.User, o.ID); e != nil {
		return e
	}
	if _, e = db.Exec(ctx, `INSERT INTO sc_ui.recent_list_views(tenant_id,user_id,object_id,list_view_id,viewed_at) VALUES($1,$2,$3,$4,clock_timestamp())
		ON CONFLICT(tenant_id,user_id,list_view_id) DO UPDATE SET viewed_at=clock_timestamp()`, p.Tenant, p.User, o.ID, v.ID); e != nil {
		return e
	}
	_, e = db.Exec(ctx, `DELETE FROM sc_ui.recent_list_views WHERE tenant_id=$1 AND user_id=$2 AND object_id=$3
		AND list_view_id IN (SELECT list_view_id FROM sc_ui.recent_list_views
		WHERE tenant_id=$1 AND user_id=$2 AND object_id=$3 ORDER BY viewed_at DESC,list_view_id OFFSET 200)`, p.Tenant, p.User, o.ID)
	return e
}

// Recent lists the object's list views p used, newest first. A view p can no
// longer see is left out.
func Recent(ctx context.Context, db search.DB, p records.Principal, name string) ([]View, error) {
	o, e := object(p, name)
	if e != nil {
		return nil, e
	}
	rows, e := db.Query(ctx, `SELECT `+selection+` FROM sc_ui.list_views l JOIN sc_ui.recent_list_views u ON u.tenant_id=l.tenant_id AND u.list_view_id=l.id
		WHERE l.tenant_id=$1 AND l.object_id=$2 AND u.user_id=$3 AND (l.visibility='Everyone' OR l.owner_user_id=$3) ORDER BY u.viewed_at DESC,l.id`, p.Tenant, o.ID, p.User)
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
