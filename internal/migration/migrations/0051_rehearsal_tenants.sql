-- Plan 85: a tenant made by a cutover rehearsal. Its flows and mail are
-- paused, and only such a tenant can be deleted by `salescompel cutover
-- cleanup`. Only the owner can set the mark.
ALTER TABLE public.tenants ADD COLUMN rehearsal boolean NOT NULL DEFAULT false;
GRANT SELECT(rehearsal) ON public.tenants TO salescompel_records;
