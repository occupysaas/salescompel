-- Plan 76: Lead assignment rules (docs/compat/plan-76-lead-assignment-rules.md).
-- The container file stays in sc_setup.metadata_components, byte for byte;
-- these tables hold its parsed form. The runtime role only reads them
-- (SELECT only). Rules are written inactive and are turned on only in the
-- owner's metadata transactions, after the support check that the deploy and
-- Setup run (Plan 76). This migration never sets "active" (D76-05, D76-16).
CREATE TABLE sc_setup.assignment_rules(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 id varchar(18) NOT NULL CHECK(length(id)=18 AND left(id,3)='01Q'),
 sobject_type text NOT NULL,
 name varchar(120) NOT NULL,
 position integer NOT NULL,
 active boolean NOT NULL DEFAULT false,
 declared_active boolean NOT NULL DEFAULT false,
 modified_by text,
 modified_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(tenant_id,id)
);
CREATE UNIQUE INDEX assignment_rules_name
 ON sc_setup.assignment_rules(tenant_id,lower(sobject_type COLLATE "C"),lower(name COLLATE "C"));
-- One active rule per object (D76-04).
CREATE UNIQUE INDEX assignment_rules_one_active
 ON sc_setup.assignment_rules(tenant_id,lower(sobject_type COLLATE "C")) WHERE active;

-- One row per ruleEntry, in file order from 1. criteria holds the
-- criteriaItems in file order as [{"field","operation","value","valueField"}].
CREATE TABLE sc_setup.assignment_rule_entries(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 rule_id varchar(18) NOT NULL,
 sort_order integer NOT NULL CHECK(sort_order>0),
 assigned_to text,
 assigned_to_type text NOT NULL CHECK(assigned_to_type IN ('User','Queue')),
 boolean_filter text,
 criteria jsonb NOT NULL DEFAULT '[]',
 formula text,
 template text,
 notify_cc_recipients text,
 PRIMARY KEY(tenant_id,rule_id,sort_order),
 FOREIGN KEY(tenant_id,rule_id) REFERENCES sc_setup.assignment_rules(tenant_id,id) ON DELETE CASCADE
);

ALTER TABLE sc_setup.assignment_rules OWNER TO salescompel_owner;
ALTER TABLE sc_setup.assignment_rules ENABLE ROW LEVEL SECURITY;
ALTER TABLE sc_setup.assignment_rules FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sc_setup.assignment_rules
 USING (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''))
 WITH CHECK (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''));
GRANT SELECT ON sc_setup.assignment_rules TO salescompel_records;

ALTER TABLE sc_setup.assignment_rule_entries OWNER TO salescompel_owner;
ALTER TABLE sc_setup.assignment_rule_entries ENABLE ROW LEVEL SECURITY;
ALTER TABLE sc_setup.assignment_rule_entries FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sc_setup.assignment_rule_entries
 USING (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''))
 WITH CHECK (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''));
GRANT SELECT ON sc_setup.assignment_rule_entries TO salescompel_records;

-- Ids as internal/recordid New makes them: prefix, 12 random characters and
-- the checksum. Dropped at the end, as 0033's flow_seed_id is.
CREATE FUNCTION sc_setup.assignment_seed_id(p_prefix text) RETURNS varchar
 LANGUAGE sql VOLATILE SET search_path = pg_catalog AS $f$
 SELECT (p_prefix||b||sc_setup.id_checksum(p_prefix||b))::varchar FROM (SELECT string_agg(substr('0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ',(floor(random()*62))::int+1,1),'') AS b FROM generate_series(1,12)) g
$f$;

-- Per tenant: parse the stored Lead file into the tables, and give tenants
-- with a catalog the AssignmentRule object a new tenant gets from
-- metadata.assignmentRuleObject.
--
-- Only the AssignmentRules row named Lead (any case; of two spellings, the
-- one deployed last) is read (D76-01); it and every other stored row stay as
-- they are. Each assignmentRule becomes a rule at its file position from 0,
-- inactive, with declared_active from <active> (true or 1, any case; absent
-- is false). Each ruleEntry becomes an entry in file order from 1;
-- assignedToType absent or empty is User. Text elements are kept as written
-- and are null when absent or empty; in criteria an absent element is "".
-- Elements are matched on local-name(), with or without the namespace. A
-- file that does not parse, or does not fit the tables, leaves no rows.
DO $$
DECLARE
 tid text;
 r record;
 ar record;
 rid varchar;
 clash text;
BEGIN
 FOR tid IN SELECT id FROM public.tenants ORDER BY id LOOP
  PERFORM set_config('salescompel.tenant_id',tid,true);
  SELECT c.content,c.modified_by,c.modified_at INTO r FROM sc_setup.metadata_components c
   WHERE c.tenant_id=tid AND c.type='AssignmentRules' AND lower(c.full_name COLLATE "C")='lead'
   ORDER BY c.modified_at DESC, c.full_name COLLATE "C" LIMIT 1;
  IF FOUND THEN
   BEGIN
    FOR ar IN
     SELECT x.ord,x.rule_name,x.declared,x.node
     FROM XMLTABLE('/*[local-name()="AssignmentRules"]/*[local-name()="assignmentRule"]'
      PASSING xmlparse(document convert_from(r.content,'UTF8'))
      COLUMNS ord FOR ORDINALITY,
       rule_name text PATH '*[local-name()="fullName"][1]',
       declared text PATH '*[local-name()="active"][1]',
       node xml PATH '.') x
     ORDER BY x.ord
    LOOP
     rid := sc_setup.assignment_seed_id('01Q');
     INSERT INTO sc_setup.assignment_rules(tenant_id,id,sobject_type,name,position,active,declared_active,modified_by,modified_at)
      VALUES(tid,rid,'Lead',ar.rule_name,ar.ord-1,false,
       coalesce(lower(btrim(ar.declared,E' \t\n\r')) IN ('true','1'),false),r.modified_by,r.modified_at);
     INSERT INTO sc_setup.assignment_rule_entries(tenant_id,rule_id,sort_order,assigned_to,assigned_to_type,boolean_filter,criteria,formula,template,notify_cc_recipients)
      SELECT tid,rid,e.ord,nullif(e.assigned_to,''),
       coalesce(nullif(btrim(e.assigned_to_type,E' \t\n\r'),''),'User'),
       nullif(e.boolean_filter,''),
       coalesce((SELECT jsonb_agg(jsonb_build_object('field',coalesce(c.field,''),'operation',coalesce(c.operation,''),
           'value',coalesce(c.item_value,''),'valueField',coalesce(c.value_field,'')) ORDER BY c.ord)
         FROM XMLTABLE('/*/*[local-name()="criteriaItems"]' PASSING e.node
          COLUMNS ord FOR ORDINALITY,
           field text PATH '*[local-name()="field"][1]',
           operation text PATH '*[local-name()="operation"][1]',
           item_value text PATH '*[local-name()="value"][1]',
           value_field text PATH '*[local-name()="valueField"][1]') c),'[]'::jsonb),
       nullif(e.formula,''),nullif(e.template,''),nullif(e.notify_cc_recipients,'')
      FROM XMLTABLE('/*/*[local-name()="ruleEntry"]' PASSING ar.node
       COLUMNS ord FOR ORDINALITY,
        assigned_to text PATH '*[local-name()="assignedTo"][1]',
        assigned_to_type text PATH '*[local-name()="assignedToType"][1]',
        boolean_filter text PATH '*[local-name()="booleanFilter"][1]',
        formula text PATH '*[local-name()="formula"][1]',
        template text PATH '*[local-name()="template"][1]',
        notify_cc_recipients text PATH '*[local-name()="notifyCcRecipients"][1]',
        node xml PATH '.') e;
    END LOOP;
   EXCEPTION WHEN others THEN
    -- No rules run for this tenant; its file stays stored. The tenant and
    -- the error code only, never the file's content.
    RAISE WARNING 'migration 35: tenant %: stored Lead assignment rules not parsed (SQLSTATE %)',tid,SQLSTATE;
   END;
  END IF;

  -- A tenant without a catalog is seeded in full when it is provisioned.
  CONTINUE WHEN NOT EXISTS(SELECT FROM sc_catalog.revisions WHERE tenant_id=tid);
  -- A custom object that adopted 01Q from loaded IDs before this migration
  -- would collide with AssignmentRule's prefix: stop with a clear message
  -- rather than a bare unique violation.
  SELECT o.api_name INTO clash FROM sc_catalog.objects o WHERE o.tenant_id=tid AND o.prefix='01Q' ORDER BY o.api_name LIMIT 1;
  IF FOUND THEN
   RAISE EXCEPTION 'migration 35: tenant % has object % with key prefix 01Q, which AssignmentRule needs; change that object''s prefix first',tid,clash;
  END IF;
  INSERT INTO sc_catalog.objects(id,tenant_id,api_name,label,plural_label,standard,physical_schema,physical_table,prefix,searchable)
   VALUES(md5('object:'||tid||':AssignmentRule'),tid,'AssignmentRule','Assignment Rule','Assignment Rules',true,'sc_setup','assignment_rules','01Q',false);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':AssignmentRule:Id'),tid,md5('object:'||tid||':AssignmentRule'),'Id','id','{"v":2,"field":{"name":"Id","label":"Id","type":"id","soapType":"tns:ID","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Id"}}',0);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':AssignmentRule:Name'),tid,md5('object:'||tid||':AssignmentRule'),'Name','name','{"v":2,"field":{"name":"Name","label":"Name","type":"string","soapType":"xsd:string","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":120,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":true,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}',1);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':AssignmentRule:Active'),tid,md5('object:'||tid||':AssignmentRule'),'Active','active','{"v":2,"field":{"name":"Active","label":"Active","type":"boolean","soapType":"xsd:boolean","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":false,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Checkbox"}}',2);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':AssignmentRule:SobjectType'),tid,md5('object:'||tid||':AssignmentRule'),'SobjectType','sobject_type','{"v":2,"field":{"name":"SobjectType","label":"SObject Type Name","type":"string","soapType":"xsd:string","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":255,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}',3);
 END LOOP;
END $$;
DROP FUNCTION sc_setup.assignment_seed_id(text);

-- Setup's assignment rule Activate and Deactivate run in the owner-role metadata worker, as flows' do (0033).
ALTER TABLE sc_setup.metadata_jobs DROP CONSTRAINT metadata_jobs_kind_check;
ALTER TABLE sc_setup.metadata_jobs ADD CONSTRAINT metadata_jobs_kind_check
 CHECK(kind IN ('deploy','retrieve','flow-activation','assignment-activation'));
