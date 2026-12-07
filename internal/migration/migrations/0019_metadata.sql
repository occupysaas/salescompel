CREATE TABLE sc_setup.metadata_jobs(
 id text NOT NULL,
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 kind text NOT NULL CHECK(kind IN ('deploy','retrieve')),
 created_by text NOT NULL,
 status text NOT NULL,
 options jsonb NOT NULL DEFAULT '{}',
 result jsonb,
 zip bytea,
 state_detail text,
 created_at timestamptz NOT NULL DEFAULT now(),
 started_at timestamptz,
 completed_at timestamptz,
 PRIMARY KEY(tenant_id,id)
);

CREATE TABLE sc_setup.metadata_components(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 type text NOT NULL,
 full_name text NOT NULL,
 path text NOT NULL,
 content bytea NOT NULL,
 sha256 text NOT NULL,
 modified_by text NOT NULL,
 modified_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(tenant_id,type,full_name)
);

CREATE TABLE sc_setup.metadata_remainders(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 type text NOT NULL,
 full_name text NOT NULL,
 xml text NOT NULL,
 PRIMARY KEY(tenant_id,type,full_name)
);

CREATE TABLE sc_setup.record_types(
 id text NOT NULL,
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 sobject_type text NOT NULL,
 developer_name text NOT NULL,
 name text NOT NULL,
 description text,
 is_active boolean NOT NULL DEFAULT true,
 business_process text,
 created_by text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 modified_by text NOT NULL,
 modified_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(tenant_id,id),
 UNIQUE(tenant_id,sobject_type,developer_name),
 UNIQUE(tenant_id,id,sobject_type)
);

CREATE TABLE sc_setup.record_type_visibilities(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 parent_id text NOT NULL,
 record_type_id text NOT NULL,
 sobject_type text NOT NULL,
 visible boolean NOT NULL,
 is_default boolean NOT NULL,
 PRIMARY KEY(tenant_id,parent_id,record_type_id),
 FOREIGN KEY(tenant_id,parent_id) REFERENCES sc_setup.permission_sets(tenant_id,id) ON DELETE CASCADE,
 FOREIGN KEY(tenant_id,record_type_id,sobject_type) REFERENCES sc_setup.record_types(tenant_id,id,sobject_type) ON DELETE CASCADE
);
CREATE UNIQUE INDEX record_type_one_default ON sc_setup.record_type_visibilities(tenant_id,parent_id,sobject_type) WHERE is_default;

DO $$
DECLARE r text;
BEGIN
 FOREACH r IN ARRAY ARRAY['metadata_jobs','metadata_components','metadata_remainders','record_types','record_type_visibilities'] LOOP
  EXECUTE format('ALTER TABLE sc_setup.%I OWNER TO salescompel_owner',r);
  EXECUTE format('ALTER TABLE sc_setup.%I ENABLE ROW LEVEL SECURITY',r);
  EXECUTE format('ALTER TABLE sc_setup.%I FORCE ROW LEVEL SECURITY',r);
  EXECUTE format('CREATE POLICY tenant_isolation ON sc_setup.%I USING(tenant_id=nullif(current_setting(''salescompel.tenant_id'',true),'''')) WITH CHECK(tenant_id=nullif(current_setting(''salescompel.tenant_id'',true),''''))',r);
 END LOOP;
END $$;

GRANT SELECT,INSERT ON sc_setup.metadata_jobs TO salescompel_records;
GRANT SELECT ON sc_setup.metadata_components,sc_setup.record_types,sc_setup.record_type_visibilities TO salescompel_records;
