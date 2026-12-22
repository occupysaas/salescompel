-- Scheduled actions of processes. One whose date is blank waits without a due time.
ALTER TABLE sc_flow.scheduled_items DROP CONSTRAINT scheduled_items_kind_check;
ALTER TABLE sc_flow.scheduled_items ADD CONSTRAINT scheduled_items_kind_check
 CHECK(kind IN ('path','async','schedule','workflow','process'));
ALTER TABLE sc_flow.scheduled_items ALTER COLUMN due_at DROP NOT NULL;
ALTER TABLE sc_flow.scheduled_items ADD CONSTRAINT scheduled_items_due_at_check
 CHECK(due_at IS NOT NULL OR kind='process');
-- A save's flow listing includes every process version with waiting actions.
CREATE INDEX scheduled_items_process_version ON sc_flow.scheduled_items(tenant_id,version_id) WHERE kind='process';
-- A save must not wait for the queue lock of a running process action.
-- Keep cancellation requests for locked items independently of that lock.
-- There is no foreign key to scheduled_items: its row may be locked or gone.
CREATE TABLE sc_flow.process_cancellations (
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 item_id varchar(18) NOT NULL,
 id uuid NOT NULL DEFAULT gen_random_uuid(),
 PRIMARY KEY (tenant_id,item_id,id)
);
ALTER TABLE sc_flow.process_cancellations OWNER TO salescompel_owner;
ALTER TABLE sc_flow.process_cancellations ENABLE ROW LEVEL SECURITY;
ALTER TABLE sc_flow.process_cancellations FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sc_flow.process_cancellations
 USING (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''))
 WITH CHECK (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''));
GRANT SELECT, INSERT, UPDATE, DELETE ON sc_flow.process_cancellations TO salescompel_records;
