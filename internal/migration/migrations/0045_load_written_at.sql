-- Older loads have only the run's finish time. Unfinished runs have no
-- conflict baseline until the loader writes the record again.
ALTER TABLE sc_load.id_map ADD COLUMN written_at timestamptz;

UPDATE sc_load.id_map SET written_at = r.finished_at
FROM sc_load.runs r
WHERE r.id = id_map.run_id AND r.state = 'complete';

-- A missed record GET can name its replacement under the tenant policy.
GRANT USAGE ON SCHEMA sc_load TO salescompel_records;
GRANT SELECT (tenant_id, source_id, target_id, loaded_at) ON sc_load.id_map TO salescompel_records;

-- Preserve the target and its SystemModstamp at the conflict decision.
-- A later edit or overwrite must not change a regenerated report.
ALTER TABLE sc_load.row_outcomes
 ADD COLUMN target_id char(18),
 ADD COLUMN edited_at timestamptz;
