-- Saved runs of screen flows, one row per run. A run belongs to one user.
-- The state is the runtime's own JSON text, kept as written so that the next
-- step loads exactly what the last step saved. Rows that finished or failed
-- without reaching a screen stay for a day so that a repeated start request
-- gets the same answer.
CREATE TABLE sc_flow.interviews (
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 id varchar(18) NOT NULL,
 definition_id text NOT NULL,
 version_id text NOT NULL,
 user_id varchar(18) NOT NULL,
 status text NOT NULL CHECK (status IN ('running','paused','finished','failed')),
 request_id text NOT NULL,
 screen text NOT NULL DEFAULT '',
 visited text[] NOT NULL DEFAULT '{}',
 state text NOT NULL DEFAULT '',
 revision bigint NOT NULL DEFAULT 0,
 pause_reason text NOT NULL DEFAULT '',
 record_id varchar(18),
 -- A resumed run that stays idle returns to paused instead of being deleted.
 resumed boolean NOT NULL DEFAULT false,
 -- A step after the start has run, so earlier record changes stay if the run is discarded.
 stepped boolean NOT NULL DEFAULT false,
 created_at timestamptz NOT NULL,
 updated_at timestamptz NOT NULL,
 PRIMARY KEY (tenant_id,id),
 UNIQUE (tenant_id,user_id,request_id),
 FOREIGN KEY (tenant_id,definition_id) REFERENCES sc_catalog.flow_definitions(tenant_id,id) ON DELETE CASCADE
);
CREATE INDEX interviews_user ON sc_flow.interviews(tenant_id,user_id,status,updated_at DESC,id);
CREATE INDEX interviews_updated ON sc_flow.interviews(tenant_id,status,updated_at);

ALTER TABLE sc_flow.interviews OWNER TO salescompel_owner;
ALTER TABLE sc_flow.interviews ENABLE ROW LEVEL SECURITY;
ALTER TABLE sc_flow.interviews FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sc_flow.interviews
 USING (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''))
 WITH CHECK (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''));
GRANT SELECT, INSERT, UPDATE, DELETE ON sc_flow.interviews TO salescompel_records;

ALTER TABLE sc_flow.interview_failures DROP CONSTRAINT interview_failures_source_check;
ALTER TABLE sc_flow.interview_failures ADD CONSTRAINT interview_failures_source_check
 CHECK (source IN ('api','before-save','after-save','scheduled-path','schedule','email-delivery','screen'));
