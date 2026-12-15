-- Plan 63. Roll-up summary fields (docs/compat/plan-63-rollup-summary-fields.md):
-- one recalculation job per roll-up field and the definition it was queued
-- for. The job runs as the owner (metadata worker and CLI); the records role
-- only reads a job's status. Stored RollupSummary artifacts are left as they
-- are: this migration has no data step. A job names its field together with
-- its tenant, so a job can never point at another tenant's field.
ALTER TABLE sc_catalog.fields ADD UNIQUE(tenant_id,id);
CREATE TABLE sc_setup.rollup_jobs (
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 id text NOT NULL,
 field_id text NOT NULL,
 definition jsonb NOT NULL,
 status text NOT NULL CHECK (status IN ('Pending','Running','Done','Failed')),
 last_id varchar(18),
 error text,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY (tenant_id, id),
 FOREIGN KEY (tenant_id, field_id) REFERENCES sc_catalog.fields(tenant_id, id) ON DELETE CASCADE);
CREATE INDEX rollup_jobs_open ON sc_setup.rollup_jobs (tenant_id, created_at, id) WHERE status IN ('Pending','Running');
CREATE INDEX rollup_jobs_field ON sc_setup.rollup_jobs (tenant_id, field_id);
ALTER TABLE sc_setup.rollup_jobs OWNER TO salescompel_owner;
ALTER TABLE sc_setup.rollup_jobs ENABLE ROW LEVEL SECURITY;
ALTER TABLE sc_setup.rollup_jobs FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sc_setup.rollup_jobs
 USING (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''))
 WITH CHECK (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''));
GRANT SELECT ON sc_setup.rollup_jobs TO salescompel_records;
