-- Plan 80: email access level, bounce tokens, list email and the person fields
-- (docs/compat/plan-80-email-deliverability.md, D80-01, D80-02, D80-08,
-- D80-15, D80-18 to D80-20).

-- One row per tenant. There are no column defaults: a missing row refuses
-- every message.
CREATE TABLE sc_flow.email_settings (
 tenant_id text PRIMARY KEY REFERENCES public.tenants(id) ON DELETE CASCADE,
 access_level text NOT NULL CHECK (access_level IN ('none','system','all')),
 bounce_key text NOT NULL UNIQUE CHECK (bounce_key ~ '^[0-9a-f]{12}$')
);

-- The return address of one tracked message. Only the token's SHA-256 is kept.
CREATE TABLE sc_flow.email_bounce_tokens (
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 token_hash bytea NOT NULL CHECK (octet_length(token_hash)=32),
 person_id varchar(18),
 email_message_id varchar(18),
 address text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 bounced_at timestamptz,
 PRIMARY KEY (tenant_id,token_hash),
 CHECK (person_id IS NOT NULL OR email_message_id IS NOT NULL)
);
CREATE INDEX email_bounce_tokens_created ON sc_flow.email_bounce_tokens(tenant_id,created_at);

CREATE TABLE sc_flow.list_emails (
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 id varchar(18) NOT NULL,
 created_by varchar(18) NOT NULL,
 request_id text NOT NULL,
 request_hash bytea NOT NULL CHECK (octet_length(request_hash)=32),
 object text NOT NULL CHECK (object IN ('Contact','Lead')),
 template_id varchar(18) NOT NULL,
 charged_day date NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY (tenant_id,id),
 UNIQUE (tenant_id,created_by,request_id)
);
CREATE INDEX list_emails_created ON sc_flow.list_emails(tenant_id,created_at DESC,id);

CREATE TABLE sc_flow.list_email_recipients (
 tenant_id text NOT NULL,
 list_email_id varchar(18) NOT NULL,
 person_id varchar(18) NOT NULL,
 status text NOT NULL CHECK (status IN ('pending','queued','sent','failed','skipped','unknown')),
 reason text,
 attempts integer NOT NULL DEFAULT 0,
 due_at timestamptz NOT NULL,
 email_message_id varchar(18),
 updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY (tenant_id,list_email_id,person_id),
 FOREIGN KEY (tenant_id,list_email_id) REFERENCES sc_flow.list_emails(tenant_id,id) ON DELETE CASCADE
);
CREATE INDEX list_email_recipients_due ON sc_flow.list_email_recipients(tenant_id,due_at) WHERE status='pending';

ALTER TABLE sc_flow.email_settings OWNER TO salescompel_owner;
ALTER TABLE sc_flow.email_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE sc_flow.email_settings FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sc_flow.email_settings
 USING (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''))
 WITH CHECK (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''));
GRANT SELECT, INSERT, UPDATE, DELETE ON sc_flow.email_settings TO salescompel_records;

ALTER TABLE sc_flow.email_bounce_tokens OWNER TO salescompel_owner;
ALTER TABLE sc_flow.email_bounce_tokens ENABLE ROW LEVEL SECURITY;
ALTER TABLE sc_flow.email_bounce_tokens FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sc_flow.email_bounce_tokens
 USING (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''))
 WITH CHECK (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''));
GRANT SELECT, INSERT, UPDATE, DELETE ON sc_flow.email_bounce_tokens TO salescompel_records;

ALTER TABLE sc_flow.list_emails OWNER TO salescompel_owner;
ALTER TABLE sc_flow.list_emails ENABLE ROW LEVEL SECURITY;
ALTER TABLE sc_flow.list_emails FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sc_flow.list_emails
 USING (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''))
 WITH CHECK (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''));
GRANT SELECT, INSERT, UPDATE, DELETE ON sc_flow.list_emails TO salescompel_records;

ALTER TABLE sc_flow.list_email_recipients OWNER TO salescompel_owner;
ALTER TABLE sc_flow.list_email_recipients ENABLE ROW LEVEL SECURITY;
ALTER TABLE sc_flow.list_email_recipients FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sc_flow.list_email_recipients
 USING (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''))
 WITH CHECK (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''));
GRANT SELECT, INSERT, UPDATE, DELETE ON sc_flow.list_email_recipients TO salescompel_records;

-- List mail goes through the same queue. handed_at is set right before a
-- message is given to the transport (D80-04, D80-19).
ALTER TABLE sc_flow.email_outbox DROP CONSTRAINT email_outbox_kind_check;
ALTER TABLE sc_flow.email_outbox
 ADD COLUMN handed_at timestamptz,
 ADD COLUMN person_id varchar(18),
 ADD COLUMN email_message_id varchar(18),
 ADD COLUMN list_email_id varchar(18),
 ADD CONSTRAINT email_outbox_kind_check CHECK (kind IN ('action','error','list')),
 ADD CONSTRAINT email_outbox_list_check CHECK (kind<>'list' OR (person_id IS NOT NULL AND list_email_id IS NOT NULL));

-- The daily allowance of list email, apart from single email (D80-18). A null
-- maximum is the default of 5,000.
ALTER TABLE sc_setup.email_usage ADD COLUMN mass_used integer NOT NULL DEFAULT 0;
ALTER TABLE sc_catalog.settings ADD COLUMN daily_mass_emails integer CHECK (daily_mass_emails>0);

-- Bin columns are nullable and have no default, as in 0020. Records already in
-- the bin get false, or restoring one would break the live NOT NULL.
DO $$
DECLARE t text;
BEGIN
 FOREACH t IN ARRAY ARRAY['contacts','leads'] LOOP
  EXECUTE format('ALTER TABLE public.%I ADD COLUMN has_opted_out_of_email boolean NOT NULL DEFAULT false, ADD COLUMN email_bounced_date timestamptz, ADD COLUMN email_bounced_reason varchar(255)',t);
  EXECUTE format('ALTER TABLE sc_bin.%I ADD COLUMN has_opted_out_of_email boolean DEFAULT false, ADD COLUMN email_bounced_date timestamptz, ADD COLUMN email_bounced_reason varchar(255)',t);
  EXECUTE format('ALTER TABLE sc_bin.%I ALTER COLUMN has_opted_out_of_email DROP DEFAULT',t);
 END LOOP;
END $$;

-- The person account mirrors of the bounce fields (Plan 78 copies a person
-- contact's fields to its account). The opt-out mirror exists since 0043.
ALTER TABLE public.accounts
 ADD COLUMN person_email_bounced_date timestamptz,
 ADD COLUMN person_email_bounced_reason varchar(255);
ALTER TABLE sc_bin.accounts
 ADD COLUMN person_email_bounced_date timestamptz,
 ADD COLUMN person_email_bounced_reason varchar(255);

CREATE FUNCTION sc_setup.email_deliverability_seed_id(p_prefix text) RETURNS varchar
 LANGUAGE sql VOLATILE SET search_path = pg_catalog AS $f$
 SELECT (p_prefix||b||sc_setup.id_checksum(p_prefix||b))::varchar FROM (SELECT string_agg(substr('0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ',(floor(random()*62))::int+1,1),'') AS b FROM generate_series(1,12)) g
$f$;
DO $$
DECLARE tid text; person record; obj text; at integer;
BEGIN
 FOR tid IN SELECT id FROM public.tenants ORDER BY id LOOP
  PERFORM set_config('salescompel.tenant_id',tid,true);
  -- Every tenant, also one without a catalog, keeps sending as it does today.
  INSERT INTO sc_flow.email_settings(tenant_id,access_level,bounce_key)
   VALUES(tid,'all',left(replace(gen_random_uuid()::text,'-',''),12));
  -- A person account's opt-out mirrors its contact's, which is false from now
  -- on; one created after this migration gets false as well.
  UPDATE public.accounts SET person_has_opted_out_of_email=false
   WHERE tenant_id=tid AND is_person_account AND person_has_opted_out_of_email IS NULL;
  UPDATE sc_bin.accounts SET person_has_opted_out_of_email=false
   WHERE tenant_id=tid AND is_person_account AND person_has_opted_out_of_email IS NULL;
  -- A tenant without a catalog is seeded in full when it is provisioned.
  CONTINUE WHEN NOT EXISTS(SELECT FROM sc_catalog.revisions WHERE tenant_id=tid);
  -- The fields follow the seed's last own field (internal/metadata/seed.go, seed_lead.go).
  FOR person IN SELECT * FROM (VALUES ('Contact','OwnerId'),('Lead','ConvertedOpportunityId')) v(object,after) LOOP
   SELECT id INTO STRICT obj FROM sc_catalog.objects WHERE tenant_id=tid AND api_name=person.object;
   SELECT ordinal+1 INTO STRICT at FROM sc_catalog.fields WHERE tenant_id=tid AND object_id=obj AND api_name=person.after;
   UPDATE sc_catalog.fields SET ordinal=ordinal+3 WHERE tenant_id=tid AND object_id=obj AND ordinal>=at;
   INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal)
    SELECT md5('field:'||tid||':'||f.object||':'||f.name),tid,obj,f.name,f.col,f.definition,at+f.n FROM (VALUES
    ('Contact',0,'HasOptedOutOfEmail','has_opted_out_of_email','{"v":2,"field":{"name":"HasOptedOutOfEmail","label":"Email Opt Out","type":"boolean","soapType":"xsd:boolean","nillable":false,"createable":true,"updateable":true,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":false,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Checkbox"}}'::jsonb),
    ('Contact',1,'EmailBouncedDate','email_bounced_date','{"v":2,"field":{"name":"EmailBouncedDate","label":"Email Bounced Date","type":"datetime","soapType":"xsd:dateTime","nillable":true,"createable":true,"updateable":true,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":false,"unique":false},"options":{"kind":"DateTime"}}'::jsonb),
    ('Contact',2,'EmailBouncedReason','email_bounced_reason','{"v":2,"field":{"name":"EmailBouncedReason","label":"Email Bounced Reason","type":"string","soapType":"xsd:string","nillable":true,"createable":true,"updateable":true,"externalId":false,"length":255,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}'::jsonb),
    ('Lead',0,'HasOptedOutOfEmail','has_opted_out_of_email','{"v":2,"field":{"name":"HasOptedOutOfEmail","label":"Email Opt Out","type":"boolean","soapType":"xsd:boolean","nillable":false,"createable":true,"updateable":true,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":false,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Checkbox"}}'::jsonb),
    ('Lead',1,'EmailBouncedDate','email_bounced_date','{"v":2,"field":{"name":"EmailBouncedDate","label":"Email Bounced Date","type":"datetime","soapType":"xsd:dateTime","nillable":true,"createable":false,"updateable":true,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":false,"unique":false},"options":{"kind":"DateTime"}}'::jsonb),
    ('Lead',2,'EmailBouncedReason','email_bounced_reason','{"v":2,"field":{"name":"EmailBouncedReason","label":"Email Bounced Reason","type":"string","soapType":"xsd:string","nillable":true,"createable":false,"updateable":true,"externalId":false,"length":255,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}'::jsonb)
    ) f(object,n,name,col,definition) WHERE f.object=person.object;
   -- Only the seeded profiles' own permission sets receive the new grants.
   -- HasOptedOutOfEmail is a checkbox, which has no field-level security.
   INSERT INTO sc_setup.field_permissions(id,tenant_id,parent_id,sobject_type,field,permissions_read,permissions_edit)
    SELECT sc_setup.email_deliverability_seed_id('01k'),p.tenant_id,s.id,person.object,person.object||'.'||f.name,true,p.name='Standard User'
    FROM sc_setup.profiles p JOIN sc_setup.permission_sets s ON s.tenant_id=p.tenant_id AND s.id=p.permission_set_id AND s.profile_id=p.id AND s.is_owned_by_profile
     CROSS JOIN (VALUES ('EmailBouncedDate'),('EmailBouncedReason')) f(name)
    WHERE p.tenant_id=tid AND p.name IN ('Standard User','Read Only')
     AND EXISTS(SELECT FROM sc_setup.object_permissions op WHERE op.tenant_id=p.tenant_id AND op.parent_id=s.id AND op.sobject_type=person.object);
   -- A layout the tenant has not edited gains the opt-out.
   UPDATE sc_setup.layouts l SET body=b.new FROM (VALUES
    ('Contact','{"version":1,"detailSections":[{"heading":"Contact Information","useHeading":true,"columns":2,"rows":[["Name","AccountId"],["OwnerId","Title"],["Email","Phone"]]},{"heading":"Address Information","useHeading":true,"columns":1,"rows":[["MailingAddress"]]}],"editSections":[],"relatedLists":[{"relationship":"OpportunityContactRoles","columns":["OpportunityId","Role","IsPrimary"],"sort":"OpportunityId","limit":5},{"label":"Campaign History","relationship":"CampaignMembers","columns":["CampaignId","Campaign.StartDate","Campaign.Type","Status","HasResponded"],"sort":"CreatedDate","sortDescending":true,"limit":5}]}'::jsonb,
     '{"version":1,"detailSections":[{"heading":"Contact Information","useHeading":true,"columns":2,"rows":[["Name","AccountId"],["OwnerId","Title"],["Email","Phone"],["HasOptedOutOfEmail"]]},{"heading":"Address Information","useHeading":true,"columns":1,"rows":[["MailingAddress"]]}],"editSections":[],"relatedLists":[{"relationship":"OpportunityContactRoles","columns":["OpportunityId","Role","IsPrimary"],"sort":"OpportunityId","limit":5},{"label":"Campaign History","relationship":"CampaignMembers","columns":["CampaignId","Campaign.StartDate","Campaign.Type","Status","HasResponded"],"sort":"CreatedDate","sortDescending":true,"limit":5}]}'::jsonb),
    ('Lead','{"version":1,"detailSections":[{"heading":"Lead Information","useHeading":true,"columns":2,"rows":[["Name","Company"],["Status","OwnerId"],["Title","Email"],["Phone","Website"],["LeadSource","Industry"],["Rating","AnnualRevenue"],["NumberOfEmployees"]]},{"heading":"Address Information","useHeading":true,"columns":2,"rows":[["Street","City"],["State","PostalCode"],["Country"]]},{"heading":"Description Information","useHeading":true,"columns":1,"rows":[["Description"]]}],"editSections":[],"relatedLists":[{"label":"Campaign History","relationship":"CampaignMembers","columns":["CampaignId","Campaign.StartDate","Campaign.Type","Status","HasResponded"],"sort":"CreatedDate","sortDescending":true,"limit":5}]}'::jsonb,
     '{"version":1,"detailSections":[{"heading":"Lead Information","useHeading":true,"columns":2,"rows":[["Name","Company"],["Status","OwnerId"],["Title","Email"],["Phone","Website"],["LeadSource","Industry"],["Rating","AnnualRevenue"],["NumberOfEmployees","HasOptedOutOfEmail"]]},{"heading":"Address Information","useHeading":true,"columns":2,"rows":[["Street","City"],["State","PostalCode"],["Country"]]},{"heading":"Description Information","useHeading":true,"columns":1,"rows":[["Description"]]}],"editSections":[],"relatedLists":[{"label":"Campaign History","relationship":"CampaignMembers","columns":["CampaignId","Campaign.StartDate","Campaign.Type","Status","HasResponded"],"sort":"CreatedDate","sortDescending":true,"limit":5}]}'::jsonb)
    ) b(object,old,new) WHERE b.object=person.object AND l.tenant_id=tid AND l.object_id=obj AND l.name=person.object||' Layout' AND l.body=b.old;
  END LOOP;
 END LOOP;
END $$;
DROP FUNCTION sc_setup.email_deliverability_seed_id(text);
