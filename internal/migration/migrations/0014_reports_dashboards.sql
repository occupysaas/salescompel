-- Plan 43: tenant-scoped report/dashboard definitions and system permissions.
ALTER TABLE sc_setup.permission_sets
 ADD COLUMN permissions_run_reports boolean NOT NULL DEFAULT false,
 ADD COLUMN permissions_create_customize_reports boolean NOT NULL DEFAULT false,
 ADD COLUMN permissions_create_customize_dashboards boolean NOT NULL DEFAULT false,
 ADD COLUMN permissions_manage_reports_in_pub_folders boolean NOT NULL DEFAULT false,
 ADD COLUMN permissions_manage_dashbds_in_pub_folders boolean NOT NULL DEFAULT false;

CREATE TABLE sc_ui.reports(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 id varchar(18) NOT NULL CHECK(length(id)=18 AND left(id,3)='00O'),
 developer_name text NOT NULL,
 label text NOT NULL,
 description text NOT NULL DEFAULT '',
 object_id text NOT NULL,
 format text NOT NULL CHECK(format IN ('Tabular','Summary')),
 definition jsonb NOT NULL,
 folder text NOT NULL CHECK(folder IN ('Private','Public')),
 owner_user_id varchar(18) NOT NULL,
 created_by_id varchar(18),
 created_date timestamptz NOT NULL DEFAULT now(),
 last_modified_by_id varchar(18),
 last_modified_date timestamptz NOT NULL DEFAULT now(),
 last_run_date timestamptz,
 PRIMARY KEY(tenant_id,id),
 UNIQUE(tenant_id,developer_name)
);
CREATE TABLE sc_ui.dashboards(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 id varchar(18) NOT NULL CHECK(length(id)=18 AND left(id,3)='01Z'),
 developer_name text NOT NULL,
 label text NOT NULL,
 description text NOT NULL DEFAULT '',
 components jsonb NOT NULL,
 folder text NOT NULL CHECK(folder IN ('Private','Public')),
 owner_user_id varchar(18) NOT NULL,
 created_by_id varchar(18),
 created_date timestamptz NOT NULL DEFAULT now(),
 last_modified_by_id varchar(18),
 last_modified_date timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(tenant_id,id),
 UNIQUE(tenant_id,developer_name)
);
-- Deliberately no report FK: deleted reports leave dashboard placeholders.
CREATE TABLE sc_ui.dashboard_reports(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 dashboard_id varchar(18) NOT NULL,
 report_id varchar(18) NOT NULL,
 PRIMARY KEY(tenant_id,dashboard_id,report_id)
);
CREATE INDEX dashboard_reports_report ON sc_ui.dashboard_reports(tenant_id,report_id);
CREATE TABLE sc_ui.report_objects(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 report_id varchar(18) NOT NULL,
 object_id text NOT NULL,
 PRIMARY KEY(tenant_id,report_id,object_id)
);
CREATE INDEX report_objects_object ON sc_ui.report_objects(tenant_id,object_id);

DO $$
DECLARE r text; tid text; perm record;
BEGIN
 FOREACH r IN ARRAY ARRAY['sc_ui.reports','sc_ui.dashboards','sc_ui.dashboard_reports','sc_ui.report_objects'] LOOP
  EXECUTE 'ALTER TABLE '||r||' OWNER TO salescompel_owner';
  EXECUTE 'ALTER TABLE '||r||' ENABLE ROW LEVEL SECURITY';
  EXECUTE 'ALTER TABLE '||r||' FORCE ROW LEVEL SECURITY';
  EXECUTE 'CREATE POLICY tenant_isolation ON '||r||' USING(tenant_id=nullif(current_setting(''salescompel.tenant_id'',true),'''')) WITH CHECK(tenant_id=nullif(current_setting(''salescompel.tenant_id'',true),''''))';
  EXECUTE 'GRANT SELECT,INSERT,UPDATE,DELETE ON '||r||' TO salescompel_records';
 END LOOP;
 FOR tid IN SELECT id FROM public.tenants ORDER BY id LOOP
  PERFORM set_config('salescompel.tenant_id',tid,true);
  UPDATE sc_setup.permission_sets s SET
   permissions_run_reports=p.name IN ('System Administrator','Standard User','Read Only'),
   permissions_create_customize_reports=p.name IN ('System Administrator','Standard User'),
   permissions_create_customize_dashboards=p.name='System Administrator',
   permissions_manage_reports_in_pub_folders=p.name='System Administrator',
   permissions_manage_dashbds_in_pub_folders=p.name='System Administrator'
  FROM sc_setup.profiles p WHERE p.tenant_id=tid AND s.tenant_id=p.tenant_id
   AND s.id=p.permission_set_id AND s.profile_id=p.id AND s.is_owned_by_profile
   AND p.name IN ('System Administrator','Standard User','Read Only','Minimum Access');

  -- Frozen Checkbox definition from 0007, as in 0012. Profile stays read-only;
  -- PermissionSet stays writable. Each field receives its own ordinal.
  FOR perm IN SELECT * FROM (VALUES
   ('PermissionsRunReports','permissions_run_reports','Run Reports'),
   ('PermissionsCreateCustomizeReports','permissions_create_customize_reports','Create and Customize Reports'),
   ('PermissionsCreateCustomizeDashboards','permissions_create_customize_dashboards','Create and Customize Dashboards'),
   ('PermissionsManageReportsInPubFolders','permissions_manage_reports_in_pub_folders','Manage Reports in Public Folders'),
   ('PermissionsManageDashbdsInPubFolders','permissions_manage_dashbds_in_pub_folders','Manage Dashboards in Public Folders')
  ) AS fields(api_name,physical_column,label) LOOP
   INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal)
    SELECT md5('field:'||tid||':'||o.api_name||':'||perm.api_name),tid,o.id,
     perm.api_name,perm.physical_column,
     jsonb_set(jsonb_set(f.definition,'{field,name}',to_jsonb(perm.api_name)),'{field,label}',to_jsonb(perm.label)),
     (SELECT max(ordinal)+1 FROM sc_catalog.fields WHERE tenant_id=tid AND object_id=o.id)
    FROM sc_catalog.objects o JOIN sc_catalog.fields f ON f.tenant_id=o.tenant_id AND f.object_id=o.id AND f.api_name='PermissionsManageUsers'
    WHERE o.tenant_id=tid AND o.api_name IN ('Profile','PermissionSet');
  END LOOP;
 END LOOP;
END $$;
