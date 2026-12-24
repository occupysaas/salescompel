-- PersonHasOptedOutOfEmail is a checkbox that is never blank, false by
-- default, as HasOptedOutOfEmail is on Contact (review of #221; D80-23).
-- 0046 gave person accounts false and left business accounts blank. Every
-- live and binned account that is still blank reads false from now on, so a
-- binned one can be restored. The bin column stays nullable, as the bin
-- convention (0020) has it for a record's own columns.
DO $$
DECLARE tid text;
BEGIN
 FOR tid IN SELECT id FROM public.tenants ORDER BY id LOOP
  PERFORM set_config('salescompel.tenant_id',tid,true);
  UPDATE public.accounts SET person_has_opted_out_of_email=false
   WHERE tenant_id=tid AND person_has_opted_out_of_email IS NULL;
  UPDATE sc_bin.accounts SET person_has_opted_out_of_email=false
   WHERE tenant_id=tid AND person_has_opted_out_of_email IS NULL;
 END LOOP;
END $$;
ALTER TABLE public.accounts ALTER COLUMN person_has_opted_out_of_email SET DEFAULT false,
 ALTER COLUMN person_has_opted_out_of_email SET NOT NULL;
