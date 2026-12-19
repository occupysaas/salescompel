CREATE SCHEMA sc_flow AUTHORIZATION salescompel_owner;
GRANT USAGE ON SCHEMA sc_flow TO salescompel_records;

CREATE TABLE sc_flow.scheduled_items (
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 id varchar(18) NOT NULL,
 kind text NOT NULL CHECK (kind IN ('path','async','schedule')),
 definition_id text NOT NULL,
 version_id text NOT NULL,
 path_name text NOT NULL,
 record_id varchar(18),
 run_as varchar(18) NOT NULL,
 due_at timestamptz NOT NULL,
 state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','running','failed')),
 lease_owner text,
 lease_until timestamptz,
 -- Normally one pending save owns the queue slot. A displaced retry keeps its own slot.
 pending_slot text NOT NULL DEFAULT '',
 reclaims int NOT NULL DEFAULT 0,
 attempts int NOT NULL DEFAULT 0,
 last_error text,
 -- Keep the cadence available even if the flow stops compiling.
 schedule_frequency text,
 schedule_start_date text,
 schedule_start_time text,
 schedule_records text[],
 schedule_offset integer NOT NULL DEFAULT 0,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 CHECK (record_id IS NOT NULL OR kind='schedule'),
 PRIMARY KEY (tenant_id,id)
);
CREATE INDEX scheduled_items_due ON sc_flow.scheduled_items(tenant_id,state,due_at);
CREATE INDEX scheduled_items_record ON sc_flow.scheduled_items(tenant_id,record_id,definition_id);
CREATE INDEX scheduled_items_definition ON sc_flow.scheduled_items(tenant_id,definition_id,state);
CREATE UNIQUE INDEX scheduled_items_pending_path
 ON sc_flow.scheduled_items(tenant_id,definition_id,record_id,path_name,kind,pending_slot) WHERE state='pending';

ALTER TABLE sc_flow.scheduled_items OWNER TO salescompel_owner;
ALTER TABLE sc_flow.scheduled_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE sc_flow.scheduled_items FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sc_flow.scheduled_items
 USING (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''))
 WITH CHECK (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''));
GRANT SELECT, INSERT, UPDATE, DELETE ON sc_flow.scheduled_items TO salescompel_records;
