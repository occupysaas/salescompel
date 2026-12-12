-- Activity links are resolved by the records layer, including during undelete.
CREATE TABLE public.tasks(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 id varchar(18) NOT NULL,
 who_id varchar(18),
 what_id varchar(18),
 who_count integer,
 what_count integer,
 subject varchar(255),
 activity_date date,
 status varchar(255) NOT NULL DEFAULT 'Not Started',
 priority varchar(20) NOT NULL DEFAULT 'Normal',
 is_high_priority boolean NOT NULL DEFAULT false,
 owner_id varchar(18) NOT NULL,
 description text,
 is_deleted boolean NOT NULL DEFAULT false CHECK(is_deleted=false),
 account_id varchar(18),
 is_closed boolean NOT NULL DEFAULT false,
 created_date timestamptz NOT NULL DEFAULT now(),
 created_by_id varchar(18),
 last_modified_date timestamptz NOT NULL DEFAULT now(),
 last_modified_by_id varchar(18),
 system_modstamp timestamptz NOT NULL DEFAULT now(),
 is_archived boolean NOT NULL DEFAULT false,
 call_duration_in_seconds integer,
 call_type varchar(40),
 call_disposition varchar(255),
 call_object varchar(255),
 reminder_date_time timestamptz,
 is_reminder_set boolean NOT NULL DEFAULT false,
 recurrence_activity_id varchar(18),
 is_recurrence boolean NOT NULL DEFAULT false,
 recurrence_start_date_only date,
 recurrence_end_date_only date,
 recurrence_time_zone_sid_key varchar(40),
 recurrence_type varchar(40),
 recurrence_interval integer,
 recurrence_day_of_week_mask integer,
 recurrence_day_of_month integer,
 recurrence_instance varchar(40),
 recurrence_month_of_year varchar(40),
 recurrence_regenerated_type varchar(40),
 task_subtype varchar(40),
 completed_date_time timestamptz,
 FOREIGN KEY(tenant_id,owner_id) REFERENCES sc_setup.users(tenant_id,id) ON DELETE RESTRICT,
 PRIMARY KEY(tenant_id,id)
);
CREATE INDEX tasks_who ON public.tasks(tenant_id,who_id);
CREATE INDEX tasks_what ON public.tasks(tenant_id,what_id);
CREATE INDEX tasks_account ON public.tasks(tenant_id,account_id);

CREATE TABLE public.events(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 id varchar(18) NOT NULL,
 who_id varchar(18),
 what_id varchar(18),
 who_count integer,
 what_count integer,
 subject varchar(255),
 location varchar(255),
 is_all_day_event boolean NOT NULL DEFAULT false,
 activity_date_time timestamptz,
 activity_date date,
 duration_in_minutes integer,
 start_date_time timestamptz,
 end_date_time timestamptz,
 end_date date,
 description text,
 account_id varchar(18),
 owner_id varchar(18) NOT NULL,
 is_private boolean NOT NULL DEFAULT false,
 show_as varchar(40) DEFAULT 'Busy',
 is_deleted boolean NOT NULL DEFAULT false CHECK(is_deleted=false),
 is_child boolean NOT NULL DEFAULT false,
 is_group_event boolean NOT NULL DEFAULT false,
 group_event_type varchar(40) DEFAULT '0',
 created_date timestamptz NOT NULL DEFAULT now(),
 created_by_id varchar(18),
 last_modified_date timestamptz NOT NULL DEFAULT now(),
 last_modified_by_id varchar(18),
 system_modstamp timestamptz NOT NULL DEFAULT now(),
 is_archived boolean NOT NULL DEFAULT false,
 recurrence_activity_id varchar(18),
 is_recurrence boolean NOT NULL DEFAULT false,
 recurrence_start_date_time timestamptz,
 recurrence_end_date_only date,
 recurrence_time_zone_sid_key varchar(40),
 recurrence_type varchar(40),
 recurrence_interval integer,
 recurrence_day_of_week_mask integer,
 recurrence_day_of_month integer,
 recurrence_instance varchar(40),
 recurrence_month_of_year varchar(40),
 reminder_date_time timestamptz,
 is_reminder_set boolean NOT NULL DEFAULT false,
 event_subtype varchar(40),
 is_recurrence2_exclusion boolean NOT NULL DEFAULT false,
 recurrence2_pattern_text text,
 recurrence2_pattern_version varchar(40),
 is_recurrence2 boolean NOT NULL DEFAULT false,
 is_recurrence2_exception boolean NOT NULL DEFAULT false,
 recurrence2_pattern_start_date timestamptz,
 recurrence2_pattern_time_zone varchar(255),
 FOREIGN KEY(tenant_id,owner_id) REFERENCES sc_setup.users(tenant_id,id) ON DELETE RESTRICT,
 PRIMARY KEY(tenant_id,id)
);
CREATE INDEX events_who ON public.events(tenant_id,who_id);
CREATE INDEX events_what ON public.events(tenant_id,what_id);
CREATE INDEX events_account ON public.events(tenant_id,account_id);

CREATE TABLE public.notes(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 id varchar(18) NOT NULL,
 is_deleted boolean NOT NULL DEFAULT false CHECK(is_deleted=false),
 parent_id varchar(18) NOT NULL,
 title varchar(80) NOT NULL,
 is_private boolean NOT NULL DEFAULT false,
 body text,
 owner_id varchar(18) NOT NULL,
 created_date timestamptz NOT NULL DEFAULT now(),
 created_by_id varchar(18),
 last_modified_date timestamptz NOT NULL DEFAULT now(),
 last_modified_by_id varchar(18),
 system_modstamp timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(tenant_id,owner_id) REFERENCES sc_setup.users(tenant_id,id) ON DELETE RESTRICT,
 PRIMARY KEY(tenant_id,id)
);
CREATE INDEX notes_parent ON public.notes(tenant_id,parent_id);

-- Bin twins, shaped as in 0020.
DO $$
DECLARE t text; col text; bin text; alter_sql text;
BEGIN
 FOREACH t IN ARRAY ARRAY['tasks','events','notes'] LOOP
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
 FOREACH r IN ARRAY ARRAY['public.tasks','public.events','public.notes','sc_bin.tasks','sc_bin.events','sc_bin.notes'] LOOP
  EXECUTE format('ALTER TABLE %s OWNER TO salescompel_owner',r);
  EXECUTE format('ALTER TABLE %s ENABLE ROW LEVEL SECURITY',r);
  EXECUTE format('ALTER TABLE %s FORCE ROW LEVEL SECURITY',r);
  EXECUTE format('CREATE POLICY tenant_isolation ON %s USING(tenant_id=nullif(current_setting(''salescompel.tenant_id'',true),'''')) WITH CHECK(tenant_id=nullif(current_setting(''salescompel.tenant_id'',true),''''))',r);
  EXECUTE format('GRANT SELECT,INSERT,UPDATE,DELETE ON %s TO salescompel_records',r);
 END LOOP;
END $$;
