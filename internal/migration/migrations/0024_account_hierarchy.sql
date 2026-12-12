-- Plan 57. The account hierarchy (docs/compat/plan-57-account-hierarchy.md):
-- Account.ParentId, a lookup to Account that a delete of the parent clears.
-- The write path keeps it acyclic (internal/records/account_hierarchy.go).
ALTER TABLE public.accounts ADD COLUMN parent_id varchar(18),
 ADD CONSTRAINT accounts_parent_id_fkey FOREIGN KEY(tenant_id,parent_id) REFERENCES public.accounts(tenant_id,id) ON DELETE SET NULL (parent_id);
CREATE INDEX accounts_parent ON public.accounts(tenant_id,parent_id);
ALTER TABLE sc_bin.accounts ADD COLUMN parent_id varchar(18);

CREATE FUNCTION sc_setup.account_hierarchy_seed_id(p_prefix text) RETURNS varchar
 LANGUAGE sql VOLATILE SET search_path = pg_catalog AS $f$
 SELECT (p_prefix||b||sc_setup.id_checksum(p_prefix||b))::varchar FROM (SELECT string_agg(substr('0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ',(floor(random()*62))::int+1,1),'') AS b FROM generate_series(1,12)) g
$f$;
DO $$
DECLARE tid text; obj text; at integer;
BEGIN
 FOR tid IN SELECT id FROM public.tenants ORDER BY id LOOP
  PERFORM set_config('salescompel.tenant_id',tid,true);
  -- A tenant without a catalog is seeded in full when it is provisioned.
  CONTINUE WHEN NOT EXISTS(SELECT FROM sc_catalog.revisions WHERE tenant_id=tid);
  SELECT id INTO obj FROM sc_catalog.objects WHERE tenant_id=tid AND api_name='Account';
  -- The field follows OwnerId, as SeedTenant places it (internal/metadata/seed.go).
  SELECT ordinal+1 INTO at FROM sc_catalog.fields WHERE tenant_id=tid AND object_id=obj AND api_name='OwnerId';
  UPDATE sc_catalog.fields SET ordinal=ordinal+1 WHERE tenant_id=tid AND object_id=obj AND ordinal>=at;
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal)
   VALUES(md5('field:'||tid||':Account:ParentId'),tid,obj,'ParentId','parent_id','{"v":2,"field":{"name":"ParentId","label":"Parent Account ID","type":"reference","soapType":"tns:ID","nillable":true,"createable":true,"updateable":true,"externalId":false,"length":18,"precision":0,"scale":0,"digits":0,"referenceTo":["Account"],"relationshipName":"Parent","relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Lookup","deleteBehavior":"SetNull","childRelationshipName":"ChildAccounts"}}',at);
  -- Only the seeded profiles' own permission sets receive the new grant.
  INSERT INTO sc_setup.field_permissions(id,tenant_id,parent_id,sobject_type,field,permissions_read,permissions_edit)
   SELECT sc_setup.account_hierarchy_seed_id('01k'),p.tenant_id,s.id,'Account','Account.ParentId',true,p.name='Standard User'
   FROM sc_setup.profiles p JOIN sc_setup.permission_sets s ON s.tenant_id=p.tenant_id AND s.id=p.permission_set_id AND s.profile_id=p.id AND s.is_owned_by_profile
   WHERE p.tenant_id=tid AND p.name IN ('Standard User','Read Only')
    AND EXISTS(SELECT FROM sc_setup.object_permissions op WHERE op.tenant_id=p.tenant_id AND op.parent_id=s.id AND op.sobject_type='Account');
  -- A layout the tenant has not edited gains the field and the related list.
  UPDATE sc_setup.layouts l SET body='{"version":1,"detailSections":[{"heading":"Account Information","useHeading":true,"columns":2,"rows":[["Name","OwnerId"],["ParentId","Phone"],["Website","Type"],["Industry","Compat_Text__c"],["Compat_Key__c","Fax"],["AnnualRevenue","NumberOfEmployees"],["Description"]]},{"heading":"Address Information","useHeading":true,"columns":2,"rows":[["BillingAddress","ShippingAddress"]]}],"editSections":[],"relatedLists":[{"relationship":"Contacts","columns":["Name","Title","Email","Phone"],"sort":"Name","limit":5},{"relationship":"Opportunities","columns":["Name","StageName","CloseDate","Amount"],"sort":"CloseDate","limit":5},{"label":"Child Accounts","relationship":"ChildAccounts","columns":["Name","Type","Phone"],"sort":"Name","limit":5}]}'::jsonb
   WHERE l.tenant_id=tid AND l.object_id=obj AND l.name='Account Layout' AND l.body='{"version":1,"detailSections":[{"heading":"Account Information","useHeading":true,"columns":2,"rows":[["Name","OwnerId"],["Phone","Website"],["Type","Industry"],["Compat_Text__c","Compat_Key__c"],["Fax","AnnualRevenue"],["NumberOfEmployees","Description"]]},{"heading":"Address Information","useHeading":true,"columns":2,"rows":[["BillingAddress","ShippingAddress"]]}],"editSections":[],"relatedLists":[{"relationship":"Contacts","columns":["Name","Title","Email","Phone"],"sort":"Name","limit":5},{"relationship":"Opportunities","columns":["Name","StageName","CloseDate","Amount"],"sort":"CloseDate","limit":5}]}'::jsonb;
 END LOOP;
END $$;
DROP FUNCTION sc_setup.account_hierarchy_seed_id(text);
