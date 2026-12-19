-- Parsed Workflow metadata. The original component remains available for retrieve.
CREATE TABLE sc_setup.workflow_rules (
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 id varchar(18) NOT NULL CHECK(length(id)=18 AND left(id,3)='01Q'),
 sobject_type text NOT NULL, name text NOT NULL CHECK(btrim(name,E' \t\n\r')<>''),
 position integer NOT NULL, active boolean NOT NULL DEFAULT false,
 declared_active boolean NOT NULL, trigger_type text NOT NULL,
 boolean_filter text NOT NULL, formula text NOT NULL, criteria jsonb NOT NULL,
 deployed_by text NOT NULL, source text NOT NULL, PRIMARY KEY(tenant_id,id)
);
CREATE UNIQUE INDEX workflow_rules_name ON sc_setup.workflow_rules(tenant_id,lower(sobject_type),lower(name));
CREATE TABLE sc_setup.workflow_actions (
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 sobject_type text NOT NULL, kind text NOT NULL, name text NOT NULL CHECK(btrim(name,E' \t\n\r')<>''),
 payload jsonb NOT NULL, source text NOT NULL
);
CREATE UNIQUE INDEX workflow_actions_name ON sc_setup.workflow_actions(tenant_id,lower(sobject_type),kind,lower(name));
CREATE TABLE sc_setup.workflow_time_triggers (
 tenant_id text NOT NULL, rule_id varchar(18) NOT NULL, id varchar(18) NOT NULL CHECK(length(id)=18 AND left(id,3)='0WT'),
 position integer NOT NULL, time_length integer NOT NULL, unit text NOT NULL, field text NOT NULL,
 PRIMARY KEY(tenant_id,rule_id,id), FOREIGN KEY(tenant_id,rule_id) REFERENCES sc_setup.workflow_rules ON DELETE CASCADE
);
-- The empty trigger key denotes an immediate reference.
CREATE TABLE sc_setup.workflow_action_refs (
 tenant_id text NOT NULL, rule_id varchar(18) NOT NULL, trigger_key text NOT NULL, position integer NOT NULL,
 kind text NOT NULL, name text NOT NULL, PRIMARY KEY(tenant_id,rule_id,trigger_key,position),
 FOREIGN KEY(tenant_id,rule_id) REFERENCES sc_setup.workflow_rules ON DELETE CASCADE
);

ALTER TABLE sc_setup.workflow_rules OWNER TO salescompel_owner;
ALTER TABLE sc_setup.workflow_rules ENABLE ROW LEVEL SECURITY;
ALTER TABLE sc_setup.workflow_rules FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sc_setup.workflow_rules
 USING (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''))
 WITH CHECK (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''));
GRANT SELECT ON sc_setup.workflow_rules TO salescompel_records;

ALTER TABLE sc_setup.workflow_actions OWNER TO salescompel_owner;
ALTER TABLE sc_setup.workflow_actions ENABLE ROW LEVEL SECURITY;
ALTER TABLE sc_setup.workflow_actions FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sc_setup.workflow_actions
 USING (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''))
 WITH CHECK (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''));
GRANT SELECT ON sc_setup.workflow_actions TO salescompel_records;

ALTER TABLE sc_setup.workflow_time_triggers OWNER TO salescompel_owner;
ALTER TABLE sc_setup.workflow_time_triggers ENABLE ROW LEVEL SECURITY;
ALTER TABLE sc_setup.workflow_time_triggers FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sc_setup.workflow_time_triggers
 USING (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''))
 WITH CHECK (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''));
GRANT SELECT ON sc_setup.workflow_time_triggers TO salescompel_records;

ALTER TABLE sc_setup.workflow_action_refs OWNER TO salescompel_owner;
ALTER TABLE sc_setup.workflow_action_refs ENABLE ROW LEVEL SECURITY;
ALTER TABLE sc_setup.workflow_action_refs FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sc_setup.workflow_action_refs
 USING (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''))
 WITH CHECK (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''));
GRANT SELECT ON sc_setup.workflow_action_refs TO salescompel_records;

ALTER TABLE sc_setup.metadata_jobs DROP CONSTRAINT metadata_jobs_kind_check;
ALTER TABLE sc_setup.metadata_jobs ADD CONSTRAINT metadata_jobs_kind_check
 CHECK(kind IN ('deploy','retrieve','flow-activation','assignment-activation','workflow-activation'));
ALTER TABLE sc_flow.scheduled_items DROP CONSTRAINT scheduled_items_kind_check;
ALTER TABLE sc_flow.scheduled_items ADD CONSTRAINT scheduled_items_kind_check
 CHECK(kind IN ('path','async','schedule','workflow'));

-- Backfill stored Workflow files.
CREATE FUNCTION sc_setup.workflow_seed_id(p_prefix text) RETURNS varchar
 LANGUAGE sql VOLATILE SET search_path = pg_catalog AS $f$
 SELECT (p_prefix||b||sc_setup.id_checksum(p_prefix||b))::varchar FROM (SELECT string_agg(substr('0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ',(floor(random()*62))::int+1,1),'') AS b FROM generate_series(1,12)) g
$f$;

-- XMLTABLE returns decoded text, including entity references.
CREATE FUNCTION sc_setup.workflow_text(node xml, tag text) RETURNS text LANGUAGE sql IMMUTABLE AS $$
 SELECT coalesce((SELECT val FROM XMLTABLE('/*/*' PASSING node COLUMNS
  key text PATH 'local-name(.)', val text PATH '.') x WHERE key=tag LIMIT 1),'')
$$;
CREATE FUNCTION sc_setup.workflow_bool(val text) RETURNS boolean LANGUAGE plpgsql IMMUTABLE AS $$
BEGIN
 IF val IN ('','0','f','F','false','False','FALSE') THEN RETURN false; END IF;
 IF val IN ('1','t','T','true','True','TRUE') THEN RETURN true; END IF;
 RAISE EXCEPTION 'invalid workflow boolean';
END $$;
CREATE FUNCTION sc_setup.workflow_refs(tid text,rid text,trid text,node xml,obj text) RETURNS void LANGUAGE plpgsql AS $$
DECLARE a record;
BEGIN
 FOR a IN SELECT * FROM XMLTABLE('/*/*[local-name()="actions"]' PASSING node COLUMNS
  ord FOR ORDINALITY, kind text PATH '*[local-name()="type"]', name text PATH '*[local-name()="name"]') x LOOP
  INSERT INTO sc_setup.workflow_action_refs
   SELECT tid,rid,trid,a.ord-1,a.kind,w.name FROM sc_setup.workflow_actions w WHERE w.tenant_id=tid AND lower(w.sobject_type)=lower(obj)
    AND w.kind=a.kind AND lower(w.name)=lower(a.name);
  IF NOT FOUND THEN RAISE EXCEPTION 'missing workflow action'; END IF;
 END LOOP;
END $$;
DO $$
DECLARE tid text; obj text; f record; doc xml; a record; r record; tr record; rid text; trid text; kind text; payload jsonb;
BEGIN
 FOR tid IN SELECT id FROM public.tenants LOOP
  PERFORM set_config('salescompel.tenant_id',tid,true);
  FOR f IN SELECT * FROM sc_setup.metadata_components WHERE tenant_id=tid AND type='Workflow' ORDER BY modified_at,full_name LOOP
   BEGIN
    SELECT api_name INTO STRICT obj FROM sc_catalog.objects WHERE tenant_id=tid AND lower(api_name)=lower(f.full_name);
    IF f.full_name<>obj THEN
     UPDATE sc_setup.metadata_components SET full_name=obj,path='workflows/'||obj||'.workflow'
      WHERE tenant_id=tid AND type='Workflow' AND full_name=f.full_name;
    END IF;
    doc:=xmlparse(document regexp_replace(convert_from(f.content,'UTF8'), '^'||chr(65279), ''));
    IF NOT xpath_exists('/*[local-name()="Workflow"]',doc) THEN RAISE EXCEPTION 'expected Workflow'; END IF;
    FOR a IN SELECT * FROM XMLTABLE('/*/*' PASSING doc COLUMNS tag text PATH 'local-name(.)',
      node xml PATH '.', name text PATH '*[local-name()="fullName"][1]') x LOOP
     kind:=CASE a.tag WHEN 'fieldUpdates' THEN 'FieldUpdate' WHEN 'tasks' THEN 'Task'
      WHEN 'alerts' THEN 'Alert' WHEN 'outboundMessages' THEN 'OutboundMessage' WHEN 'knowledgePublishes' THEN 'KnowledgePublish'
      WHEN 'send' THEN 'Send' WHEN 'flowActions' THEN 'FlowAction' WHEN 'flowAutomation' THEN 'FlowAutomation' END;
     CONTINUE WHEN kind IS NULL;
     IF kind='FieldUpdate' THEN
      payload:=jsonb_build_object(
       'Name',sc_setup.workflow_text(a.node,'fullName'),
       'Field',sc_setup.workflow_text(a.node,'field'),
       'Operation',sc_setup.workflow_text(a.node,'operation'),
       'Literal',sc_setup.workflow_text(a.node,'literalValue'),
       'Formula',sc_setup.workflow_text(a.node,'formula'),
       'Lookup',sc_setup.workflow_text(a.node,'lookupValue'),
       'LookupType',sc_setup.workflow_text(a.node,'lookupValueType'),
       'TargetObject',sc_setup.workflow_text(a.node,'targetObject'),
       'Reevaluate',sc_setup.workflow_bool(btrim(sc_setup.workflow_text(a.node,'reevaluateOnChange'),E' \t\n\r')),
       'Notify',sc_setup.workflow_bool(btrim(sc_setup.workflow_text(a.node,'notifyAssignee'),E' \t\n\r')));
     ELSIF kind='Task' THEN
      payload:=jsonb_build_object(
       'Name',sc_setup.workflow_text(a.node,'fullName'),
       'AssignedTo',sc_setup.workflow_text(a.node,'assignedTo'),
       'AssignedToType',sc_setup.workflow_text(a.node,'assignedToType'),
       'Subject',sc_setup.workflow_text(a.node,'subject'),
       'Description',sc_setup.workflow_text(a.node,'description'),
       'Priority',sc_setup.workflow_text(a.node,'priority'),
       'Status',sc_setup.workflow_text(a.node,'status'),
       'OffsetField',sc_setup.workflow_text(a.node,'offsetFromField'),
       'DueOffset',coalesce(nullif(btrim(sc_setup.workflow_text(a.node,'dueDateOffset'),E' \t\n\r'),'')::integer,0),
       'Notify',sc_setup.workflow_bool(btrim(sc_setup.workflow_text(a.node,'notifyAssignee'),E' \t\n\r')));

     ELSE payload:=jsonb_build_object('Type',kind,'Name',a.name);
     END IF;
     INSERT INTO sc_setup.workflow_actions VALUES(tid,obj,kind,a.name,payload,a.node::text);
    END LOOP;
    FOR r IN SELECT * FROM XMLTABLE('/*/*[local-name()="rules"]' PASSING doc COLUMNS ord FOR ORDINALITY,node xml PATH '.') x LOOP
     rid:=sc_setup.workflow_seed_id('01Q');
     INSERT INTO sc_setup.workflow_rules VALUES(tid,rid,obj,sc_setup.workflow_text(r.node,'fullName'),r.ord-1,false,
      sc_setup.workflow_bool(btrim(sc_setup.workflow_text(r.node,'active'),E' \t\n\r')),sc_setup.workflow_text(r.node,'triggerType'),
      sc_setup.workflow_text(r.node,'booleanFilter'),sc_setup.workflow_text(r.node,'formula'),
      (SELECT coalesce(jsonb_agg(jsonb_build_object('field',sc_setup.workflow_text(c.node,'field'),
       'operation',sc_setup.workflow_text(c.node,'operation'),'value',sc_setup.workflow_text(c.node,'value'),
       'valueField',sc_setup.workflow_text(c.node,'valueField')) ORDER BY c.ord),'[]')
       FROM XMLTABLE('/*/*[local-name()="criteriaItems"]' PASSING r.node COLUMNS ord FOR ORDINALITY,node xml PATH '.') c),
      coalesce(f.modified_by,''),r.node::text);
     PERFORM sc_setup.workflow_refs(tid,rid,'',r.node,obj);
     FOR tr IN SELECT * FROM XMLTABLE('/*/*[local-name()="workflowTimeTriggers"]' PASSING r.node COLUMNS ord FOR ORDINALITY,node xml PATH '.') x LOOP
      trid:=sc_setup.workflow_seed_id('0WT');
      INSERT INTO sc_setup.workflow_time_triggers VALUES(tid,rid,trid,tr.ord-1,
       coalesce(nullif(btrim(sc_setup.workflow_text(tr.node,'timeLength'),E' \t\n\r'),'')::integer,0),
       sc_setup.workflow_text(tr.node,'workflowTimeTriggerUnit'),sc_setup.workflow_text(tr.node,'offsetFromField'));
      PERFORM sc_setup.workflow_refs(tid,rid,trid,tr.node,obj);
     END LOOP;
    END LOOP;
    UPDATE sc_catalog.revisions SET revision=revision+1 WHERE tenant_id=tid;
    UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=tid;
   EXCEPTION WHEN others THEN
    RAISE NOTICE 'migration 37: tenant %: Workflow file % skipped (SQLSTATE %)',tid,f.full_name,SQLSTATE;
   END;
  END LOOP;
 END LOOP;
END $$;
DROP FUNCTION sc_setup.workflow_refs(text,text,text,xml,text);
DROP FUNCTION sc_setup.workflow_bool(text);
DROP FUNCTION sc_setup.workflow_text(xml,text);
DROP FUNCTION sc_setup.workflow_seed_id(text);
