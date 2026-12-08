-- Observed trial default, 2026-12-02. Keep existing stage IDs and data rows.
ALTER TABLE sc_setup.opportunity_stages
 ALTER COLUMN sort_order DROP NOT NULL,
 ALTER COLUMN default_probability DROP NOT NULL;

DO $$
DECLARE tid text;
BEGIN
 FOR tid IN SELECT id FROM public.tenants ORDER BY id LOOP
  PERFORM set_config('salescompel.tenant_id',tid,true);
  -- A tenant without a catalog is seeded in full when it is provisioned.
  CONTINUE WHEN NOT EXISTS(SELECT FROM sc_catalog.revisions WHERE tenant_id=tid);
  UPDATE sc_setup.opportunity_stages
   SET api_name='Id. Decision Makers',master_label='Id. Decision Makers'
   WHERE tenant_id=tid AND api_name='ID Decision Makers';
  -- Clear the classic orders first, avoiding the tenant/order unique constraint.
  UPDATE sc_setup.opportunity_stages
   SET is_active=false,sort_order=NULL,default_probability=NULL,
       is_closed=false,is_won=false,forecast_category_name='Closed'
   WHERE tenant_id=tid AND api_name IN
    ('Prospecting','Qualification','Needs Analysis','Value Proposition',
     'Id. Decision Makers','Perception Analysis','Proposal/Price Quote','Negotiation/Review');
  UPDATE sc_setup.opportunity_stages
   SET sort_order=CASE api_name WHEN 'Closed Won' THEN 5 ELSE 6 END
   WHERE tenant_id=tid AND api_name IN ('Closed Won','Closed Lost');
  INSERT INTO sc_setup.opportunity_stages
   (tenant_id,id,api_name,master_label,sort_order,default_probability,is_closed,is_won,forecast_category_name,is_active)
   SELECT tid,'01J'||left(md5(tid||':stage:'||name),12)||'EAA',name,name,position,probability,false,false,'Pipeline',true
   FROM (VALUES ('Qualify',1,10),('Meet & Present',2,25),('Propose',3,50),('Negotiate',4,75)) s(name,position,probability);
  UPDATE sc_catalog.fields f
   SET definition=jsonb_set(jsonb_set(f.definition,'{field,restrictedPicklist}','false'::jsonb),
    '{field,picklistValues}',(SELECT jsonb_agg(jsonb_build_object(
     'active',true,'defaultValue',false,'label',master_label,'value',api_name,'validFor',NULL) ORDER BY sort_order)
     FROM sc_setup.opportunity_stages WHERE tenant_id=tid AND is_active))
   FROM sc_catalog.objects o
   WHERE f.tenant_id=tid AND o.tenant_id=f.tenant_id AND o.id=f.object_id
    AND o.api_name IN ('Opportunity','OpportunityHistory') AND f.api_name='StageName';
  UPDATE sc_catalog.fields f SET definition=jsonb_set(f.definition,'{field,nillable}','true'::jsonb)
   FROM sc_catalog.objects o
   WHERE f.tenant_id=tid AND o.tenant_id=f.tenant_id AND o.id=f.object_id
    AND o.api_name='OpportunityStage' AND f.api_name IN ('SortOrder','DefaultProbability');
 END LOOP;
END $$;
