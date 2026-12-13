CREATE TABLE sc_catalog.validation_rules (
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 object text NOT NULL,
 name text NOT NULL,
 active boolean NOT NULL,
 description text NOT NULL,
 formula text NOT NULL,
 error_message text NOT NULL,
 error_display_field text,
 modified_by text NOT NULL,
 modified_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY (tenant_id, object, name)
);
CREATE UNIQUE INDEX validation_rules_api_name
 ON sc_catalog.validation_rules (tenant_id, lower(object COLLATE "C"), lower(name COLLATE "C"));
ALTER TABLE sc_catalog.validation_rules OWNER TO salescompel_owner;
ALTER TABLE sc_catalog.validation_rules ENABLE ROW LEVEL SECURITY;
ALTER TABLE sc_catalog.validation_rules FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sc_catalog.validation_rules
 USING (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''))
 WITH CHECK (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''));
GRANT SELECT ON sc_catalog.validation_rules TO salescompel_records;

DO $$
DECLARE
 tenant text;
 component record;
 doc xml;
 ns constant text := 'http://soap.sforce.com/2006/04/metadata';
BEGIN
 FOR tenant IN SELECT id FROM public.tenants LOOP
  PERFORM set_config('salescompel.tenant_id', tenant, true);
  FOR component IN SELECT * FROM sc_setup.metadata_components
    WHERE tenant_id=tenant AND type='ValidationRule' AND full_name ~ '^[^.]+\.[^.]+$'
     AND EXISTS (SELECT FROM sc_catalog.objects o WHERE o.tenant_id=tenant AND o.api_name=split_part(full_name,'.',1)) LOOP
   BEGIN
    doc := xmlparse(document convert_from(component.content,'UTF8'));
    IF cardinality(xpath('/m:validationRules',doc,ARRAY[ARRAY['m',ns]]))=0 THEN
     CONTINUE;
    END IF;
    INSERT INTO sc_catalog.validation_rules
     SELECT tenant,split_part(component.full_name,'.',1),split_part(component.full_name,'.',2),
      coalesce(v.active,false),coalesce(v.description,''),coalesce(v.formula,''),
      coalesce(v.message,''),nullif(v.display_field,''),component.modified_by,component.modified_at
     FROM XMLTABLE(XMLNAMESPACES(ns AS m), '/m:validationRules' PASSING doc
      COLUMNS active boolean PATH 'm:active', description text PATH 'm:description',
      formula text PATH 'm:errorConditionFormula', message text PATH 'm:errorMessage',
      display_field text PATH 'm:errorDisplayField') v;
    DELETE FROM sc_setup.metadata_components WHERE tenant_id=tenant
     AND type='ValidationRule' AND full_name=component.full_name;
   EXCEPTION WHEN data_exception OR cardinality_violation OR unique_violation THEN
    CONTINUE;
   END;
  END LOOP;
 END LOOP;
END $$;
