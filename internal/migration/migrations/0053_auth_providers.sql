-- Plan 124: OpenID Connect providers. The operator links each to one
-- organization; the client secret stays in the server's environment. The
-- server only reads them.
CREATE TABLE public.auth_providers (
 name text PRIMARY KEY CHECK (name ~ '^[a-z][a-z0-9-]{0,39}$'),
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 label text NOT NULL,
 issuer text NOT NULL,
 client_id text NOT NULL,
 match text NOT NULL CHECK (match IN ('sub','email')),
 active boolean NOT NULL DEFAULT true
);
CREATE INDEX auth_providers_tenant ON public.auth_providers(tenant_id);
ALTER TABLE public.auth_providers OWNER TO salescompel_owner;
GRANT SELECT ON public.auth_providers TO salescompel_identity;

-- A pending sign-in that went to a provider. Rows end after ten minutes, as
-- before.
ALTER TABLE public.oauth_requests
 ADD COLUMN provider text,
 ADD COLUMN provider_state_hash text,
 ADD COLUMN provider_nonce text,
 ADD COLUMN provider_verifier text,
 ADD COLUMN provider_cookie_hash text;
CREATE UNIQUE INDEX oauth_requests_provider_state ON public.oauth_requests(provider_state_hash);
