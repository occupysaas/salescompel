-- Plan 30. Record lifecycle storage for the record tables that exist now:
-- the shared standard tables and every custom object's table. Each gains the
-- audit columns and is_deleted, and a twin in sc_bin with the same columns
-- (no constraints except NOT NULL on tenant_id and id, the primary key
-- (tenant_id, id), and a cascading foreign key to the tenant, no other unique
-- indexes) plus the bin columns. The bin shape lives in two places: here and createBinTable in internal/metadata/bin_ddl.go,
-- which builds new custom objects' bin tables. A change to one must change the
-- other (TestBinTablesMatchLive, TestRecordLifecycleUpgrade).
CREATE SCHEMA sc_bin AUTHORIZATION salescompel_owner;
GRANT USAGE ON SCHEMA sc_bin TO salescompel_records;

-- Contact.AccountId and Opportunity.AccountId cascade (maintainer, 2026-12-08).
DO $$
DECLARE r record;
BEGIN
 FOR r IN SELECT c.conrelid::regclass AS rel,c.conname FROM pg_constraint c
  WHERE c.contype='f' AND c.confrelid='public.accounts'::regclass AND c.conrelid IN ('public.contacts'::regclass,'public.opportunities'::regclass)
   AND (SELECT array_agg(a.attname::text ORDER BY a.attname) FROM pg_attribute a WHERE a.attrelid=c.conrelid AND a.attnum=ANY(c.conkey))=ARRAY['account_id','tenant_id'] LOOP
  EXECUTE format('ALTER TABLE %s DROP CONSTRAINT %I, ADD CONSTRAINT %I FOREIGN KEY(tenant_id,account_id) REFERENCES public.accounts(tenant_id,id) ON DELETE CASCADE',r.rel,r.conname,r.conname);
 END LOOP;
END $$;

DO $$
DECLARE r record; col text; bin text; alter_sql text;
BEGIN
 FOR r IN SELECT 'public' AS s,t FROM unnest(ARRAY['accounts','contacts','opportunities','opportunity_contact_roles','opportunity_history','leads',
   'products','pricebooks','pricebook_entries','opportunity_line_items','campaigns','campaign_member_statuses','campaign_members','quotes','quote_line_items']) AS t
  UNION ALL SELECT 'sc_records',c.relname::text FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='sc_records' AND c.relkind='r'
  ORDER BY 1,2 LOOP
  EXECUTE format('ALTER TABLE %I.%I ADD COLUMN IF NOT EXISTS created_date timestamptz NOT NULL DEFAULT now(),ADD COLUMN IF NOT EXISTS created_by_id varchar(18),'
   'ADD COLUMN IF NOT EXISTS last_modified_date timestamptz NOT NULL DEFAULT now(),ADD COLUMN IF NOT EXISTS last_modified_by_id varchar(18),'
   'ADD COLUMN IF NOT EXISTS system_modstamp timestamptz NOT NULL DEFAULT now(),ADD COLUMN IF NOT EXISTS is_deleted boolean NOT NULL DEFAULT false CHECK(is_deleted=false)',r.s,r.t);
  bin := format('sc_bin.%I',r.t);
  EXECUTE format('CREATE TABLE %s(LIKE %I.%I)',bin,r.s,r.t);
  alter_sql := '';
  FOR col IN SELECT attname FROM pg_attribute WHERE attrelid=bin::regclass AND attnum>0 AND NOT attisdropped AND attnotnull AND attname NOT IN ('tenant_id','id') ORDER BY attnum LOOP
   alter_sql := alter_sql||format('ALTER COLUMN %I DROP NOT NULL,',col);
  END LOOP;
  EXECUTE format('ALTER TABLE %s %sADD COLUMN deleted_date timestamptz NOT NULL,ADD COLUMN deleted_by_id varchar(18) NOT NULL,'
   'ADD COLUMN delete_root varchar(18) NOT NULL,ADD COLUMN restore_links jsonb,ADD PRIMARY KEY(tenant_id,id),'
   'ADD FOREIGN KEY(tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE',bin,alter_sql);
  EXECUTE format('CREATE INDEX ON %s(tenant_id,deleted_date)',bin);
  EXECUTE format('CREATE INDEX ON %s(tenant_id,delete_root)',bin);
  EXECUTE format('ALTER TABLE %s OWNER TO salescompel_owner',bin);
  EXECUTE format('ALTER TABLE %s ENABLE ROW LEVEL SECURITY',bin);
  EXECUTE format('ALTER TABLE %s FORCE ROW LEVEL SECURITY',bin);
  EXECUTE format('CREATE POLICY tenant_isolation ON %s USING(tenant_id=nullif(current_setting(''salescompel.tenant_id'',true),'''')) WITH CHECK(tenant_id=nullif(current_setting(''salescompel.tenant_id'',true),''''))',bin);
  EXECUTE format('GRANT SELECT,INSERT,UPDATE,DELETE ON %s TO salescompel_records',bin);
 END LOOP;
END $$;

-- Backfill per tenant. Timestamps: one value per row, the creation time where
-- the table had one (OpportunityHistory, CampaignMember), else the migration
-- time. Users: the existing creator, else the row's owner, else the tenant's
-- default owner (first active System Administrator by ID, else first active
-- user, as migration 8). The user columns stay nullable until the write path
-- stamps them.
DO $$
DECLARE tid text; def varchar(18); r record; owner text;
BEGIN
 FOR tid IN SELECT id FROM public.tenants ORDER BY id LOOP
  PERFORM set_config('salescompel.tenant_id',tid,true);
  SELECT u.id INTO def FROM sc_setup.users u JOIN sc_setup.profiles p ON p.tenant_id=u.tenant_id AND p.id=u.profile_id
   WHERE u.tenant_id=tid AND u.is_active ORDER BY (p.name='System Administrator') DESC,u.id LIMIT 1;
  FOR r IN SELECT 'public' AS s,t FROM unnest(ARRAY['accounts','contacts','opportunities','opportunity_contact_roles','opportunity_history','leads',
    'products','pricebooks','pricebook_entries','opportunity_line_items','campaigns','campaign_member_statuses','campaign_members','quotes','quote_line_items']) AS t
   UNION ALL SELECT 'sc_records',c.relname::text FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='sc_records' AND c.relkind='r'
   ORDER BY 1,2 LOOP
   owner := CASE WHEN EXISTS(SELECT FROM pg_attribute WHERE attrelid=format('%I.%I',r.s,r.t)::regclass AND attname='owner_id' AND NOT attisdropped) THEN 'owner_id' ELSE 'NULL' END;
   EXECUTE format('UPDATE %I.%I SET created_by_id=coalesce(created_by_id,%s,$1),last_modified_by_id=coalesce(last_modified_by_id,created_by_id,%s,$1),'
    'last_modified_date=created_date,system_modstamp=created_date WHERE tenant_id=$2',r.s,r.t,owner,owner)
    USING def,tid;
  END LOOP;
 END LOOP;
END $$;

-- Catalog rows for tenants with a catalog: the six audit fields on every
-- record object (keep in step with metadata.AuditFields and withAuditFields;
-- TestCatalogSeedParity). IsDeleted goes right after Id, the others last in
-- this order; audit fields an object already has keep their definition and
-- become defaulted on create. Contact.AccountId and Opportunity.AccountId
-- cascade.
DO $$
DECLARE tid text; obj record; a record; at integer;
BEGIN
 FOR tid IN SELECT id FROM public.tenants ORDER BY id LOOP
  PERFORM set_config('salescompel.tenant_id',tid,true);
  CONTINUE WHEN NOT EXISTS(SELECT FROM sc_catalog.revisions WHERE tenant_id=tid);
  FOR obj IN SELECT id,api_name FROM sc_catalog.objects WHERE tenant_id=tid AND physical_schema<>'sc_setup' ORDER BY api_name LOOP
   UPDATE sc_catalog.fields SET definition=jsonb_set(definition,'{field,defaultedOnCreate}','true')
    WHERE tenant_id=tid AND object_id=obj.id AND api_name IN ('CreatedDate','CreatedById','LastModifiedDate','LastModifiedById','SystemModstamp','IsDeleted')
     AND NOT (definition->'field'->>'createable')::boolean;
   FOR a IN SELECT * FROM (VALUES
    (1,'IsDeleted','is_deleted','{"v":2,"field":{"name":"IsDeleted","label":"Deleted","type":"boolean","soapType":"xsd:boolean","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":false,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Checkbox"}}'),
    (2,'CreatedDate','created_date','{"v":2,"field":{"name":"CreatedDate","label":"Created Date","type":"datetime","soapType":"xsd:dateTime","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":false,"unique":false},"options":{"kind":"DateTime"}}'),
    (3,'CreatedById','created_by_id','{"v":2,"field":{"name":"CreatedById","label":"Created By ID","type":"reference","soapType":"tns:ID","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":18,"precision":0,"scale":0,"digits":0,"referenceTo":["User"],"relationshipName":"CreatedBy","relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Lookup"}}'),
    (4,'LastModifiedDate','last_modified_date','{"v":2,"field":{"name":"LastModifiedDate","label":"Last Modified Date","type":"datetime","soapType":"xsd:dateTime","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":false,"unique":false},"options":{"kind":"DateTime"}}'),
    (5,'LastModifiedById','last_modified_by_id','{"v":2,"field":{"name":"LastModifiedById","label":"Last Modified By ID","type":"reference","soapType":"tns:ID","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":18,"precision":0,"scale":0,"digits":0,"referenceTo":["User"],"relationshipName":"LastModifiedBy","relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Lookup"}}'),
    (6,'SystemModstamp','system_modstamp','{"v":2,"field":{"name":"SystemModstamp","label":"System Modstamp","type":"datetime","soapType":"xsd:dateTime","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":false,"unique":false},"options":{"kind":"DateTime"}}')
    ) v(n,name,col,def) ORDER BY n LOOP
    CONTINUE WHEN EXISTS(SELECT FROM sc_catalog.fields WHERE tenant_id=tid AND object_id=obj.id AND lower(api_name)=lower(a.name));
    IF a.name='IsDeleted' THEN
     SELECT coalesce(max(ordinal) FILTER(WHERE api_name='Id'),-1)+1 INTO at FROM sc_catalog.fields WHERE tenant_id=tid AND object_id=obj.id;
     UPDATE sc_catalog.fields SET ordinal=ordinal+1 WHERE tenant_id=tid AND object_id=obj.id AND ordinal>=at;
    ELSE
     SELECT coalesce(max(ordinal),-1)+1 INTO at FROM sc_catalog.fields WHERE tenant_id=tid AND object_id=obj.id;
    END IF;
    INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal)
     VALUES(md5('field:'||tid||':'||obj.api_name||':'||a.name),tid,obj.id,a.name,a.col,a.def::jsonb,at);
   END LOOP;
  END LOOP;
  UPDATE sc_catalog.fields f SET definition=jsonb_set(jsonb_set(jsonb_set(f.definition,'{options,deleteBehavior}','"Cascade"'),'{field,cascadeDelete}','true'),'{field,restrictedDelete}','false')
   FROM sc_catalog.objects o WHERE o.tenant_id=f.tenant_id AND o.id=f.object_id AND f.tenant_id=tid AND o.api_name IN ('Contact','Opportunity') AND f.api_name='AccountId';
 END LOOP;
END $$;

-- API request counting (D30-26, D30-27): today's count per tenant (UTC day)
-- and the tenant's daily maximum, 15,000 as observed for a Base-reporting org.
ALTER TABLE sc_catalog.settings ADD COLUMN daily_api_requests integer NOT NULL DEFAULT 15000 CHECK(daily_api_requests>0);
CREATE TABLE sc_setup.api_usage(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 day date NOT NULL,
 requests bigint NOT NULL DEFAULT 0,
 PRIMARY KEY(tenant_id,day)
);
ALTER TABLE sc_setup.api_usage OWNER TO salescompel_owner;
ALTER TABLE sc_setup.api_usage ENABLE ROW LEVEL SECURITY;
ALTER TABLE sc_setup.api_usage FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sc_setup.api_usage USING(tenant_id=nullif(current_setting('salescompel.tenant_id',true),'')) WITH CHECK(tenant_id=nullif(current_setting('salescompel.tenant_id',true),''));
GRANT SELECT,INSERT,UPDATE,DELETE ON sc_setup.api_usage TO salescompel_records;

-- The tenant's creation time, the earliestDateAvailable of getUpdated and
-- getDeleted (D30-19). Tenants that exist now get the time of this upgrade,
-- which is when replication of changes became available to them.
ALTER TABLE sc_catalog.settings ADD COLUMN created_at timestamptz NOT NULL DEFAULT now();

-- What the recycle bin has physically removed (D30-19): per tenant and
-- object, the deleted_date of the newest rows a purge or Empty Recycle Bin took
-- out of the bin; getDeleted reads max(purged_through) and refuses an earlier
-- start. Insert-only with a surrogate key, so writers never wait on each other
-- (an upsert on (tenant, object) would lock a row until commit and deadlock
-- two Empty calls that reach objects in opposite orders).
CREATE TABLE sc_setup.bin_purged(
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 object_name text NOT NULL,
 purged_through timestamptz NOT NULL
);
CREATE INDEX ON sc_setup.bin_purged(tenant_id,object_name,purged_through DESC);
ALTER TABLE sc_setup.bin_purged OWNER TO salescompel_owner;
ALTER TABLE sc_setup.bin_purged ENABLE ROW LEVEL SECURITY;
ALTER TABLE sc_setup.bin_purged FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sc_setup.bin_purged USING(tenant_id=nullif(current_setting('salescompel.tenant_id',true),'')) WITH CHECK(tenant_id=nullif(current_setting('salescompel.tenant_id',true),''));
GRANT SELECT,INSERT,UPDATE,DELETE ON sc_setup.bin_purged TO salescompel_records;
