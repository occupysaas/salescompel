-- Plan 32. Bulk API 2.0 storage: jobs, their state-change outbox, uploaded
-- and result files in ~1 MB chunks, and per-row ingest outcomes. Every table
-- is keyed by tenant first, with forced row security and the records grants
-- that sc_bin uses (0020_record_lifecycle.sql). The number is taken at merge
-- time (CONTRIBUTING.md, "Migration numbers").
CREATE SCHEMA sc_bulk AUTHORIZATION salescompel_owner;
GRANT USAGE ON SCHEMA sc_bulk TO salescompel_records;

CREATE TABLE sc_bulk.jobs(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 id varchar(18) NOT NULL,
 kind text NOT NULL CHECK(kind IN ('ingest','query')),
 object text NOT NULL,
 operation text NOT NULL,
 external_id_field text,
 soql text,
 column_delimiter text NOT NULL DEFAULT 'COMMA',
 line_ending text NOT NULL DEFAULT 'LF',
 content_type text NOT NULL DEFAULT 'CSV',
 api_version text NOT NULL DEFAULT '65.0',
 options jsonb NOT NULL DEFAULT '{}',
 created_by_id varchar(18),
 creator_role text,
 state text NOT NULL CHECK(state IN ('Open','UploadComplete','InProgress','JobComplete','Failed','Aborted')),
 records_processed integer NOT NULL DEFAULT 0,
 records_failed integer NOT NULL DEFAULT 0,
 retries integer NOT NULL DEFAULT 0,
 reclaims integer NOT NULL DEFAULT 0,
 total_processing_ms bigint NOT NULL DEFAULT 0,
 api_active_processing_ms bigint NOT NULL DEFAULT 0,
 error_message text,
 created_date timestamptz NOT NULL DEFAULT now(),
 system_modstamp timestamptz NOT NULL DEFAULT now(),
 finished_date timestamptz,
 claimed_by text,
 lease_until timestamptz,
 PRIMARY KEY(tenant_id,id),
 -- A user session stores the user; a provisioned role token (no user row) the role.
 CONSTRAINT jobs_one_creator CHECK((created_by_id IS NULL) <> (creator_role IS NULL))
);
CREATE INDEX jobs_state_idx ON sc_bulk.jobs(tenant_id,state,created_date);
CREATE INDEX jobs_creator_idx ON sc_bulk.jobs(tenant_id,created_by_id);

-- The outbox: one row per state change, written in the change's transaction.
-- No foreign key to jobs: the Deleted event outlives its job until
-- housekeeping removes it. seq is monotonic per tenant (event_counters).
CREATE TABLE sc_bulk.job_events(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 seq bigint NOT NULL,
 job_id varchar(18) NOT NULL,
 state text NOT NULL CHECK(state IN ('Open','UploadComplete','InProgress','JobComplete','Failed','Aborted','Deleted')),
 at timestamptz NOT NULL,
 published_at timestamptz,
 PRIMARY KEY(tenant_id,seq)
);
CREATE INDEX job_events_job_idx ON sc_bulk.job_events(tenant_id,job_id);
CREATE INDEX job_events_unpublished_idx ON sc_bulk.job_events(tenant_id,seq) WHERE published_at IS NULL;

CREATE TABLE sc_bulk.event_counters(
 tenant_id text NOT NULL PRIMARY KEY REFERENCES public.tenants(id) ON DELETE CASCADE,
 last_seq bigint NOT NULL
);

-- Files are reached only through bulkstore.Files; no foreign key to jobs so
-- another store can replace this table without a schema change.
CREATE TABLE sc_bulk.files(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 job_id varchar(18) NOT NULL,
 name text NOT NULL,
 seq integer NOT NULL CHECK(seq >= 0),
 data bytea NOT NULL,
 PRIMARY KEY(tenant_id,job_id,name,seq)
);

CREATE TABLE sc_bulk.ingest_rows(
 tenant_id text NOT NULL,
 job_id varchar(18) NOT NULL,
 row_no integer NOT NULL,
 outcome text NOT NULL CHECK(outcome IN ('success','failed')),
 record_id varchar(18),
 created boolean NOT NULL DEFAULT false,
 error text,
 line bytea NOT NULL,
 PRIMARY KEY(tenant_id,job_id,row_no),
 FOREIGN KEY(tenant_id,job_id) REFERENCES sc_bulk.jobs(tenant_id,id) ON DELETE CASCADE
);

DO $$
DECLARE r text;
BEGIN
 FOREACH r IN ARRAY ARRAY['jobs','job_events','event_counters','files','ingest_rows'] LOOP
  EXECUTE format('ALTER TABLE sc_bulk.%I OWNER TO salescompel_owner',r);
  EXECUTE format('ALTER TABLE sc_bulk.%I ENABLE ROW LEVEL SECURITY',r);
  EXECUTE format('ALTER TABLE sc_bulk.%I FORCE ROW LEVEL SECURITY',r);
  EXECUTE format('CREATE POLICY tenant_isolation ON sc_bulk.%I USING(tenant_id=nullif(current_setting(''salescompel.tenant_id'',true),'''')) WITH CHECK(tenant_id=nullif(current_setting(''salescompel.tenant_id'',true),''''))',r);
  EXECUTE format('GRANT SELECT,INSERT,UPDATE,DELETE ON sc_bulk.%I TO salescompel_records',r);
 END LOOP;
END $$;
