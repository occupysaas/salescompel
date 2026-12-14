-- Plan 48, D48-05 and D48-11 (docs/compat/plan-48-security-review.md).
-- A tenant's requests of one day are counted in up to 16 rows, so requests
-- that arrive together wait for the same row less often (G30-39). Existing rows
-- become shard 0 and keep their count.
ALTER TABLE sc_setup.api_usage ADD COLUMN shard smallint NOT NULL DEFAULT 0 CHECK(shard BETWEEN 0 AND 15);
ALTER TABLE sc_setup.api_usage DROP CONSTRAINT api_usage_pkey, ADD PRIMARY KEY(tenant_id,day,shard);

-- The tenant's daily Bulk maxima; NULL is the default that /limits reports.
ALTER TABLE sc_catalog.settings
 ADD COLUMN daily_bulk_batches integer CHECK(daily_bulk_batches>0),
 ADD COLUMN daily_bulk_query_jobs integer CHECK(daily_bulk_query_jobs>0);
