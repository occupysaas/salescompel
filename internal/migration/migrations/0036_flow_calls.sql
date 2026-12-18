CREATE TABLE sc_flow.interview_failures (
 tenant_id text NOT NULL,
 id varchar(18) NOT NULL,
 definition_id text NOT NULL,
 version_id text NOT NULL,
 version_number integer NOT NULL,
 flow_name text NOT NULL,
 element text NOT NULL,
 element_kind text NOT NULL,
 code text NOT NULL,
 message text NOT NULL,
 source text NOT NULL CHECK (source IN ('api','before-save','after-save','scheduled-path','schedule','email-delivery')),
 record_id varchar(18),
 run_as varchar(18) NOT NULL,
 interview_guid text NOT NULL,
 email_status text,
 failed_at timestamptz NOT NULL,
 PRIMARY KEY (tenant_id,id),
 FOREIGN KEY (tenant_id,definition_id) REFERENCES sc_catalog.flow_definitions(tenant_id,id) ON DELETE CASCADE
);
CREATE INDEX interview_failures_time ON sc_flow.interview_failures(tenant_id,failed_at DESC,id);
-- Deleting a flow deletes its entries.
CREATE INDEX interview_failures_definition ON sc_flow.interview_failures(tenant_id,definition_id);

CREATE TABLE sc_flow.email_outbox (
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 id varchar(18) NOT NULL,
 kind text NOT NULL CHECK (kind IN ('action','error')),
 message jsonb,
 recipients integer NOT NULL,
 definition_id text,
 version_id text,
 version_number integer,
 flow_name text,
 element text,
 element_kind text,
 record_id varchar(18),
 run_as varchar(18),
 interview_guid text,
 state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','sending','sent','failed')),
 attempts integer NOT NULL DEFAULT 0,
 due_at timestamptz NOT NULL DEFAULT now(),
 lease_owner text,
 lease_until timestamptz,
 last_error text,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY (tenant_id,id)
);
CREATE INDEX email_outbox_due ON sc_flow.email_outbox(tenant_id,state,due_at);
-- The hourly cap on error emails counts a version's recent ones.
CREATE INDEX email_outbox_errors ON sc_flow.email_outbox(tenant_id,version_id,created_at) WHERE kind='error';

CREATE TABLE sc_flow.settings (
 tenant_id text PRIMARY KEY REFERENCES public.tenants(id) ON DELETE CASCADE,
 error_recipients text[]
);

ALTER TABLE sc_flow.interview_failures OWNER TO salescompel_owner;
ALTER TABLE sc_flow.interview_failures ENABLE ROW LEVEL SECURITY;
ALTER TABLE sc_flow.interview_failures FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sc_flow.interview_failures
 USING (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''))
 WITH CHECK (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''));
GRANT SELECT, INSERT, UPDATE, DELETE ON sc_flow.interview_failures TO salescompel_records;

ALTER TABLE sc_flow.email_outbox OWNER TO salescompel_owner;
ALTER TABLE sc_flow.email_outbox ENABLE ROW LEVEL SECURITY;
ALTER TABLE sc_flow.email_outbox FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sc_flow.email_outbox
 USING (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''))
 WITH CHECK (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''));
GRANT SELECT, INSERT, UPDATE, DELETE ON sc_flow.email_outbox TO salescompel_records;

ALTER TABLE sc_flow.settings OWNER TO salescompel_owner;
ALTER TABLE sc_flow.settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE sc_flow.settings FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sc_flow.settings
 USING (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''))
 WITH CHECK (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''));
GRANT SELECT, INSERT, UPDATE, DELETE ON sc_flow.settings TO salescompel_records;
