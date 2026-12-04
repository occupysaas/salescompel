-- Startup needs tenant IDs only; catalog and record reads remain subject to
-- forced tenant RLS. Do not grant runtime access to any other tenant columns,
-- owner membership or BYPASSRLS. This number is finalized at merge time.
GRANT SELECT(id) ON public.tenants TO salescompel_records;
