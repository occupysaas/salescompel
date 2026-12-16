-- Plan 66: flow definitions and their numbered versions
-- (docs/compat/plan-66-flow-storage-activation.md). "Active" lives only in
-- flow_definitions.active_version, which the runtime's flow.Activate and
-- flow.Deactivate write; this migration never sets it.
CREATE TABLE sc_catalog.flow_definitions(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 id text NOT NULL,
 api_name text NOT NULL,
 label text,
 description text,
 active_version integer,
 definition_file bytea,
 definition_sha256 text,
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(tenant_id,id)
);
CREATE UNIQUE INDEX flow_definitions_api_name
 ON sc_catalog.flow_definitions(tenant_id,lower(api_name COLLATE "C"));

CREATE TABLE sc_catalog.flow_versions(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 id text NOT NULL,
 definition_id text NOT NULL,
 version_number integer NOT NULL CHECK(version_number>0),
 content bytea NOT NULL,
 sha256 text NOT NULL,
 declared_status text,
 label text,
 description text,
 process_type text,
 trigger_type text,
 record_trigger_type text,
 trigger_object text,
 trigger_order integer,
 run_in_mode text,
 api_version text,
 deployed_by text NOT NULL,
 deployed_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(tenant_id,id),
 UNIQUE(tenant_id,definition_id,version_number),
 FOREIGN KEY(tenant_id,definition_id) REFERENCES sc_catalog.flow_definitions(tenant_id,id) ON DELETE CASCADE
);

-- Deleting the active version fails at once. A tenant delete still works:
-- both cascades run before this key is checked.
ALTER TABLE sc_catalog.flow_definitions ADD CONSTRAINT flow_definitions_active_version
 FOREIGN KEY(tenant_id,id,active_version) REFERENCES sc_catalog.flow_versions(tenant_id,definition_id,version_number)
 ON DELETE NO ACTION NOT DEFERRABLE;

ALTER TABLE sc_catalog.flow_definitions OWNER TO salescompel_owner;
ALTER TABLE sc_catalog.flow_definitions ENABLE ROW LEVEL SECURITY;
ALTER TABLE sc_catalog.flow_definitions FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sc_catalog.flow_definitions
 USING (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''))
 WITH CHECK (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''));
GRANT SELECT ON sc_catalog.flow_definitions TO salescompel_records;

ALTER TABLE sc_catalog.flow_versions OWNER TO salescompel_owner;
ALTER TABLE sc_catalog.flow_versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE sc_catalog.flow_versions FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sc_catalog.flow_versions
 USING (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''))
 WITH CHECK (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''));
GRANT SELECT ON sc_catalog.flow_versions TO salescompel_records;

-- Ids as internal/recordid New makes them: prefix, 12 random characters and
-- the checksum. Dropped at the end, as 0031's email_seed_id is.
CREATE FUNCTION sc_setup.flow_seed_id(p_prefix text) RETURNS varchar
 LANGUAGE sql VOLATILE SET search_path = pg_catalog AS $f$
 SELECT (p_prefix||b||sc_setup.id_checksum(p_prefix||b))::varchar FROM (SELECT string_agg(substr('0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ',(floor(random()*62))::int+1,1),'') AS b FROM generate_series(1,12)) g
$f$;

-- Move the stored Flow and FlowDefinition components. A Flow named X-n
-- (pre-44.0 naming) is version n of X; a bare X follows the numbered ones,
-- or is version 1. Two rows that would share a number keep both: the later
-- one takes the next free number. Every row moves with its exact bytes; the
-- parsed fields are filled separately and stay null when the bytes are not
-- UTF-8 or not XML. Each field is the string value of the first element of
-- its name, null when empty, as flow.Parse reads it at deploy (for UTF-8
-- files without another declared encoding or entities from a DTD, which
-- flow.Parse refuses and xmlparse reads).
DO $$
DECLARE
 tid text;
 r record;
 cur_key text;
 def_id text;
 ver_id text;
 last_n integer;
 ver integer;
BEGIN
 FOR tid IN SELECT id FROM public.tenants ORDER BY id LOOP
  PERFORM set_config('salescompel.tenant_id',tid,true);
  cur_key := NULL;
  FOR r IN
   SELECT s.*,
    first_value(s.base) OVER (PARTITION BY s.group_key ORDER BY s.n IS NOT NULL, s.n, s.modified_at DESC, s.full_name COLLATE "C") AS api_name,
    min(s.modified_at) OVER (PARTITION BY s.group_key) AS first_at
   FROM (SELECT c.full_name,c.content,c.sha256,c.modified_by,c.modified_at,b.base,lower(b.base COLLATE "C") AS group_key,
     substring(c.full_name FROM '^.+-([1-9][0-9]{0,8})$')::integer AS n
    FROM sc_setup.metadata_components c
    CROSS JOIN LATERAL (SELECT coalesce(substring(c.full_name FROM '^(.+)-[1-9][0-9]{0,8}$'),c.full_name) AS base) b
    WHERE c.tenant_id=tid AND c.type='Flow') s
   ORDER BY s.group_key COLLATE "C", s.n IS NULL, s.n, s.modified_at, s.full_name COLLATE "C"
  LOOP
   IF cur_key IS DISTINCT FROM r.group_key THEN
    cur_key := r.group_key;
    last_n := 0;
    def_id := sc_setup.flow_seed_id('300');
    INSERT INTO sc_catalog.flow_definitions(tenant_id,id,api_name,created_at)
     VALUES(tid,def_id,r.api_name,r.first_at);
   END IF;
   ver := greatest(coalesce(r.n,0),last_n+1);
   last_n := ver;
   ver_id := sc_setup.flow_seed_id('301');
   INSERT INTO sc_catalog.flow_versions(tenant_id,id,definition_id,version_number,content,sha256,deployed_by,deployed_at)
    VALUES(tid,ver_id,def_id,ver,r.content,r.sha256,r.modified_by,r.modified_at);
   BEGIN
    UPDATE sc_catalog.flow_versions v SET declared_status=nullif(x.status,''),label=nullif(x.label,''),
      description=nullif(x.description,''),process_type=nullif(x.process_type,''),trigger_type=nullif(x.trigger_type,''),
      record_trigger_type=nullif(x.record_trigger_type,''),trigger_object=nullif(x.trigger_object,''),
      trigger_order=CASE WHEN x.trigger_order ~ '^[ \t\n\r]*[0-9]{1,9}[ \t\n\r]*$' THEN btrim(x.trigger_order,E' \t\n\r')::integer END,
      run_in_mode=nullif(x.run_in_mode,''),api_version=nullif(x.api_version,'')
     FROM XMLTABLE('/*[local-name()="Flow"]' PASSING xmlparse(document convert_from(r.content,'UTF8'))
      COLUMNS status text PATH '*[local-name()="status"][1]',
       label text PATH '*[local-name()="label"][1]',
       description text PATH '*[local-name()="description"][1]',
       process_type text PATH '*[local-name()="processType"][1]',
       trigger_type text PATH '*[local-name()="start"][1]/*[local-name()="triggerType"][1]',
       record_trigger_type text PATH '*[local-name()="start"][1]/*[local-name()="recordTriggerType"][1]',
       trigger_object text PATH '*[local-name()="start"][1]/*[local-name()="object"][1]',
       trigger_order text PATH '*[local-name()="triggerOrder"][1]',
       run_in_mode text PATH '*[local-name()="runInMode"][1]',
       api_version text PATH '*[local-name()="apiVersion"][1]') x
     WHERE v.tenant_id=tid AND v.id=ver_id;
   EXCEPTION WHEN others THEN
    NULL;
   END;
  END LOOP;

  -- A FlowDefinition file goes onto the definition of the same name, or onto
  -- a new definition without versions. Of two names that differ only in
  -- case, the one deployed last keeps its file, as a new deploy would.
  FOR r IN SELECT c.full_name,c.content,c.sha256,c.modified_at FROM sc_setup.metadata_components c
    WHERE c.tenant_id=tid AND c.type='FlowDefinition' ORDER BY c.modified_at DESC, c.full_name COLLATE "C" LOOP
   SELECT d.id INTO def_id FROM sc_catalog.flow_definitions d
    WHERE d.tenant_id=tid AND lower(d.api_name COLLATE "C")=lower(r.full_name COLLATE "C");
   IF NOT FOUND THEN
    def_id := sc_setup.flow_seed_id('300');
    INSERT INTO sc_catalog.flow_definitions(tenant_id,id,api_name,created_at)
     VALUES(tid,def_id,r.full_name,r.modified_at);
   END IF;
   UPDATE sc_catalog.flow_definitions SET definition_file=r.content,definition_sha256=r.sha256
    WHERE tenant_id=tid AND id=def_id AND definition_file IS NULL;
   BEGIN
    UPDATE sc_catalog.flow_definitions d SET label=nullif(x.label,''),description=nullif(x.description,'')
     FROM XMLTABLE('/*[local-name()="FlowDefinition"]' PASSING xmlparse(document convert_from(r.content,'UTF8'))
      COLUMNS label text PATH '*[local-name()="masterLabel"][1]',
       description text PATH '*[local-name()="description"][1]') x
     WHERE d.tenant_id=tid AND d.id=def_id AND d.definition_file=r.content;
   EXCEPTION WHEN others THEN
    NULL;
   END;
  END LOOP;

  DELETE FROM sc_setup.metadata_components WHERE tenant_id=tid AND type IN ('Flow','FlowDefinition');
 END LOOP;
END $$;
DROP FUNCTION sc_setup.flow_seed_id(text);

-- The app's Activate and Deactivate run in the metadata worker, the only
-- process that holds the owner role, as jobs of their own kind.
ALTER TABLE sc_setup.metadata_jobs DROP CONSTRAINT metadata_jobs_kind_check;
ALTER TABLE sc_setup.metadata_jobs ADD CONSTRAINT metadata_jobs_kind_check
 CHECK(kind IN ('deploy','retrieve','flow-activation'));
