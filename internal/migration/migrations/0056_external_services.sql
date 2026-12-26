-- Plan 105: External Services (docs/compat/plan-105-external-services.md).
-- A registration keeps its source document as uploaded and the canonical
-- OpenAPI 3.2 document converted from it; its operations say which of the
-- document's operations flows may call (D105-02). Both tables are read and
-- written by the records role inside the tenant's transaction; the identity
-- role has no grant on them.
CREATE TABLE sc_setup.external_service_registrations(
 id varchar(18) NOT NULL CHECK(length(id)=18),
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 name varchar(255) NOT NULL,
 label varchar(255) NOT NULL,
 description text,
 -- Resolved by name at callout time; an incomplete or inferred registration
 -- may name none.
 named_credential varchar(255),
 -- No default: every writer says whether the operations may act.
 status text NOT NULL CHECK(status IN ('Complete','Incomplete')),
 provider_type text NOT NULL DEFAULT 'Custom' CHECK(provider_type IN ('Custom','Standard','SchemaInferred')),
 system_version integer NOT NULL DEFAULT 9 CHECK(system_version BETWEEN 1 AND 9),
 service_binding text,
 source bytea NOT NULL,
 source_version text NOT NULL,
 source_format text NOT NULL CHECK(source_format IN ('json','yaml')),
 document text NOT NULL,
 properties integer NOT NULL DEFAULT 0 CHECK(properties>=0),
 notes jsonb NOT NULL DEFAULT '[]' CHECK(jsonb_typeof(notes)='array'),
 stored jsonb NOT NULL DEFAULT '{}' CHECK(jsonb_typeof(stored)='object'),
 revision bigint NOT NULL DEFAULT 1,
 created_by varchar(18),
 created_at timestamptz NOT NULL DEFAULT now(),
 changed_by varchar(18),
 changed_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(tenant_id,id)
);
CREATE UNIQUE INDEX external_service_registrations_name ON sc_setup.external_service_registrations(tenant_id,lower(name COLLATE "C"));

CREATE TABLE sc_setup.external_service_operations(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 registration_id varchar(18) NOT NULL,
 name varchar(255) NOT NULL,
 active boolean NOT NULL DEFAULT false,
 PRIMARY KEY(tenant_id,registration_id,name),
 FOREIGN KEY(tenant_id,registration_id) REFERENCES sc_setup.external_service_registrations(tenant_id,id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX external_service_operations_name ON sc_setup.external_service_operations(tenant_id,registration_id,lower(name COLLATE "C"));

DO $$
DECLARE r text;
BEGIN
 FOREACH r IN ARRAY ARRAY['external_service_registrations','external_service_operations'] LOOP
  EXECUTE format('ALTER TABLE sc_setup.%I OWNER TO salescompel_owner',r);
  EXECUTE format('ALTER TABLE sc_setup.%I ENABLE ROW LEVEL SECURITY',r);
  EXECUTE format('ALTER TABLE sc_setup.%I FORCE ROW LEVEL SECURITY',r);
  EXECUTE format('CREATE POLICY tenant_isolation ON sc_setup.%I USING(tenant_id=nullif(current_setting(''salescompel.tenant_id'',true),'''')) WITH CHECK(tenant_id=nullif(current_setting(''salescompel.tenant_id'',true),''''))',r);
  EXECUTE format('GRANT SELECT,INSERT,UPDATE,DELETE ON sc_setup.%I TO salescompel_records',r);
 END LOOP;
END $$;

-- Screen busy mark (Plan 105): a screen interview waiting on a callout holds
-- a token until the callout's deadline. Both stay NULL when not busy. The
-- table-level grants of 0038 cover the new columns.
ALTER TABLE sc_flow.interviews ADD COLUMN busy_token text, ADD COLUMN busy_until timestamptz;
