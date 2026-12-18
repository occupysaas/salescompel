-- Once rows disappear on completion. Remember their time so a worker observing
-- the same wall-clock instant cannot materialize the completed occurrence again.
ALTER TABLE sc_catalog.flow_versions ADD COLUMN completed_once_at timestamptz;
GRANT UPDATE (completed_once_at) ON sc_catalog.flow_versions TO salescompel_records;

-- Freeze membership before the interviews start. Batch writes and their
-- position in this occurrence commit together, including on lease recovery.
ALTER TABLE sc_flow.scheduled_items
 ADD COLUMN schedule_records text[],
 ADD COLUMN schedule_offset integer NOT NULL DEFAULT 0;
