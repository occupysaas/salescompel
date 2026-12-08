-- Plan 30. Record lifecycle storage for the record tables that exist now:
-- the shared standard tables and every custom object's table. Each gains the
-- audit columns and is_deleted, and a twin in sc_bin with the same columns
-- (no constraints except NOT NULL on tenant_id and id, no foreign keys, no
-- unique indexes) plus the bin columns. The shape matches
-- metadata.CreateRecordTable, which builds new custom objects' tables.
-- Plan 30 Task 3 extends this file with the backfill and catalog rows.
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
   'ADD COLUMN delete_root varchar(18) NOT NULL,ADD COLUMN restore_links jsonb,ADD PRIMARY KEY(tenant_id,id)',bin,alter_sql);
  EXECUTE format('CREATE INDEX ON %s(tenant_id,deleted_date)',bin);
  EXECUTE format('CREATE INDEX ON %s(tenant_id,delete_root)',bin);
  EXECUTE format('ALTER TABLE %s OWNER TO salescompel_owner',bin);
  EXECUTE format('ALTER TABLE %s ENABLE ROW LEVEL SECURITY',bin);
  EXECUTE format('ALTER TABLE %s FORCE ROW LEVEL SECURITY',bin);
  EXECUTE format('CREATE POLICY tenant_isolation ON %s USING(tenant_id=nullif(current_setting(''salescompel.tenant_id'',true),'''')) WITH CHECK(tenant_id=nullif(current_setting(''salescompel.tenant_id'',true),''''))',bin);
  EXECUTE format('GRANT SELECT,INSERT,UPDATE,DELETE ON %s TO salescompel_records',bin);
 END LOOP;
END $$;
