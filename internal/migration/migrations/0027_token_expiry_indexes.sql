-- Plan 48, F48-07 (docs/compat/plan-48-security-review.md). Issuing a token
-- and opening the authorize page delete the expired rows of every tenant;
-- without these indexes each of them reads the whole table.
CREATE INDEX oauth_access_expires ON public.oauth_access_tokens(expires_at);
CREATE INDEX oauth_jwt_ids_expires ON public.oauth_jwt_ids(expires_at);
CREATE INDEX oauth_requests_expires ON public.oauth_requests(expires_at);
