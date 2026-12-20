-- Scheduled actions of processes. One whose date is blank waits without a due time.
ALTER TABLE sc_flow.scheduled_items DROP CONSTRAINT scheduled_items_kind_check;
ALTER TABLE sc_flow.scheduled_items ADD CONSTRAINT scheduled_items_kind_check
 CHECK(kind IN ('path','async','schedule','workflow','process'));
ALTER TABLE sc_flow.scheduled_items ALTER COLUMN due_at DROP NOT NULL;
ALTER TABLE sc_flow.scheduled_items ADD CONSTRAINT scheduled_items_due_at_check
 CHECK(due_at IS NOT NULL OR kind='process');
-- A save's flow listing includes every process version with waiting actions.
CREATE INDEX scheduled_items_process_version ON sc_flow.scheduled_items(tenant_id,version_id) WHERE kind='process';
