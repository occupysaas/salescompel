CREATE TABLE sc_setup.layouts(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 id varchar(18) NOT NULL CHECK(length(id)=18 AND left(id,3)='00h'),
 object_id text NOT NULL,
 name varchar(255) NOT NULL,
 body jsonb NOT NULL,
 PRIMARY KEY(tenant_id,id),
 UNIQUE(tenant_id,object_id,name),
 UNIQUE(tenant_id,object_id,id),
 FOREIGN KEY(tenant_id,object_id) REFERENCES sc_catalog.objects(tenant_id,id) ON DELETE CASCADE
);
CREATE TABLE sc_setup.layout_assignments(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 profile_id varchar(18) NOT NULL,
 object_id text NOT NULL,
 layout_id varchar(18) NOT NULL,
 PRIMARY KEY(tenant_id,profile_id,object_id),
 FOREIGN KEY(tenant_id,profile_id) REFERENCES sc_setup.profiles(tenant_id,id) ON DELETE CASCADE,
 FOREIGN KEY(tenant_id,object_id) REFERENCES sc_catalog.objects(tenant_id,id) ON DELETE CASCADE,
 FOREIGN KEY(tenant_id,object_id,layout_id) REFERENCES sc_setup.layouts(tenant_id,object_id,id) ON DELETE RESTRICT
);

-- Frozen defaults: the upgrade test pins these literal bodies to Go defaults.
INSERT INTO sc_setup.layouts(tenant_id,id,object_id,name,body)
 SELECT tenant_id,'00h'||left(md5(tenant_id||id),12)||'AAA',id,'Account Layout','{"version":1,"detailSections":[{"heading":"Account Information","useHeading":true,"columns":2,"rows":[["Name","OwnerId"],["Phone","Website"],["Type","Industry"],["Compat_Text__c","Compat_Key__c"],["Fax","AnnualRevenue"],["NumberOfEmployees","Description"]]},{"heading":"Address Information","useHeading":true,"columns":2,"rows":[["BillingAddress","ShippingAddress"]]}],"editSections":[],"relatedLists":[{"relationship":"Contacts","columns":["Name","Title","Email","Phone"],"sort":"Name","limit":5}]}'::jsonb FROM sc_catalog.objects WHERE api_name='Account';
INSERT INTO sc_setup.layouts(tenant_id,id,object_id,name,body)
 SELECT tenant_id,'00h'||left(md5(tenant_id||id),12)||'AAA',id,'Contact Layout','{"version":1,"detailSections":[{"heading":"Contact Information","useHeading":true,"columns":2,"rows":[["Name","AccountId"],["OwnerId","Title"],["Email","Phone"]]},{"heading":"Address Information","useHeading":true,"columns":1,"rows":[["MailingAddress"]]}],"editSections":[],"relatedLists":[]}'::jsonb FROM sc_catalog.objects WHERE api_name='Contact';

DO $$
DECLARE r text;
BEGIN
 FOREACH r IN ARRAY ARRAY['layouts','layout_assignments'] LOOP
  EXECUTE format('ALTER TABLE sc_setup.%I OWNER TO salescompel_owner',r);
  EXECUTE format('ALTER TABLE sc_setup.%I ENABLE ROW LEVEL SECURITY',r);
  EXECUTE format('ALTER TABLE sc_setup.%I FORCE ROW LEVEL SECURITY',r);
  EXECUTE format('CREATE POLICY tenant_isolation ON sc_setup.%I USING(tenant_id=nullif(current_setting(''salescompel.tenant_id'',true),'''')) WITH CHECK(tenant_id=nullif(current_setting(''salescompel.tenant_id'',true),''''))',r);
  EXECUTE format('GRANT SELECT ON sc_setup.%I TO salescompel_records',r);
 END LOOP;
END $$;
