-- Plan 79: email folders and templates
-- (docs/compat/plan-79-email-templates.md, D79-07, D79-09, D79-19).
-- Both tables are metadata: only the deploy worker, which holds the owner
-- role, writes them. The runtime reads them.
CREATE TABLE sc_setup.email_folders(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 id varchar(18) NOT NULL CHECK(length(id)=18 AND left(id,3)='00l'),
 developer_name text NOT NULL CHECK(lower(developer_name COLLATE "C")<>'unfiled$public'),
 name varchar(80) NOT NULL,
 access_type text NOT NULL CHECK(access_type IN ('Public','PublicInternal','Shared','Hidden')),
 public_folder_access text CHECK(public_folder_access IN ('ReadOnly','ReadWrite')),
 modified_by text,
 modified_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(tenant_id,id)
);
CREATE UNIQUE INDEX email_folders_developer_name ON sc_setup.email_folders(tenant_id,lower(developer_name COLLATE "C"));

-- folder_id is what the catalog's FolderId reads: the folder row's ID, or the
-- tenant's Organization ID for unfiled$public, where email_folder_id is null.
-- The folder key has no action, so a folder that holds templates can't be
-- deleted; a tenant delete still removes both.
CREATE TABLE sc_setup.email_templates(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 id varchar(18) NOT NULL CHECK(length(id)=18 AND left(id,3)='00X'),
 folder_name text NOT NULL,
 folder_id varchar(18) NOT NULL,
 email_folder_id varchar(18) CHECK(email_folder_id IS NULL OR email_folder_id=folder_id),
 developer_name varchar(80) NOT NULL,
 name varchar(80) NOT NULL,
 template_type text NOT NULL CHECK(template_type IN ('text','html','custom','visualforce')),
 ui_type text NOT NULL DEFAULT 'Aloha' CHECK(ui_type IN ('Aloha','SFX','SFX_Sample')),
 is_active boolean NOT NULL DEFAULT false,
 subject varchar(1000),
 body text,
 html_value text,
 markup text,
 content bytea NOT NULL,
 encoding text,
 description varchar(4000),
 related_entity_type text,
 letterhead text,
 api_version numeric,
 has_attachments boolean NOT NULL DEFAULT false,
 created_by text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 modified_by text NOT NULL,
 modified_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(tenant_id,id),
 -- unfiled$public, and only it, has no folder row; its FolderId is the
 -- Organization ID (D79-09). A null folder key never names another folder.
 CHECK((email_folder_id IS NULL)=(folder_name='unfiled$public')),
 CHECK(email_folder_id IS NOT NULL OR left(folder_id,3)='00D'),
 FOREIGN KEY(tenant_id,email_folder_id) REFERENCES sc_setup.email_folders(tenant_id,id)
);
-- DeveloperName is unique in the org (S3), across folders.
CREATE UNIQUE INDEX email_templates_developer_name ON sc_setup.email_templates(tenant_id,lower(developer_name COLLATE "C"));

ALTER TABLE sc_setup.email_folders OWNER TO salescompel_owner;
ALTER TABLE sc_setup.email_folders ENABLE ROW LEVEL SECURITY;
ALTER TABLE sc_setup.email_folders FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sc_setup.email_folders
 USING (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''))
 WITH CHECK (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''));
GRANT SELECT ON sc_setup.email_folders TO salescompel_records;

ALTER TABLE sc_setup.email_templates OWNER TO salescompel_owner;
ALTER TABLE sc_setup.email_templates ENABLE ROW LEVEL SECURITY;
ALTER TABLE sc_setup.email_templates FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sc_setup.email_templates
 USING (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''))
 WITH CHECK (tenant_id=nullif(current_setting('salescompel.tenant_id',true),''));
GRANT SELECT ON sc_setup.email_templates TO salescompel_records;

-- The EmailTemplate catalog rows a new tenant gets (metadata.SeedTenant,
-- emailTemplateObject), and the file lookups' new EmailMessage target. Stored metadata_components rows are left as they are
-- and no template is made from them (D79-19).
DO $$
DECLARE tid text; oid text; clash text;
BEGIN
 FOR tid IN SELECT id FROM public.tenants ORDER BY id LOOP
  PERFORM set_config('salescompel.tenant_id',tid,true);
  -- A tenant without a catalog is seeded in full when it is provisioned.
  CONTINUE WHEN NOT EXISTS(SELECT FROM sc_catalog.revisions WHERE tenant_id=tid);
  -- A custom object that adopted 00X from loaded IDs before this migration
  -- would collide with EmailTemplate's prefix: stop with a clear message
  -- rather than a bare unique violation (as migration 35 does for 01Q).
  SELECT o.api_name INTO clash FROM sc_catalog.objects o WHERE o.tenant_id=tid AND o.prefix='00X' ORDER BY o.api_name LIMIT 1;
  IF FOUND THEN
   RAISE EXCEPTION 'migration 39: tenant % has object % with key prefix 00X, which EmailTemplate needs; change that object''s prefix first',tid,clash;
  END IF;
  oid := md5('object:'||tid||':EmailTemplate');
  INSERT INTO sc_catalog.objects(id,tenant_id,api_name,label,plural_label,standard,physical_schema,physical_table,prefix,searchable)
   VALUES(oid,tid,'EmailTemplate','Email Template','Email Templates',true,'sc_setup','email_templates','00X',false);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':EmailTemplate:Id'),tid,oid,'Id','id','{"v":2,"field":{"name":"Id","label":"Id","type":"id","soapType":"tns:ID","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Id"}}',0);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':EmailTemplate:Name'),tid,oid,'Name','name','{"v":2,"field":{"name":"Name","label":"Name","type":"string","soapType":"xsd:string","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":80,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":true,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}',1);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':EmailTemplate:DeveloperName'),tid,oid,'DeveloperName','developer_name','{"v":2,"field":{"name":"DeveloperName","label":"Developer Name","type":"string","soapType":"xsd:string","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":80,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}',2);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':EmailTemplate:FolderId'),tid,oid,'FolderId','folder_id','{"v":2,"field":{"name":"FolderId","label":"Folder ID","type":"string","soapType":"xsd:string","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":18,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}',3);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':EmailTemplate:FolderName'),tid,oid,'FolderName','folder_name','{"v":2,"field":{"name":"FolderName","label":"Folder Name","type":"string","soapType":"xsd:string","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":256,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}',4);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':EmailTemplate:TemplateType'),tid,oid,'TemplateType','template_type','{"v":2,"field":{"name":"TemplateType","label":"Template Type","type":"picklist","soapType":"xsd:string","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":40,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[{"active":true,"defaultValue":false,"label":"text","value":"text","validFor":null},{"active":true,"defaultValue":false,"label":"html","value":"html","validFor":null},{"active":true,"defaultValue":false,"label":"custom","value":"custom","validFor":null},{"active":true,"defaultValue":false,"label":"visualforce","value":"visualforce","validFor":null}],"restrictedPicklist":true,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Picklist"}}',5);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':EmailTemplate:UiType'),tid,oid,'UiType','ui_type','{"v":2,"field":{"name":"UiType","label":"UI Type","type":"picklist","soapType":"xsd:string","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":40,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[{"active":true,"defaultValue":false,"label":"Aloha","value":"Aloha","validFor":null},{"active":true,"defaultValue":false,"label":"SFX","value":"SFX","validFor":null},{"active":true,"defaultValue":false,"label":"SFX_Sample","value":"SFX_Sample","validFor":null}],"restrictedPicklist":true,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Picklist"}}',6);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':EmailTemplate:IsActive'),tid,oid,'IsActive','is_active','{"v":2,"field":{"name":"IsActive","label":"Active","type":"boolean","soapType":"xsd:boolean","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":false,"defaultedOnCreate":true,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Checkbox"}}',7);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':EmailTemplate:Subject'),tid,oid,'Subject','subject','{"v":2,"field":{"name":"Subject","label":"Subject","type":"string","soapType":"xsd:string","nillable":true,"createable":false,"updateable":false,"externalId":false,"length":1000,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}',8);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':EmailTemplate:Body'),tid,oid,'Body','body','{"v":2,"field":{"name":"Body","label":"Body","type":"textarea","soapType":"xsd:string","nillable":true,"createable":false,"updateable":false,"externalId":false,"length":384000,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":false,"sortable":false,"groupable":false,"unique":false},"options":{"kind":"LongTextArea"}}',9);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':EmailTemplate:HtmlValue'),tid,oid,'HtmlValue','html_value','{"v":2,"field":{"name":"HtmlValue","label":"HTML Value","type":"textarea","soapType":"xsd:string","nillable":true,"createable":false,"updateable":false,"externalId":false,"length":384000,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":false,"sortable":false,"groupable":false,"unique":false},"options":{"kind":"LongTextArea"}}',10);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':EmailTemplate:Markup'),tid,oid,'Markup','markup','{"v":2,"field":{"name":"Markup","label":"Markup","type":"textarea","soapType":"xsd:string","nillable":true,"createable":false,"updateable":false,"externalId":false,"length":1048576,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":false,"sortable":false,"groupable":false,"unique":false},"options":{"kind":"LongTextArea"}}',11);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':EmailTemplate:Encoding'),tid,oid,'Encoding','encoding','{"v":2,"field":{"name":"Encoding","label":"Encoding","type":"picklist","soapType":"xsd:string","nillable":true,"createable":false,"updateable":false,"externalId":false,"length":40,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[{"active":true,"defaultValue":false,"label":"UTF-8","value":"UTF-8","validFor":null},{"active":true,"defaultValue":false,"label":"ISO-8859-1","value":"ISO-8859-1","validFor":null},{"active":true,"defaultValue":false,"label":"Shift_JIS","value":"Shift_JIS","validFor":null},{"active":true,"defaultValue":false,"label":"ISO-2022-JP","value":"ISO-2022-JP","validFor":null},{"active":true,"defaultValue":false,"label":"EUC-JP","value":"EUC-JP","validFor":null},{"active":true,"defaultValue":false,"label":"ks_c_5601-1987","value":"ks_c_5601-1987","validFor":null},{"active":true,"defaultValue":false,"label":"Big5","value":"Big5","validFor":null},{"active":true,"defaultValue":false,"label":"Big5-HKSCS","value":"Big5-HKSCS","validFor":null},{"active":true,"defaultValue":false,"label":"GB2312","value":"GB2312","validFor":null},{"active":true,"defaultValue":false,"label":"x-SJIS_0213","value":"x-SJIS_0213","validFor":null}],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Picklist"}}',12);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':EmailTemplate:Description'),tid,oid,'Description','description','{"v":2,"field":{"name":"Description","label":"Description","type":"textarea","soapType":"xsd:string","nillable":true,"createable":false,"updateable":false,"externalId":false,"length":4000,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":false,"unique":false},"options":{"kind":"TextArea"}}',13);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':EmailTemplate:RelatedEntityType'),tid,oid,'RelatedEntityType','related_entity_type','{"v":2,"field":{"name":"RelatedEntityType","label":"Related Entity Type","type":"string","soapType":"xsd:string","nillable":true,"createable":false,"updateable":false,"externalId":false,"length":255,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}',14);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':EmailTemplate:ApiVersion'),tid,oid,'ApiVersion','api_version','{"v":2,"field":{"name":"ApiVersion","label":"API Version","type":"double","soapType":"xsd:double","nillable":true,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":false,"unique":false},"options":{"kind":"Number"}}',15);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':EmailTemplate:CreatedById'),tid,oid,'CreatedById','created_by','{"v":2,"field":{"name":"CreatedById","label":"Created By ID","type":"reference","soapType":"tns:ID","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":18,"precision":0,"scale":0,"digits":0,"referenceTo":["User"],"relationshipName":"CreatedBy","relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":true,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Lookup","deleteBehavior":"Restrict"}}',16);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':EmailTemplate:CreatedDate'),tid,oid,'CreatedDate','created_at','{"v":2,"field":{"name":"CreatedDate","label":"Created Date","type":"datetime","soapType":"xsd:dateTime","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":false,"unique":false},"options":{"kind":"DateTime"}}',17);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':EmailTemplate:LastModifiedById'),tid,oid,'LastModifiedById','modified_by','{"v":2,"field":{"name":"LastModifiedById","label":"Last Modified By ID","type":"reference","soapType":"tns:ID","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":18,"precision":0,"scale":0,"digits":0,"referenceTo":["User"],"relationshipName":"LastModifiedBy","relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":true,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Lookup","deleteBehavior":"Restrict"}}',18);
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES(md5('field:'||tid||':EmailTemplate:LastModifiedDate'),tid,oid,'LastModifiedDate','modified_at','{"v":2,"field":{"name":"LastModifiedDate","label":"Last Modified Date","type":"datetime","soapType":"xsd:dateTime","nillable":false,"createable":false,"updateable":false,"externalId":false,"length":0,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":false,"unique":false},"options":{"kind":"DateTime"}}',19);
  -- A logged email may hold files (D79-13): the file lookups gain
  -- EmailMessage on upgrade as on a fresh seed; EmailMessageRelation never.
  UPDATE sc_catalog.fields f SET definition=jsonb_set(f.definition,'{field,referenceTo}',
   ((f.definition#>'{field,referenceTo}') - 'User') || '["EmailMessage"]'::jsonb ||
   CASE WHEN o.api_name='Attachment' THEN '[]'::jsonb ELSE '["User"]'::jsonb END)
  FROM sc_catalog.objects o
  WHERE f.tenant_id=tid AND o.tenant_id=tid AND o.id=f.object_id AND o.standard
   AND (o.api_name,f.api_name) IN (('Attachment','ParentId'),('ContentDocumentLink','LinkedEntityId'),('ContentVersion','FirstPublishLocationId'))
   AND NOT ((f.definition#>'{field,referenceTo}') ? 'EmailMessage');
 END LOOP;
END $$;
