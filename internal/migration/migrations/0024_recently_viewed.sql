-- Plan 58. Recently used list views (docs/compat/plan-58-recently-viewed.md,
-- D58-06): one row per user and list view, pruned to 200 per user and object
-- by internal/listviews/recent.go. LastViewedDate, LastReferencedDate and
-- RecentlyViewed need no storage: they read sc_ui.recent_views (migration 12).
CREATE TABLE sc_ui.recent_list_views(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 user_id varchar(18) NOT NULL,
 object_id text NOT NULL,
 list_view_id varchar(18) NOT NULL,
 viewed_at timestamptz NOT NULL,
 PRIMARY KEY(tenant_id,user_id,list_view_id),
 FOREIGN KEY(tenant_id,list_view_id) REFERENCES sc_ui.list_views(tenant_id,id) ON DELETE CASCADE
);
CREATE INDEX recent_list_views_user_object ON sc_ui.recent_list_views(tenant_id,user_id,object_id,viewed_at DESC);
CREATE INDEX recent_list_views_view ON sc_ui.recent_list_views(tenant_id,list_view_id);
ALTER TABLE sc_ui.recent_list_views OWNER TO salescompel_owner;
ALTER TABLE sc_ui.recent_list_views ENABLE ROW LEVEL SECURITY;
ALTER TABLE sc_ui.recent_list_views FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sc_ui.recent_list_views USING(tenant_id=nullif(current_setting('salescompel.tenant_id',true),'')) WITH CHECK(tenant_id=nullif(current_setting('salescompel.tenant_id',true),''));
GRANT SELECT,INSERT,UPDATE,DELETE ON sc_ui.recent_list_views TO salescompel_records;
