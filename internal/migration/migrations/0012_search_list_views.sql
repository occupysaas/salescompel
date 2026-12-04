-- Plan 42: catalog eligibility, public list-view permission and tenant storage.
ALTER TABLE sc_catalog.objects ADD COLUMN searchable boolean NOT NULL DEFAULT false;
ALTER TABLE sc_setup.permission_sets ADD COLUMN permissions_manage_public_list_views boolean NOT NULL DEFAULT false;

CREATE SCHEMA sc_search AUTHORIZATION salescompel_owner;
CREATE SCHEMA sc_ui AUTHORIZATION salescompel_owner;
GRANT USAGE ON SCHEMA sc_search,sc_ui TO salescompel_records;

CREATE TABLE sc_search.field_terms(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 object_id text NOT NULL,
 record_id varchar(18) NOT NULL,
 field_id text NOT NULL,
 field_class text NOT NULL CHECK(field_class IN ('name','email','phone','other')),
 terms tsvector NOT NULL,
 PRIMARY KEY(tenant_id,record_id,field_id)
);
CREATE INDEX field_terms_terms ON sc_search.field_terms USING gin(terms);
CREATE INDEX field_terms_object ON sc_search.field_terms(tenant_id,object_id);
CREATE TABLE sc_search.backfill(
 tenant_id text PRIMARY KEY REFERENCES public.tenants(id) ON DELETE CASCADE,
 completed_at timestamptz NOT NULL
);
CREATE TABLE sc_ui.list_views(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 id varchar(18) NOT NULL CHECK(length(id)=18 AND left(id,3)='00B'),
 object_id text NOT NULL,
 developer_name text NOT NULL,
 label text NOT NULL,
 owner_user_id varchar(18),
 visibility text NOT NULL CHECK(visibility IN ('Private','Everyone')),
 builtin text CHECK(builtin IN ('All','Mine','Recent')),
 filter_scope text NOT NULL CHECK(filter_scope IN ('Everything','Mine')),
 filters jsonb NOT NULL,
 columns jsonb NOT NULL,
 sort_field text NOT NULL,
 sort_direction text NOT NULL CHECK(sort_direction IN ('ASC','DESC')),
 created_date timestamptz NOT NULL DEFAULT now(),
 created_by_id varchar(18),
 last_modified_date timestamptz NOT NULL DEFAULT now(),
 last_modified_by_id varchar(18),
 PRIMARY KEY(tenant_id,id),
 UNIQUE(tenant_id,object_id,developer_name)
);
CREATE TABLE sc_ui.recent_views(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 user_id varchar(18) NOT NULL,
 object_id text NOT NULL,
 record_id varchar(18) NOT NULL,
 viewed_at timestamptz NOT NULL,
 PRIMARY KEY(tenant_id,user_id,record_id)
);
CREATE INDEX recent_views_user_object ON sc_ui.recent_views(tenant_id,user_id,object_id,viewed_at DESC);

DO $$
DECLARE r text; tid text;
BEGIN
 FOREACH r IN ARRAY ARRAY['sc_search.field_terms','sc_search.backfill','sc_ui.list_views','sc_ui.recent_views'] LOOP
  EXECUTE 'ALTER TABLE '||r||' OWNER TO salescompel_owner';
  EXECUTE 'ALTER TABLE '||r||' ENABLE ROW LEVEL SECURITY';
  EXECUTE 'ALTER TABLE '||r||' FORCE ROW LEVEL SECURITY';
  EXECUTE 'CREATE POLICY tenant_isolation ON '||r||' USING(tenant_id=nullif(current_setting(''salescompel.tenant_id'',true),'''')) WITH CHECK(tenant_id=nullif(current_setting(''salescompel.tenant_id'',true),''''))';
  EXECUTE 'GRANT SELECT,INSERT,UPDATE,DELETE ON '||r||' TO salescompel_records';
 END LOOP;
 FOR tid IN SELECT id FROM public.tenants ORDER BY id LOOP
  PERFORM set_config('salescompel.tenant_id',tid,true);
  UPDATE sc_catalog.objects SET searchable=(NOT standard OR api_name IN ('Account','Contact','Opportunity')) WHERE tenant_id=tid;
  UPDATE sc_setup.permission_sets s SET permissions_manage_public_list_views=true
   FROM sc_setup.profiles p WHERE p.tenant_id=tid AND s.tenant_id=p.tenant_id
   AND s.id=p.permission_set_id AND s.profile_id=p.id AND s.is_owned_by_profile AND p.name='System Administrator';

  -- Frozen Checkbox definition from migration 0007, retaining the Profile
  -- read-only and PermissionSet writable flags and appending the new field.
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal)
   SELECT md5('field:'||tid||':'||o.api_name||':PermissionsManagePublicListViews'),tid,o.id,
    'PermissionsManagePublicListViews','permissions_manage_public_list_views',
    jsonb_set(jsonb_set(f.definition,'{field,name}','"PermissionsManagePublicListViews"'::jsonb),'{field,label}','"Manage Public List Views"'::jsonb),
    (SELECT max(ordinal)+1 FROM sc_catalog.fields WHERE tenant_id=tid AND object_id=o.id)
   FROM sc_catalog.objects o JOIN sc_catalog.fields f ON f.tenant_id=o.tenant_id AND f.object_id=o.id AND f.api_name='PermissionsManageUsers'
   WHERE o.tenant_id=tid AND o.api_name IN ('Profile','PermissionSet');
 END LOOP;
END $$;
