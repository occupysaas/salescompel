-- Plan 104: Named and External Credentials (docs/compat/plan-104-named-credentials-callouts.md).
-- The six credential tables are read and written by the records role inside
-- the tenant's transaction (D104-02). Secrets live only in credential_secrets,
-- sealed, and only the identity role may read or write that table. The records
-- role has no grant on it: deleting a secret's owner row cascades through the
-- foreign key, which runs as the table owner.
CREATE TABLE sc_setup.external_credentials(
 id varchar(18) NOT NULL CHECK(length(id)=18),
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 name varchar(255) NOT NULL,
 label varchar(255) NOT NULL,
 description text,
 protocol text NOT NULL CHECK(protocol IN ('NoAuthentication','Basic','Custom','Oauth')),
 revision bigint NOT NULL DEFAULT 1,
 PRIMARY KEY(tenant_id,id)
);
CREATE UNIQUE INDEX external_credentials_name ON sc_setup.external_credentials(tenant_id,lower(name COLLATE "C"));

CREATE TABLE sc_setup.named_credentials(
 id varchar(18) NOT NULL CHECK(length(id)=18),
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 name varchar(255) NOT NULL,
 label varchar(255) NOT NULL,
 description text,
 kind text NOT NULL CHECK(kind IN ('SecuredEndpoint','Legacy')),
 callout_status text NOT NULL DEFAULT 'Enabled' CHECK(callout_status IN ('Enabled','Disabled')),
 generate_authorization_header boolean NOT NULL DEFAULT true,
 allow_merge_fields_in_header boolean NOT NULL DEFAULT false,
 allow_merge_fields_in_body boolean NOT NULL DEFAULT false,
 url text,
 external_credential_id varchar(18),
 principal_type text,
 protocol text,
 username text,
 namespaces jsonb NOT NULL DEFAULT '{}' CHECK(jsonb_typeof(namespaces)='object'),
 revision bigint NOT NULL DEFAULT 1,
 PRIMARY KEY(tenant_id,id),
 FOREIGN KEY(tenant_id,external_credential_id) REFERENCES sc_setup.external_credentials(tenant_id,id) ON DELETE RESTRICT,
 -- A legacy credential names no External Credential; a current one keeps no
 -- legacy authentication fields.
 CHECK(kind<>'Legacy' OR external_credential_id IS NULL),
 CHECK(kind<>'SecuredEndpoint' OR (principal_type IS NULL AND protocol IS NULL AND username IS NULL)),
 -- The legacy kinds this plan accepts (Director, 2026-12-24): Anonymous or a
 -- named user, with no authentication or a password.
 CHECK(principal_type IS NULL OR principal_type IN ('Anonymous','NamedUser')),
 CHECK(protocol IS NULL OR protocol IN ('NoAuthentication','Password'))
);
CREATE UNIQUE INDEX named_credentials_name ON sc_setup.named_credentials(tenant_id,lower(name COLLATE "C"));
CREATE INDEX named_credentials_external ON sc_setup.named_credentials(tenant_id,external_credential_id) WHERE external_credential_id IS NOT NULL;

CREATE TABLE sc_setup.named_credential_headers(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 credential_id varchar(18) NOT NULL,
 name varchar(255) NOT NULL,
 value text NOT NULL,
 sequence_number integer NOT NULL,
 PRIMARY KEY(tenant_id,credential_id,name),
 FOREIGN KEY(tenant_id,credential_id) REFERENCES sc_setup.named_credentials(tenant_id,id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX named_credential_headers_name ON sc_setup.named_credential_headers(tenant_id,credential_id,lower(name COLLATE "C"));

CREATE TABLE sc_setup.external_credential_parameters(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 credential_id varchar(18) NOT NULL,
 type text NOT NULL CHECK(type IN ('AuthHeader','AuthParameter','AuthProtocolVariant','AuthProviderUrl','AdditionalRefreshStatusCode')),
 name varchar(255) NOT NULL,
 value text NOT NULL,
 sequence_number integer,
 PRIMARY KEY(tenant_id,credential_id,type,name),
 FOREIGN KEY(tenant_id,credential_id) REFERENCES sc_setup.external_credentials(tenant_id,id) ON DELETE CASCADE
);
-- A parameter name is unique per credential and type, in any case (assumed).
CREATE UNIQUE INDEX external_credential_parameters_name ON sc_setup.external_credential_parameters(tenant_id,credential_id,type,lower(name COLLATE "C"));

CREATE TABLE sc_setup.external_credential_principals(
 id varchar(18) NOT NULL CHECK(length(id)=18),
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 credential_id varchar(18) NOT NULL,
 name varchar(255) NOT NULL,
 sequence_number integer NOT NULL,
 permission_set_name varchar(80),
 PRIMARY KEY(tenant_id,id),
 FOREIGN KEY(tenant_id,credential_id) REFERENCES sc_setup.external_credentials(tenant_id,id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX external_credential_principals_name ON sc_setup.external_credential_principals(tenant_id,credential_id,lower(name COLLATE "C"));

-- A profile's grant is stored on the profile's own permission set.
CREATE TABLE sc_setup.external_credential_principal_access(
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 principal_id varchar(18) NOT NULL,
 permission_set_id varchar(18) NOT NULL,
 PRIMARY KEY(tenant_id,principal_id,permission_set_id),
 FOREIGN KEY(tenant_id,principal_id) REFERENCES sc_setup.external_credential_principals(tenant_id,id) ON DELETE CASCADE,
 FOREIGN KEY(tenant_id,permission_set_id) REFERENCES sc_setup.permission_sets(tenant_id,id) ON DELETE CASCADE
);
CREATE INDEX external_credential_principal_access_set ON sc_setup.external_credential_principal_access(tenant_id,permission_set_id);

-- One sealed value per owner and name: the owner is a legacy Named Credential
-- or an External Credential principal, never both (D104-02, D104-04).
CREATE TABLE sc_setup.credential_secrets(
 id varchar(18) NOT NULL CHECK(length(id)=18),
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 named_credential_id varchar(18),
 principal_id varchar(18),
 name varchar(255) NOT NULL,
 key_id text NOT NULL CHECK(key_id<>''),
 nonce bytea NOT NULL CHECK(length(nonce)=12),
 ciphertext bytea NOT NULL CHECK(length(ciphertext)>=16),
 changed_by varchar(18),
 changed_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(tenant_id,id),
 CONSTRAINT credential_secrets_one_owner CHECK(num_nonnulls(named_credential_id,principal_id)=1),
 FOREIGN KEY(tenant_id,named_credential_id) REFERENCES sc_setup.named_credentials(tenant_id,id) ON DELETE CASCADE,
 FOREIGN KEY(tenant_id,principal_id) REFERENCES sc_setup.external_credential_principals(tenant_id,id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX credential_secrets_named_name ON sc_setup.credential_secrets(tenant_id,named_credential_id,lower(name COLLATE "C")) WHERE named_credential_id IS NOT NULL;
CREATE UNIQUE INDEX credential_secrets_principal_name ON sc_setup.credential_secrets(tenant_id,principal_id,lower(name COLLATE "C")) WHERE principal_id IS NOT NULL;
-- Key rotation counts rows per key.
CREATE INDEX credential_secrets_key ON sc_setup.credential_secrets(tenant_id,key_id);

DO $$
DECLARE r text;
BEGIN
 FOREACH r IN ARRAY ARRAY['external_credentials','named_credentials','named_credential_headers','external_credential_parameters',
  'external_credential_principals','external_credential_principal_access'] LOOP
  EXECUTE format('ALTER TABLE sc_setup.%I OWNER TO salescompel_owner',r);
  EXECUTE format('ALTER TABLE sc_setup.%I ENABLE ROW LEVEL SECURITY',r);
  EXECUTE format('ALTER TABLE sc_setup.%I FORCE ROW LEVEL SECURITY',r);
  EXECUTE format('CREATE POLICY tenant_isolation ON sc_setup.%I USING(tenant_id=nullif(current_setting(''salescompel.tenant_id'',true),'''')) WITH CHECK(tenant_id=nullif(current_setting(''salescompel.tenant_id'',true),''''))',r);
  EXECUTE format('GRANT SELECT,INSERT,UPDATE,DELETE ON sc_setup.%I TO salescompel_records',r);
 END LOOP;
END $$;

ALTER TABLE sc_setup.credential_secrets OWNER TO salescompel_owner;
ALTER TABLE sc_setup.credential_secrets ENABLE ROW LEVEL SECURITY;
ALTER TABLE sc_setup.credential_secrets FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sc_setup.credential_secrets USING(tenant_id=nullif(current_setting('salescompel.tenant_id',true),'')) WITH CHECK(tenant_id=nullif(current_setting('salescompel.tenant_id',true),''));
GRANT SELECT,INSERT,UPDATE,DELETE ON sc_setup.credential_secrets TO salescompel_identity;
