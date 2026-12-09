-- Plan 30 (D30-19): the tenant's creation time, the earliestDateAvailable of
-- getUpdated and getDeleted. Tenants that exist now get the time of this
-- upgrade, which is when replication of changes became available to them.
ALTER TABLE sc_catalog.settings ADD COLUMN created_at timestamptz NOT NULL DEFAULT now();
