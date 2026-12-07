CREATE TABLE sc_setup.metadata_jobs(
 id text NOT NULL,
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 kind text NOT NULL CHECK(kind IN ('deploy','retrieve')),
 created_by text NOT NULL,
 status text NOT NULL,
 options jsonb NOT NULL DEFAULT '{}',
 result jsonb,
 zip bytea,
 state_detail text,
 created_at timestamptz NOT NULL DEFAULT now(),
 started_at timestamptz,
 completed_at timestamptz,
 PRIMARY KEY(tenant_id,id)
);

CREATE TABLE sc_setup.metadata_components(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 type text NOT NULL,
 full_name text NOT NULL,
 path text NOT NULL,
 content bytea NOT NULL,
 sha256 text NOT NULL,
 modified_by text NOT NULL,
 modified_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(tenant_id,type,full_name)
);

CREATE TABLE sc_setup.metadata_remainders(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 type text NOT NULL,
 full_name text NOT NULL,
 xml text NOT NULL,
 PRIMARY KEY(tenant_id,type,full_name)
);

CREATE TABLE sc_setup.record_types(
 id text NOT NULL,
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 sobject_type text NOT NULL,
 developer_name text NOT NULL,
 name text NOT NULL,
 description text,
 is_active boolean NOT NULL DEFAULT true,
 business_process text,
 business_process_id text GENERATED ALWAYS AS (NULL::text) STORED,
 namespace_prefix text GENERATED ALWAYS AS (NULL::text) STORED,
 created_by text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 modified_by text NOT NULL,
 modified_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(tenant_id,id),
 UNIQUE(tenant_id,sobject_type,developer_name),
 UNIQUE(tenant_id,id,sobject_type)
);

CREATE TABLE sc_setup.record_type_visibilities(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 parent_id text NOT NULL,
 record_type_id text NOT NULL,
 sobject_type text NOT NULL,
 visible boolean NOT NULL,
 is_default boolean NOT NULL,
 PRIMARY KEY(tenant_id,parent_id,record_type_id),
 FOREIGN KEY(tenant_id,parent_id) REFERENCES sc_setup.permission_sets(tenant_id,id) ON DELETE CASCADE,
 FOREIGN KEY(tenant_id,record_type_id,sobject_type) REFERENCES sc_setup.record_types(tenant_id,id,sobject_type) ON DELETE CASCADE
);
CREATE UNIQUE INDEX record_type_one_default ON sc_setup.record_type_visibilities(tenant_id,parent_id,sobject_type) WHERE is_default;

DO $$
DECLARE r text;
BEGIN
 FOREACH r IN ARRAY ARRAY['metadata_jobs','metadata_components','metadata_remainders','record_types','record_type_visibilities'] LOOP
  EXECUTE format('ALTER TABLE sc_setup.%I OWNER TO salescompel_owner',r);
  EXECUTE format('ALTER TABLE sc_setup.%I ENABLE ROW LEVEL SECURITY',r);
  EXECUTE format('ALTER TABLE sc_setup.%I FORCE ROW LEVEL SECURITY',r);
  EXECUTE format('CREATE POLICY tenant_isolation ON sc_setup.%I USING(tenant_id=nullif(current_setting(''salescompel.tenant_id'',true),'''')) WITH CHECK(tenant_id=nullif(current_setting(''salescompel.tenant_id'',true),''''))',r);
 END LOOP;
END $$;

DO $$
DECLARE tid text; oid text;
BEGIN
 FOR tid IN SELECT id FROM public.tenants ORDER BY id LOOP
  PERFORM set_config('salescompel.tenant_id',tid,true);
  -- A tenant without a catalog is seeded in full when it is provisioned.
  CONTINUE WHEN NOT EXISTS(SELECT FROM sc_catalog.revisions WHERE tenant_id=tid);
  oid := md5('object:'||tid||':RecordType');
  INSERT INTO sc_catalog.objects(id,tenant_id,api_name,label,plural_label,standard,physical_schema,physical_table,prefix,searchable)
   VALUES(oid,tid,'RecordType','Record Type','Record Types',true,'sc_setup','record_types','012',false);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':RecordType:Id'),tid,oid,'Id','id','{"v":2,"field":{"name":"Id","label":"Id","type":"id","soapType":"tns:ID","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Id"}}',0);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':RecordType:Name'),tid,oid,'Name','name','{"v":2,"field":{"name":"Name","label":"Record Type Label","type":"string","soapType":"xsd:string","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":80,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":true,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}',1);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':RecordType:DeveloperName'),tid,oid,'DeveloperName','developer_name','{"v":2,"field":{"name":"DeveloperName","label":"Developer Name","type":"string","soapType":"xsd:string","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":80,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}',2);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':RecordType:Description'),tid,oid,'Description','description','{"v":2,"field":{"name":"Description","label":"Description","type":"string","soapType":"xsd:string","nillable":true,"createable":false,"updateable":false,"externalId":false,"length":255,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}',3);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':RecordType:SobjectType'),tid,oid,'SobjectType','sobject_type','{"v":2,"field":{"name":"SobjectType","label":"SObject Type Name","type":"string","soapType":"xsd:string","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":255,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}',4);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':RecordType:IsActive'),tid,oid,'IsActive','is_active','{"v":2,"field":{"name":"IsActive","label":"Active","type":"boolean","soapType":"xsd:boolean","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":false,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Checkbox"}}',5);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':RecordType:BusinessProcessId'),tid,oid,'BusinessProcessId','business_process_id','{"v":2,"field":{"name":"BusinessProcessId","label":"Business Process ID","type":"id","soapType":"tns:ID","nillable":true,"createable":false,"updateable":false,"externalId":false,"length":18,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Id"}}',6);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':RecordType:NamespacePrefix'),tid,oid,'NamespacePrefix','namespace_prefix','{"v":2,"field":{"name":"NamespacePrefix","label":"Namespace Prefix","type":"string","soapType":"xsd:string","nillable":true,"createable":false,"updateable":false,"externalId":false,"length":15,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}',7);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':RecordType:CreatedById'),tid,oid,'CreatedById','created_by','{"v":2,"field":{"name":"CreatedById","label":"Created By ID","type":"reference","soapType":"tns:ID","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":18,"precision":0,"scale":0,"digits":0,"referenceTo":["User"],"relationshipName":"CreatedBy","relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":true,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Lookup","deleteBehavior":"Restrict"}}',8);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':RecordType:CreatedDate'),tid,oid,'CreatedDate','created_at','{"v":2,"field":{"name":"CreatedDate","label":"Created Date","type":"datetime","soapType":"xsd:dateTime","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":false,"unique":false},"options":{"kind":"DateTime"}}',9);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':RecordType:LastModifiedById'),tid,oid,'LastModifiedById','modified_by','{"v":2,"field":{"name":"LastModifiedById","label":"Last Modified By ID","type":"reference","soapType":"tns:ID","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":18,"precision":0,"scale":0,"digits":0,"referenceTo":["User"],"relationshipName":"LastModifiedBy","relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":true,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Lookup","deleteBehavior":"Restrict"}}',10);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':RecordType:LastModifiedDate'),tid,oid,'LastModifiedDate','modified_at','{"v":2,"field":{"name":"LastModifiedDate","label":"Last Modified Date","type":"datetime","soapType":"xsd:dateTime","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":false,"unique":false},"options":{"kind":"DateTime"}}',11);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':RecordType:SystemModstamp'),tid,oid,'SystemModstamp','modified_at','{"v":2,"field":{"name":"SystemModstamp","label":"System Modstamp","type":"datetime","soapType":"xsd:dateTime","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":false,"unique":false},"options":{"kind":"DateTime"}}',12);
 END LOOP;
END $$;
GRANT SELECT,INSERT ON sc_setup.metadata_jobs TO salescompel_records;
GRANT SELECT ON sc_setup.metadata_components,sc_setup.record_types,sc_setup.record_type_visibilities TO salescompel_records;
