-- Plan 45. Data load: run state, the source-to-target ID map, row outcomes,
-- tenant-scoped blob storage, and the four file record tables. Every table is
-- keyed by tenant first, with forced row security and the records grants
-- that sc_bulk uses (0021_bulk_api.sql). The record tables also get sc_bin
-- twins like every recyclable table (0020_record_lifecycle.sql; the bin shape
-- is mirrored in createBinTable, internal/metadata/bin_ddl.go). The number is
-- taken at merge time (CONTRIBUTING.md, "Migration numbers").
CREATE SCHEMA sc_load AUTHORIZATION salescompel_owner;
GRANT USAGE ON SCHEMA sc_load TO salescompel_records;
CREATE SCHEMA sc_files AUTHORIZATION salescompel_owner;
GRANT USAGE ON SCHEMA sc_files TO salescompel_records;

CREATE TABLE sc_load.runs(
 id text NOT NULL PRIMARY KEY,
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 input_hash text NOT NULL,
 source_org text NOT NULL,
 acting_user text NOT NULL,
 options jsonb NOT NULL DEFAULT '{}',
 accepted_blockers jsonb NOT NULL DEFAULT '[]',
 phase text NOT NULL,
 state text NOT NULL CHECK(state IN ('running','complete','abandoned')),
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 finished_at timestamptz,
 UNIQUE(tenant_id,id)
);
-- One unfinished run per tenant.
CREATE UNIQUE INDEX runs_one_running ON sc_load.runs(tenant_id) WHERE state='running';

CREATE TABLE sc_load.steps(
 run_id text NOT NULL,
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 phase text NOT NULL,
 object text NOT NULL,
 pass integer NOT NULL,
 checkpoint bigint NOT NULL DEFAULT 0,
 counts jsonb NOT NULL DEFAULT '{}',
 done boolean NOT NULL DEFAULT false,
 PRIMARY KEY(run_id,phase,object,pass),
 FOREIGN KEY(tenant_id,run_id) REFERENCES sc_load.runs(tenant_id,id) ON DELETE CASCADE
);

CREATE TABLE sc_load.id_map(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 source_org text NOT NULL,
 source_id char(18) NOT NULL,
 object text NOT NULL,
 target_id char(18) NOT NULL,
 run_id text NOT NULL,
 loaded_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(tenant_id,source_org,source_id),
 UNIQUE(tenant_id,target_id),
 FOREIGN KEY(tenant_id,run_id) REFERENCES sc_load.runs(tenant_id,id) ON DELETE CASCADE
);

CREATE TABLE sc_load.row_outcomes(
 run_id text NOT NULL,
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 object text NOT NULL,
 row_no bigint NOT NULL,
 source_id char(18),
 outcome text NOT NULL,
 code text,
 fields text[],
 PRIMARY KEY(run_id,object,row_no),
 FOREIGN KEY(tenant_id,run_id) REFERENCES sc_load.runs(tenant_id,id) ON DELETE CASCADE
);

-- Content is stored once per tenant by hash, in chunks; records point at it.
CREATE TABLE sc_files.blobs(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 sha256 char(64) NOT NULL,
 size bigint NOT NULL CHECK(size >= 0),
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(tenant_id,sha256)
);
CREATE TABLE sc_files.blob_chunks(
 tenant_id text NOT NULL,
 sha256 char(64) NOT NULL,
 n integer NOT NULL CHECK(n >= 0),
 data bytea NOT NULL,
 PRIMARY KEY(tenant_id,sha256,n),
 FOREIGN KEY(tenant_id,sha256) REFERENCES sc_files.blobs(tenant_id,sha256) ON DELETE CASCADE
);

-- Parent, owner and linked-entity columns are polymorphic (users and queues,
-- or any record table), so they carry no foreign key.
CREATE TABLE public.attachments(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 id varchar(18) NOT NULL,
 parent_id varchar(18) NOT NULL,
 name varchar(255) NOT NULL,
 content_type varchar(120),
 body_length bigint NOT NULL DEFAULT 0,
 description text,
 is_private boolean NOT NULL DEFAULT false,
 owner_id varchar(18),
 blob_sha256 char(64),
 created_date timestamptz NOT NULL DEFAULT now(),
 created_by_id varchar(18),
 last_modified_date timestamptz NOT NULL DEFAULT now(),
 last_modified_by_id varchar(18),
 system_modstamp timestamptz NOT NULL DEFAULT now(),
 is_deleted boolean NOT NULL DEFAULT false CHECK(is_deleted=false),
 PRIMARY KEY(tenant_id,id),
 FOREIGN KEY(tenant_id,blob_sha256) REFERENCES sc_files.blobs(tenant_id,sha256) ON DELETE RESTRICT
);
CREATE INDEX attachments_parent_id ON public.attachments(tenant_id,parent_id);
CREATE INDEX attachments_blob ON public.attachments(tenant_id,blob_sha256);

CREATE TABLE public.content_documents(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 id varchar(18) NOT NULL,
 title varchar(255) NOT NULL,
 latest_published_version_id varchar(18),
 file_type varchar(20),
 file_extension varchar(20),
 content_size bigint NOT NULL DEFAULT 0,
 owner_id varchar(18),
 parent_id varchar(18),
 created_date timestamptz NOT NULL DEFAULT now(),
 created_by_id varchar(18),
 last_modified_date timestamptz NOT NULL DEFAULT now(),
 last_modified_by_id varchar(18),
 system_modstamp timestamptz NOT NULL DEFAULT now(),
 is_deleted boolean NOT NULL DEFAULT false CHECK(is_deleted=false),
 PRIMARY KEY(tenant_id,id)
);

CREATE TABLE public.content_versions(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 id varchar(18) NOT NULL,
 content_document_id varchar(18) NOT NULL,
 title varchar(255) NOT NULL,
 path_on_client varchar(500),
 file_type varchar(20),
 file_extension varchar(20),
 content_size bigint NOT NULL DEFAULT 0,
 checksum varchar(32),
 version_number varchar(20),
 is_latest boolean NOT NULL DEFAULT true,
 reason_for_change varchar(255),
 content_url varchar(1300),
 first_publish_location_id varchar(18),
 owner_id varchar(18),
 blob_sha256 char(64),
 created_date timestamptz NOT NULL DEFAULT now(),
 created_by_id varchar(18),
 last_modified_date timestamptz NOT NULL DEFAULT now(),
 last_modified_by_id varchar(18),
 system_modstamp timestamptz NOT NULL DEFAULT now(),
 is_deleted boolean NOT NULL DEFAULT false CHECK(is_deleted=false),
 PRIMARY KEY(tenant_id,id),
 FOREIGN KEY(tenant_id,content_document_id) REFERENCES public.content_documents(tenant_id,id) ON DELETE CASCADE,
 FOREIGN KEY(tenant_id,blob_sha256) REFERENCES sc_files.blobs(tenant_id,sha256) ON DELETE RESTRICT
);
CREATE INDEX content_versions_document_id ON public.content_versions(tenant_id,content_document_id);
CREATE INDEX content_versions_blob ON public.content_versions(tenant_id,blob_sha256);

CREATE TABLE public.content_document_links(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 id varchar(18) NOT NULL,
 content_document_id varchar(18) NOT NULL,
 linked_entity_id varchar(18) NOT NULL,
 share_type varchar(1) NOT NULL DEFAULT 'V' CHECK(share_type IN ('V','C','I')),
 visibility varchar(20) NOT NULL DEFAULT 'AllUsers',
 created_date timestamptz NOT NULL DEFAULT now(),
 created_by_id varchar(18),
 last_modified_date timestamptz NOT NULL DEFAULT now(),
 last_modified_by_id varchar(18),
 system_modstamp timestamptz NOT NULL DEFAULT now(),
 is_deleted boolean NOT NULL DEFAULT false CHECK(is_deleted=false),
 PRIMARY KEY(tenant_id,id),
 UNIQUE(tenant_id,content_document_id,linked_entity_id),
 FOREIGN KEY(tenant_id,content_document_id) REFERENCES public.content_documents(tenant_id,id) ON DELETE CASCADE
);
CREATE INDEX content_document_links_entity ON public.content_document_links(tenant_id,linked_entity_id);

-- Bin twins, shaped as in 0020.
DO $$
DECLARE t text; col text; bin text; alter_sql text;
BEGIN
 FOREACH t IN ARRAY ARRAY['attachments','content_documents','content_versions','content_document_links'] LOOP
  bin := format('sc_bin.%I',t);
  EXECUTE format('CREATE TABLE %s(LIKE public.%I)',bin,t);
  alter_sql := '';
  FOR col IN SELECT attname FROM pg_attribute WHERE attrelid=bin::regclass AND attnum>0 AND NOT attisdropped AND attnotnull AND attname NOT IN ('tenant_id','id') ORDER BY attnum LOOP
   alter_sql := alter_sql||format('ALTER COLUMN %I DROP NOT NULL,',col);
  END LOOP;
  EXECUTE format('ALTER TABLE %s %sADD COLUMN deleted_date timestamptz NOT NULL,ADD COLUMN deleted_by_id varchar(18) NOT NULL,'
   'ADD COLUMN delete_root varchar(18) NOT NULL,ADD COLUMN restore_links jsonb,ADD PRIMARY KEY(tenant_id,id),'
   'ADD FOREIGN KEY(tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE',bin,alter_sql);
  EXECUTE format('CREATE INDEX ON %s(tenant_id,deleted_date)',bin);
  EXECUTE format('CREATE INDEX ON %s(tenant_id,delete_root)',bin);
 END LOOP;
END $$;

DO $$
DECLARE r text;
BEGIN
 FOREACH r IN ARRAY ARRAY['sc_load.runs','sc_load.steps','sc_load.id_map','sc_load.row_outcomes','sc_files.blobs','sc_files.blob_chunks',
   'public.attachments','public.content_documents','public.content_versions','public.content_document_links',
   'sc_bin.attachments','sc_bin.content_documents','sc_bin.content_versions','sc_bin.content_document_links'] LOOP
  EXECUTE format('ALTER TABLE %s OWNER TO salescompel_owner',r);
  EXECUTE format('ALTER TABLE %s ENABLE ROW LEVEL SECURITY',r);
  EXECUTE format('ALTER TABLE %s FORCE ROW LEVEL SECURITY',r);
  EXECUTE format('CREATE POLICY tenant_isolation ON %s USING(tenant_id=nullif(current_setting(''salescompel.tenant_id'',true),'''')) WITH CHECK(tenant_id=nullif(current_setting(''salescompel.tenant_id'',true),''''))',r);
  EXECUTE format('GRANT SELECT,INSERT,UPDATE,DELETE ON %s TO salescompel_records',r);
 END LOOP;
END $$;
