-- Older loads have only the run's finish time. Unfinished runs have no
-- conflict baseline until the loader writes the record again.
ALTER TABLE sc_load.id_map ADD COLUMN written_at timestamptz;

-- id_map and runs force the tenant policy and the migration login doesn't
-- bypass it, so the backfill sets each tenant in turn (as 0022 does).
-- Rows of an abandoned run take the finish time of the completed run that
-- took it over (the first one of its source org after it, see ownRunsSQL
-- in internal/load); an abandoned run nobody completed keeps null.
DO $$
DECLARE tid text;
BEGIN
 FOR tid IN SELECT id FROM public.tenants ORDER BY id LOOP
  PERFORM set_config('salescompel.tenant_id',tid,true);
  UPDATE sc_load.id_map m SET written_at=r.finished_at
  FROM sc_load.runs r
  WHERE r.tenant_id=m.tenant_id AND r.id=m.run_id AND r.state='complete';
  UPDATE sc_load.id_map m SET written_at=(SELECT c.finished_at FROM sc_load.runs c
    WHERE c.tenant_id=a.tenant_id AND c.source_org=a.source_org AND c.state='complete' AND c.created_at>a.created_at
    ORDER BY c.created_at LIMIT 1)
  FROM sc_load.runs a
  WHERE a.tenant_id=m.tenant_id AND a.id=m.run_id AND a.state='abandoned';
 END LOOP;
 PERFORM set_config('salescompel.tenant_id','',true);
END $$;

-- REST looks up an old ID without its source org; the primary key leads
-- with source_org, so without this every missed GET scans the table.
CREATE INDEX ON sc_load.id_map(tenant_id,source_id);

-- A missed record GET can name its replacement under the tenant policy.
GRANT USAGE ON SCHEMA sc_load TO salescompel_records;
GRANT SELECT (tenant_id, source_id, target_id, loaded_at) ON sc_load.id_map TO salescompel_records;

-- Preserve the target and its SystemModstamp at the conflict decision.
-- A later edit or overwrite must not change a regenerated report.
ALTER TABLE sc_load.row_outcomes
 ADD COLUMN target_id char(18),
 ADD COLUMN edited_at timestamptz;
