-- Plan 124: the ID that links a user to their account at an identity
-- provider. It is unique in the organization in any case: email addresses are
-- matched that way (docs/compat/plan-124-openid-sign-in.md, G124-01).
ALTER TABLE sc_setup.users ADD COLUMN federation_identifier varchar(512);
CREATE UNIQUE INDEX users_federation_identifier ON sc_setup.users(tenant_id,lower(federation_identifier COLLATE pg_c_utf8));
GRANT SELECT(federation_identifier) ON sc_setup.users TO salescompel_identity;

DO $$
DECLARE tid text; obj text; at integer;
BEGIN
 FOR tid IN SELECT id FROM public.tenants ORDER BY id LOOP
  PERFORM set_config('salescompel.tenant_id',tid,true);
  -- A tenant without a catalog is seeded in full when it is provisioned.
  CONTINUE WHEN NOT EXISTS(SELECT FROM sc_catalog.revisions WHERE tenant_id=tid);
  -- The field follows the seed's last own field (internal/metadata/seed_setup.go).
  SELECT id INTO STRICT obj FROM sc_catalog.objects WHERE tenant_id=tid AND api_name='User';
  SELECT ordinal+1 INTO STRICT at FROM sc_catalog.fields WHERE tenant_id=tid AND object_id=obj AND api_name='UserRoleId';
  UPDATE sc_catalog.fields SET ordinal=ordinal+1 WHERE tenant_id=tid AND object_id=obj AND ordinal>=at;
  INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal)
   VALUES(md5('field:'||tid||':User:FederationIdentifier'),tid,obj,'FederationIdentifier','federation_identifier','{"v":2,"field":{"name":"FederationIdentifier","label":"SAML Federation ID","type":"string","soapType":"xsd:string","nillable":true,"createable":true,"updateable":true,"externalId":false,"length":512,"precision":0,"scale":0,"digits":0,"referenceTo":[],"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}',at);
 END LOOP;
END $$;
