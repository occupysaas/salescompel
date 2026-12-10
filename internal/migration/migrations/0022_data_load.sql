-- Plan 45. Data load: run state, the source-to-target ID map, row outcomes,
-- tenant-scoped blob storage, and the four file record tables. Every table is
-- keyed by tenant first, with forced row security and the records grants
-- that sc_bulk uses (0021_bulk_api.sql). The record tables also get sc_bin
-- twins like every recyclable table (0020_record_lifecycle.sql; the bin shape
-- is mirrored in createBinTable, internal/metadata/bin_ddl.go). The number is
-- taken at merge time (CONTRIBUTING.md, "Migration numbers").
-- sc_load is the operator's alone (import load runs as the owner); the
-- records login that serves requests gets no right on it.
CREATE SCHEMA sc_load AUTHORIZATION salescompel_owner;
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

-- Sources that share a target the ID map can't hold twice (queues and
-- skipped users owned by the --as user, profiles without a match, a user
-- another source already maps to). Tenant-wide like id_map, so a source
-- resolves the same way in every run; no target uniqueness.
CREATE TABLE sc_load.id_alias(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 source_org text NOT NULL,
 source_id char(18) NOT NULL,
 object text NOT NULL,
 target_id char(18) NOT NULL,
 run_id text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(tenant_id,source_org,source_id),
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
 FOREACH r IN ARRAY ARRAY['sc_load.runs','sc_load.steps','sc_load.id_map','sc_load.id_alias','sc_load.row_outcomes','sc_files.blobs','sc_files.blob_chunks',
   'public.attachments','public.content_documents','public.content_versions','public.content_document_links',
   'sc_bin.attachments','sc_bin.content_documents','sc_bin.content_versions','sc_bin.content_document_links'] LOOP
  EXECUTE format('ALTER TABLE %s OWNER TO salescompel_owner',r);
  EXECUTE format('ALTER TABLE %s ENABLE ROW LEVEL SECURITY',r);
  EXECUTE format('ALTER TABLE %s FORCE ROW LEVEL SECURITY',r);
  EXECUTE format('CREATE POLICY tenant_isolation ON %s USING(tenant_id=nullif(current_setting(''salescompel.tenant_id'',true),'''')) WITH CHECK(tenant_id=nullif(current_setting(''salescompel.tenant_id'',true),''''))',r);
  IF r NOT LIKE 'sc_load.%' THEN
   EXECUTE format('GRANT SELECT,INSERT,UPDATE,DELETE ON %s TO salescompel_records',r);
  END IF;
 END LOOP;
END $$;

-- The file objects join the catalog of every existing tenant, as SeedTenant
-- gives a new one (internal/metadata/seed_files.go). The polymorphic parents
-- list the seeded record objects; metadata.Load adds custom objects.
DO $$
DECLARE tid text;
BEGIN
 FOR tid IN SELECT id FROM public.tenants ORDER BY id LOOP
  PERFORM set_config('salescompel.tenant_id',tid,true);
  -- A tenant without a catalog is seeded in full when it is provisioned.
  CONTINUE WHEN NOT EXISTS(SELECT FROM sc_catalog.revisions WHERE tenant_id=tid);
  INSERT INTO sc_catalog.objects(id,tenant_id,api_name,label,plural_label,standard,physical_schema,physical_table,prefix,searchable) VALUES(md5('object:'||tid||':Attachment'),tid,'Attachment','Attachment','Attachments',true,'public','attachments','00P',false);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES
   (md5('field:'||tid||':Attachment:Id'),tid,md5('object:'||tid||':Attachment'),'Id','id','{"v":2,"field":{"name":"Id","label":"Id","type":"id","soapType":"tns:ID","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Id"}}',0),
   (md5('field:'||tid||':Attachment:IsDeleted'),tid,md5('object:'||tid||':Attachment'),'IsDeleted','is_deleted','{"v":2,"field":{"name":"IsDeleted","label":"Deleted","type":"boolean","soapType":"xsd:boolean","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":false,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Checkbox"}}',1),
   (md5('field:'||tid||':Attachment:ParentId'),tid,md5('object:'||tid||':Attachment'),'ParentId','parent_id','{"v":2,"field":{"name":"ParentId","label":"Parent ID","type":"reference","soapType":"tns:ID","nillable":false,"createable":true,"updateable":false,"externalId":false,"length":18,"precision":0,"scale":0,"digits":0,"referenceTo":["Account","Contact","Opportunity","OpportunityContactRole","Lead","Product2","Pricebook2","PricebookEntry","OpportunityLineItem","Campaign","CampaignMemberStatus","CampaignMember","Quote","QuoteLineItem"],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":true,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Lookup","deleteBehavior":"Cascade","childRelationshipName":"Attachments"}}',2),
   (md5('field:'||tid||':Attachment:Name'),tid,md5('object:'||tid||':Attachment'),'Name','name','{"v":2,"field":{"name":"Name","label":"File Name","type":"string","soapType":"xsd:string","nillable":false,"createable":true,"updateable":true,"externalId":false,"length":255,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":true,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}',3),
   (md5('field:'||tid||':Attachment:IsPrivate'),tid,md5('object:'||tid||':Attachment'),'IsPrivate','is_private','{"v":2,"field":{"name":"IsPrivate","label":"Private","type":"boolean","soapType":"xsd:boolean","nillable":false,"createable":true,"updateable":true,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":false,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Checkbox"}}',4),
   (md5('field:'||tid||':Attachment:ContentType'),tid,md5('object:'||tid||':Attachment'),'ContentType','content_type','{"v":2,"field":{"name":"ContentType","label":"Content Type","type":"string","soapType":"xsd:string","nillable":true,"createable":true,"updateable":true,"externalId":false,"length":120,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}',5),
   (md5('field:'||tid||':Attachment:BodyLength'),tid,md5('object:'||tid||':Attachment'),'BodyLength','body_length','{"v":2,"field":{"name":"BodyLength","label":"Body Length","type":"int","soapType":"xsd:int","nillable":true,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":18,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":false,"unique":false},"options":{"kind":"Number"}}',6),
   (md5('field:'||tid||':Attachment:OwnerId'),tid,md5('object:'||tid||':Attachment'),'OwnerId','owner_id','{"v":2,"field":{"name":"OwnerId","label":"Owner ID","type":"reference","soapType":"tns:ID","nillable":false,"createable":true,"updateable":true,"externalId":false,"length":18,"precision":0,"scale":0,"digits":0,"referenceTo":["User"],"relationshipName":"Owner","relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":true,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Lookup","deleteBehavior":"Restrict"}}',7),
   (md5('field:'||tid||':Attachment:Description'),tid,md5('object:'||tid||':Attachment'),'Description','description','{"v":2,"field":{"name":"Description","label":"Description","type":"textarea","soapType":"xsd:string","nillable":true,"createable":true,"updateable":true,"externalId":false,"length":500,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":false,"unique":false},"options":{"kind":"TextArea"}}',8),
   (md5('field:'||tid||':Attachment:CreatedDate'),tid,md5('object:'||tid||':Attachment'),'CreatedDate','created_date','{"v":2,"field":{"name":"CreatedDate","label":"Created Date","type":"datetime","soapType":"xsd:dateTime","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":false,"unique":false},"options":{"kind":"DateTime"}}',9),
   (md5('field:'||tid||':Attachment:CreatedById'),tid,md5('object:'||tid||':Attachment'),'CreatedById','created_by_id','{"v":2,"field":{"name":"CreatedById","label":"Created By ID","type":"reference","soapType":"tns:ID","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":18,"precision":0,"scale":0,"digits":0,"referenceTo":["User"],"relationshipName":"CreatedBy","relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Lookup"}}',10),
   (md5('field:'||tid||':Attachment:LastModifiedDate'),tid,md5('object:'||tid||':Attachment'),'LastModifiedDate','last_modified_date','{"v":2,"field":{"name":"LastModifiedDate","label":"Last Modified Date","type":"datetime","soapType":"xsd:dateTime","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":false,"unique":false},"options":{"kind":"DateTime"}}',11),
   (md5('field:'||tid||':Attachment:LastModifiedById'),tid,md5('object:'||tid||':Attachment'),'LastModifiedById','last_modified_by_id','{"v":2,"field":{"name":"LastModifiedById","label":"Last Modified By ID","type":"reference","soapType":"tns:ID","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":18,"precision":0,"scale":0,"digits":0,"referenceTo":["User"],"relationshipName":"LastModifiedBy","relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Lookup"}}',12),
   (md5('field:'||tid||':Attachment:SystemModstamp'),tid,md5('object:'||tid||':Attachment'),'SystemModstamp','system_modstamp','{"v":2,"field":{"name":"SystemModstamp","label":"System Modstamp","type":"datetime","soapType":"xsd:dateTime","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":false,"unique":false},"options":{"kind":"DateTime"}}',13);
  INSERT INTO sc_catalog.objects(id,tenant_id,api_name,label,plural_label,standard,physical_schema,physical_table,prefix,searchable) VALUES(md5('object:'||tid||':ContentDocument'),tid,'ContentDocument','Content Document','Content Documents',true,'public','content_documents','069',false);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES
   (md5('field:'||tid||':ContentDocument:Id'),tid,md5('object:'||tid||':ContentDocument'),'Id','id','{"v":2,"field":{"name":"Id","label":"Id","type":"id","soapType":"tns:ID","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Id"}}',0),
   (md5('field:'||tid||':ContentDocument:IsDeleted'),tid,md5('object:'||tid||':ContentDocument'),'IsDeleted','is_deleted','{"v":2,"field":{"name":"IsDeleted","label":"Deleted","type":"boolean","soapType":"xsd:boolean","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":false,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Checkbox"}}',1),
   (md5('field:'||tid||':ContentDocument:Title'),tid,md5('object:'||tid||':ContentDocument'),'Title','title','{"v":2,"field":{"name":"Title","label":"Title","type":"string","soapType":"xsd:string","nillable":false,"createable":true,"updateable":true,"externalId":false,"length":255,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":true,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}',2),
   (md5('field:'||tid||':ContentDocument:OwnerId'),tid,md5('object:'||tid||':ContentDocument'),'OwnerId','owner_id','{"v":2,"field":{"name":"OwnerId","label":"Owner ID","type":"reference","soapType":"tns:ID","nillable":false,"createable":true,"updateable":true,"externalId":false,"length":18,"precision":0,"scale":0,"digits":0,"referenceTo":["User"],"relationshipName":"Owner","relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":true,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Lookup","deleteBehavior":"Restrict"}}',3),
   (md5('field:'||tid||':ContentDocument:LatestPublishedVersionId'),tid,md5('object:'||tid||':ContentDocument'),'LatestPublishedVersionId','latest_published_version_id','{"v":2,"field":{"name":"LatestPublishedVersionId","label":"Latest Published Version ID","type":"reference","soapType":"tns:ID","nillable":true,"createable":false,"updateable":false,"externalId":false,"length":18,"precision":0,"scale":0,"digits":0,"referenceTo":["ContentVersion"],"relationshipName":"LatestPublishedVersion","relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Lookup"}}',4),
   (md5('field:'||tid||':ContentDocument:FileType'),tid,md5('object:'||tid||':ContentDocument'),'FileType','file_type','{"v":2,"field":{"name":"FileType","label":"File Type","type":"string","soapType":"xsd:string","nillable":true,"createable":false,"updateable":false,"externalId":false,"length":20,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}',5),
   (md5('field:'||tid||':ContentDocument:FileExtension'),tid,md5('object:'||tid||':ContentDocument'),'FileExtension','file_extension','{"v":2,"field":{"name":"FileExtension","label":"File Extension","type":"string","soapType":"xsd:string","nillable":true,"createable":false,"updateable":false,"externalId":false,"length":20,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}',6),
   (md5('field:'||tid||':ContentDocument:ContentSize'),tid,md5('object:'||tid||':ContentDocument'),'ContentSize','content_size','{"v":2,"field":{"name":"ContentSize","label":"Size","type":"int","soapType":"xsd:int","nillable":true,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":18,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":false,"unique":false},"options":{"kind":"Number"}}',7),
   (md5('field:'||tid||':ContentDocument:ParentId'),tid,md5('object:'||tid||':ContentDocument'),'ParentId','parent_id','{"v":2,"field":{"name":"ParentId","label":"Library ID","type":"string","soapType":"xsd:string","nillable":true,"createable":false,"updateable":false,"externalId":false,"length":18,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}',8),
   (md5('field:'||tid||':ContentDocument:CreatedDate'),tid,md5('object:'||tid||':ContentDocument'),'CreatedDate','created_date','{"v":2,"field":{"name":"CreatedDate","label":"Created Date","type":"datetime","soapType":"xsd:dateTime","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":false,"unique":false},"options":{"kind":"DateTime"}}',9),
   (md5('field:'||tid||':ContentDocument:CreatedById'),tid,md5('object:'||tid||':ContentDocument'),'CreatedById','created_by_id','{"v":2,"field":{"name":"CreatedById","label":"Created By ID","type":"reference","soapType":"tns:ID","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":18,"precision":0,"scale":0,"digits":0,"referenceTo":["User"],"relationshipName":"CreatedBy","relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Lookup"}}',10),
   (md5('field:'||tid||':ContentDocument:LastModifiedDate'),tid,md5('object:'||tid||':ContentDocument'),'LastModifiedDate','last_modified_date','{"v":2,"field":{"name":"LastModifiedDate","label":"Last Modified Date","type":"datetime","soapType":"xsd:dateTime","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":false,"unique":false},"options":{"kind":"DateTime"}}',11),
   (md5('field:'||tid||':ContentDocument:LastModifiedById'),tid,md5('object:'||tid||':ContentDocument'),'LastModifiedById','last_modified_by_id','{"v":2,"field":{"name":"LastModifiedById","label":"Last Modified By ID","type":"reference","soapType":"tns:ID","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":18,"precision":0,"scale":0,"digits":0,"referenceTo":["User"],"relationshipName":"LastModifiedBy","relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Lookup"}}',12),
   (md5('field:'||tid||':ContentDocument:SystemModstamp'),tid,md5('object:'||tid||':ContentDocument'),'SystemModstamp','system_modstamp','{"v":2,"field":{"name":"SystemModstamp","label":"System Modstamp","type":"datetime","soapType":"xsd:dateTime","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":false,"unique":false},"options":{"kind":"DateTime"}}',13);
  INSERT INTO sc_catalog.objects(id,tenant_id,api_name,label,plural_label,standard,physical_schema,physical_table,prefix,searchable) VALUES(md5('object:'||tid||':ContentVersion'),tid,'ContentVersion','Content Version','Content Versions',true,'public','content_versions','068',false);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES
   (md5('field:'||tid||':ContentVersion:Id'),tid,md5('object:'||tid||':ContentVersion'),'Id','id','{"v":2,"field":{"name":"Id","label":"Id","type":"id","soapType":"tns:ID","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Id"}}',0),
   (md5('field:'||tid||':ContentVersion:IsDeleted'),tid,md5('object:'||tid||':ContentVersion'),'IsDeleted','is_deleted','{"v":2,"field":{"name":"IsDeleted","label":"Deleted","type":"boolean","soapType":"xsd:boolean","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":false,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Checkbox"}}',1),
   (md5('field:'||tid||':ContentVersion:ContentDocumentId'),tid,md5('object:'||tid||':ContentVersion'),'ContentDocumentId','content_document_id','{"v":2,"field":{"name":"ContentDocumentId","label":"Content Document ID","type":"reference","soapType":"tns:ID","nillable":true,"createable":true,"updateable":false,"externalId":false,"length":18,"precision":0,"scale":0,"digits":0,"referenceTo":["ContentDocument"],"relationshipName":"ContentDocument","relationshipOrder":null,"cascadeDelete":true,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Lookup","deleteBehavior":"Cascade","childRelationshipName":"ContentVersions"}}',2),
   (md5('field:'||tid||':ContentVersion:Title'),tid,md5('object:'||tid||':ContentVersion'),'Title','title','{"v":2,"field":{"name":"Title","label":"Title","type":"string","soapType":"xsd:string","nillable":true,"createable":true,"updateable":true,"externalId":false,"length":255,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":true,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}',3),
   (md5('field:'||tid||':ContentVersion:PathOnClient'),tid,md5('object:'||tid||':ContentVersion'),'PathOnClient','path_on_client','{"v":2,"field":{"name":"PathOnClient","label":"Path On Client","type":"string","soapType":"xsd:string","nillable":true,"createable":true,"updateable":false,"externalId":false,"length":500,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}',4),
   (md5('field:'||tid||':ContentVersion:FileType'),tid,md5('object:'||tid||':ContentVersion'),'FileType','file_type','{"v":2,"field":{"name":"FileType","label":"File Type","type":"string","soapType":"xsd:string","nillable":true,"createable":false,"updateable":false,"externalId":false,"length":20,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}',5),
   (md5('field:'||tid||':ContentVersion:FileExtension'),tid,md5('object:'||tid||':ContentVersion'),'FileExtension','file_extension','{"v":2,"field":{"name":"FileExtension","label":"File Extension","type":"string","soapType":"xsd:string","nillable":true,"createable":false,"updateable":false,"externalId":false,"length":20,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}',6),
   (md5('field:'||tid||':ContentVersion:ContentSize'),tid,md5('object:'||tid||':ContentVersion'),'ContentSize','content_size','{"v":2,"field":{"name":"ContentSize","label":"Size","type":"int","soapType":"xsd:int","nillable":true,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":18,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":false,"unique":false},"options":{"kind":"Number"}}',7),
   (md5('field:'||tid||':ContentVersion:Checksum'),tid,md5('object:'||tid||':ContentVersion'),'Checksum','checksum','{"v":2,"field":{"name":"Checksum","label":"Checksum","type":"string","soapType":"xsd:string","nillable":true,"createable":false,"updateable":false,"externalId":false,"length":32,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}',8),
   (md5('field:'||tid||':ContentVersion:VersionNumber'),tid,md5('object:'||tid||':ContentVersion'),'VersionNumber','version_number','{"v":2,"field":{"name":"VersionNumber","label":"Version Number","type":"string","soapType":"xsd:string","nillable":true,"createable":false,"updateable":false,"externalId":false,"length":20,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}',9),
   (md5('field:'||tid||':ContentVersion:IsLatest'),tid,md5('object:'||tid||':ContentVersion'),'IsLatest','is_latest','{"v":2,"field":{"name":"IsLatest","label":"Is Latest","type":"boolean","soapType":"xsd:boolean","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":false,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Checkbox"}}',10),
   (md5('field:'||tid||':ContentVersion:ReasonForChange'),tid,md5('object:'||tid||':ContentVersion'),'ReasonForChange','reason_for_change','{"v":2,"field":{"name":"ReasonForChange","label":"Reason For Change","type":"string","soapType":"xsd:string","nillable":true,"createable":true,"updateable":true,"externalId":false,"length":255,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}',11),
   (md5('field:'||tid||':ContentVersion:ContentUrl'),tid,md5('object:'||tid||':ContentVersion'),'ContentUrl','content_url','{"v":2,"field":{"name":"ContentUrl","label":"Content URL","type":"url","soapType":"xsd:string","nillable":true,"createable":true,"updateable":false,"externalId":false,"length":1300,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Url"}}',12),
   (md5('field:'||tid||':ContentVersion:FirstPublishLocationId'),tid,md5('object:'||tid||':ContentVersion'),'FirstPublishLocationId','first_publish_location_id','{"v":2,"field":{"name":"FirstPublishLocationId","label":"First Publish Location ID","type":"reference","soapType":"tns:ID","nillable":true,"createable":true,"updateable":false,"externalId":false,"length":18,"precision":0,"scale":0,"digits":0,"referenceTo":["Account","Contact","Opportunity","OpportunityContactRole","Lead","Product2","Pricebook2","PricebookEntry","OpportunityLineItem","Campaign","CampaignMemberStatus","CampaignMember","Quote","QuoteLineItem","User"],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Lookup"}}',13),
   (md5('field:'||tid||':ContentVersion:OwnerId'),tid,md5('object:'||tid||':ContentVersion'),'OwnerId','owner_id','{"v":2,"field":{"name":"OwnerId","label":"Owner ID","type":"reference","soapType":"tns:ID","nillable":false,"createable":true,"updateable":true,"externalId":false,"length":18,"precision":0,"scale":0,"digits":0,"referenceTo":["User"],"relationshipName":"Owner","relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":true,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Lookup","deleteBehavior":"Restrict"}}',14),
   (md5('field:'||tid||':ContentVersion:CreatedDate'),tid,md5('object:'||tid||':ContentVersion'),'CreatedDate','created_date','{"v":2,"field":{"name":"CreatedDate","label":"Created Date","type":"datetime","soapType":"xsd:dateTime","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":false,"unique":false},"options":{"kind":"DateTime"}}',15),
   (md5('field:'||tid||':ContentVersion:CreatedById'),tid,md5('object:'||tid||':ContentVersion'),'CreatedById','created_by_id','{"v":2,"field":{"name":"CreatedById","label":"Created By ID","type":"reference","soapType":"tns:ID","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":18,"precision":0,"scale":0,"digits":0,"referenceTo":["User"],"relationshipName":"CreatedBy","relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Lookup"}}',16),
   (md5('field:'||tid||':ContentVersion:LastModifiedDate'),tid,md5('object:'||tid||':ContentVersion'),'LastModifiedDate','last_modified_date','{"v":2,"field":{"name":"LastModifiedDate","label":"Last Modified Date","type":"datetime","soapType":"xsd:dateTime","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":false,"unique":false},"options":{"kind":"DateTime"}}',17),
   (md5('field:'||tid||':ContentVersion:LastModifiedById'),tid,md5('object:'||tid||':ContentVersion'),'LastModifiedById','last_modified_by_id','{"v":2,"field":{"name":"LastModifiedById","label":"Last Modified By ID","type":"reference","soapType":"tns:ID","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":18,"precision":0,"scale":0,"digits":0,"referenceTo":["User"],"relationshipName":"LastModifiedBy","relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Lookup"}}',18),
   (md5('field:'||tid||':ContentVersion:SystemModstamp'),tid,md5('object:'||tid||':ContentVersion'),'SystemModstamp','system_modstamp','{"v":2,"field":{"name":"SystemModstamp","label":"System Modstamp","type":"datetime","soapType":"xsd:dateTime","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":false,"unique":false},"options":{"kind":"DateTime"}}',19);
  INSERT INTO sc_catalog.objects(id,tenant_id,api_name,label,plural_label,standard,physical_schema,physical_table,prefix,searchable) VALUES(md5('object:'||tid||':ContentDocumentLink'),tid,'ContentDocumentLink','Content Document Link','Content Document Links',true,'public','content_document_links','06A',false);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES
   (md5('field:'||tid||':ContentDocumentLink:Id'),tid,md5('object:'||tid||':ContentDocumentLink'),'Id','id','{"v":2,"field":{"name":"Id","label":"Id","type":"id","soapType":"tns:ID","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Id"}}',0),
   (md5('field:'||tid||':ContentDocumentLink:IsDeleted'),tid,md5('object:'||tid||':ContentDocumentLink'),'IsDeleted','is_deleted','{"v":2,"field":{"name":"IsDeleted","label":"Deleted","type":"boolean","soapType":"xsd:boolean","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":false,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Checkbox"}}',1),
   (md5('field:'||tid||':ContentDocumentLink:ContentDocumentId'),tid,md5('object:'||tid||':ContentDocumentLink'),'ContentDocumentId','content_document_id','{"v":2,"field":{"name":"ContentDocumentId","label":"Content Document ID","type":"reference","soapType":"tns:ID","nillable":false,"createable":true,"updateable":false,"externalId":false,"length":18,"precision":0,"scale":0,"digits":0,"referenceTo":["ContentDocument"],"relationshipName":"ContentDocument","relationshipOrder":null,"cascadeDelete":true,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Lookup","deleteBehavior":"Cascade","childRelationshipName":"ContentDocumentLinks"}}',2),
   (md5('field:'||tid||':ContentDocumentLink:LinkedEntityId'),tid,md5('object:'||tid||':ContentDocumentLink'),'LinkedEntityId','linked_entity_id','{"v":2,"field":{"name":"LinkedEntityId","label":"Linked Entity ID","type":"reference","soapType":"tns:ID","nillable":false,"createable":true,"updateable":false,"externalId":false,"length":18,"precision":0,"scale":0,"digits":0,"referenceTo":["Account","Contact","Opportunity","OpportunityContactRole","Lead","Product2","Pricebook2","PricebookEntry","OpportunityLineItem","Campaign","CampaignMemberStatus","CampaignMember","Quote","QuoteLineItem","User"],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":true,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Lookup","deleteBehavior":"Cascade","childRelationshipName":"ContentDocumentLinks"}}',3),
   (md5('field:'||tid||':ContentDocumentLink:ShareType'),tid,md5('object:'||tid||':ContentDocumentLink'),'ShareType','share_type','{"v":2,"field":{"name":"ShareType","label":"Share Type","type":"picklist","soapType":"xsd:string","nillable":true,"createable":true,"updateable":true,"externalId":false,"length":40,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[{"active":true,"defaultValue":false,"label":"V","value":"V","validFor":null},{"active":true,"defaultValue":false,"label":"C","value":"C","validFor":null},{"active":true,"defaultValue":false,"label":"I","value":"I","validFor":null}],"restrictedPicklist":true,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Picklist"}}',4),
   (md5('field:'||tid||':ContentDocumentLink:Visibility'),tid,md5('object:'||tid||':ContentDocumentLink'),'Visibility','visibility','{"v":2,"field":{"name":"Visibility","label":"Visibility","type":"picklist","soapType":"xsd:string","nillable":true,"createable":true,"updateable":true,"externalId":false,"length":40,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[{"active":true,"defaultValue":false,"label":"AllUsers","value":"AllUsers","validFor":null},{"active":true,"defaultValue":false,"label":"InternalUsers","value":"InternalUsers","validFor":null},{"active":true,"defaultValue":false,"label":"SharedUsers","value":"SharedUsers","validFor":null}],"restrictedPicklist":true,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Picklist"}}',5),
   (md5('field:'||tid||':ContentDocumentLink:CreatedDate'),tid,md5('object:'||tid||':ContentDocumentLink'),'CreatedDate','created_date','{"v":2,"field":{"name":"CreatedDate","label":"Created Date","type":"datetime","soapType":"xsd:dateTime","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":false,"unique":false},"options":{"kind":"DateTime"}}',6),
   (md5('field:'||tid||':ContentDocumentLink:CreatedById'),tid,md5('object:'||tid||':ContentDocumentLink'),'CreatedById','created_by_id','{"v":2,"field":{"name":"CreatedById","label":"Created By ID","type":"reference","soapType":"tns:ID","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":18,"precision":0,"scale":0,"digits":0,"referenceTo":["User"],"relationshipName":"CreatedBy","relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Lookup"}}',7),
   (md5('field:'||tid||':ContentDocumentLink:LastModifiedDate'),tid,md5('object:'||tid||':ContentDocumentLink'),'LastModifiedDate','last_modified_date','{"v":2,"field":{"name":"LastModifiedDate","label":"Last Modified Date","type":"datetime","soapType":"xsd:dateTime","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":false,"unique":false},"options":{"kind":"DateTime"}}',8),
   (md5('field:'||tid||':ContentDocumentLink:LastModifiedById'),tid,md5('object:'||tid||':ContentDocumentLink'),'LastModifiedById','last_modified_by_id','{"v":2,"field":{"name":"LastModifiedById","label":"Last Modified By ID","type":"reference","soapType":"tns:ID","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":18,"precision":0,"scale":0,"digits":0,"referenceTo":["User"],"relationshipName":"LastModifiedBy","relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Lookup"}}',9),
   (md5('field:'||tid||':ContentDocumentLink:SystemModstamp'),tid,md5('object:'||tid||':ContentDocumentLink'),'SystemModstamp','system_modstamp','{"v":2,"field":{"name":"SystemModstamp","label":"System Modstamp","type":"datetime","soapType":"xsd:dateTime","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":false,"unique":false},"options":{"kind":"DateTime"}}',10);
 END LOOP;
END $$;
