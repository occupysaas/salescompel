# Plan 124 OpenID Connect Sign-in Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** People sign in to SalesCompel through an OpenID Connect provider that the operator linked to their organization.

**Architecture:** A new package `internal/oidc` talks to providers and checks ID tokens; it knows no database. `internal/platform` stores providers, keeps the pending sign-in on the existing `oauth_requests` row, finds the user and issues SalesCompel's own code. The CLI manages providers.

**Tech Stack:** Go 1.26, PostgreSQL 17, `github.com/coreos/go-oidc/v3`, `golang.org/x/oauth2`, Vue 3 (no app change expected), Playwright.

**Spec:** `docs/superpowers/specs/2026-12-23-plan-124-openid-sign-in-design.md`

## Global Constraints

- Starts after `0.1.0-rc.1` is published. Rebase on `main` first: Plan 85 changes `runtime_privileges.go` and `migrate.go`.
- Secret: read by `serve` from `SALESCOMPEL_AUTH_SECRET_<NAME>` (capitals, `-` as `_`); never stored, printed or logged.
- Algorithms: RS256, PS256, ES256 only. HTTPS only, plain HTTP on loopback. No redirects.
- A provider signs people in to its own organization only. No user is created.
- Logs name the provider and the reason; never an address, token or code.
- A provider problem never stops `serve` from starting or password sign-in from working.
- No test checks elapsed time. No source file over 500 lines. Commits are signed off.
- New texts go in every file of `locales/messages`.

## Review Focus

- Two browser tabs signing in at once: each finishes, or fails cleanly; neither gets the other's session. (Task 4)
- The user is deactivated, or the Federation ID changed, while they are at the provider: refused. (Task 4)
- The person presses Back after signing in, or reloads the callback: a clear page, no second code. (Task 4)
- The provider sends `email_verified` as the text `"true"`, or no email: refused. (Task 2)
- An issuer with and without the final slash: works as the provider spells it, and `check` names the mismatch. (Task 2)

---

### Task 1: Federation ID on users

**Files:** Create `internal/migration/migrations/NNNN_federation_identifier.sql`, `docs/compat/plan-124-openid-sign-in.md` (observations). Modify `internal/metadata/seed_setup.go`, `internal/records/setup_write_users.go`, `internal/load/users.go`, `internal/platform/runtime_privileges.go`, `internal/platform/oauth_store.go`, the `user` command. Tests beside each.

**Interfaces — Produces:** column `sc_setup.users.federation_identifier varchar(512)`; field `User.FederationIdentifier`; `(*Store).SetFederationID(ctx, username, id string) error`; `salescompel user set-federation-id` (reads `SALESCOMPEL_USERNAME`, `SALESCOMPEL_FEDERATION_ID`).

- [ ] **Step 1:** Observe on the trial org over REST: describe of the field, a duplicate, a duplicate that differs in case, an empty string, 513 characters. Record results; a difference in case handling becomes a gap.
- [ ] **Step 2: Failing tests.** `TestFederationIdentifier`: create and update over REST round-trip; duplicate within the org gives the observed error, also with another case; the same value in a second org is accepted; 513 characters give `STRING_TOO_LONG`; a user without Manage Users can't write it. `TestFederationIdentifierMigration`: a tenant made before the migration describes the field. `TestLoadUsersFederationID`: a created user keeps the source's value, and a clash leaves it empty and reports it.
- [ ] **Step 3:** Run them. Expected: FAIL, unknown field.
- [ ] **Step 4:** Implement. The migration adds the column, `UNIQUE (tenant_id, lower(federation_identifier))`, the catalog field for existing tenants as earlier migrations do, and `GRANT SELECT(federation_identifier)` to `salescompel_identity`; extend the exact column list in `runtime_privileges.go`.
- [ ] **Step 5:** Run them and the catalog-enumerating tests. Expected: PASS. Commit `Add the Federation ID to users`.

### Task 2: Check a provider's answer

**Files:** Create `internal/oidc/{provider,verify,http}.go`, `internal/oidc/oidctest/server.go` (a made-up provider for tests), tests. Modify `go.mod`, `docs/packages.md`.

**Interfaces — Produces:**

```go
type Config struct{ Name, Label, Issuer, ClientID, Secret, RedirectURL, Match string } // Match: "sub" or "email"
type Pending struct{ State, Nonce, Verifier string }
type Client struct{ /* caches discovery and keys */ }
func NewClient(hc *http.Client) *Client                                   // nil: the safe default
func (c *Client) Start(ctx context.Context, cfg Config) (url string, p Pending, err error)
func (c *Client) Finish(ctx context.Context, cfg Config, p Pending, code string) (match string, err error)
func (c *Client) Check(ctx context.Context, cfg Config) error
type Reason string // what a log may say; every error from Finish has one: ReasonOf(err)
```

- [ ] **Step 1:** Check the licences of both modules and what they bring in; run `scripts/go-licenses.sh`. If one isn't permissive, stop and ask.
- [ ] **Step 2: Failing tests.** `TestFinish`, one case per check, each valid but for one thing: good `sub`; good email in other capitals; wrong key; `alg` none; HS256 signed with the client secret; wrong issuer; wrong audience; two audiences without our `azp`; expired; wrong nonce; missing nonce; `email_verified` false, missing, and `"true"` as text; no email; no ID token. `TestStart`: S256 challenge, state and nonce differ on every call. `TestKeyChange`: a new key is fetched once. `TestSafeHTTP`: refuses `http://` hosts, redirects and an answer over 1 MiB. `TestCheckIssuerSlash`: the error shows both spellings.
- [ ] **Step 3:** Run them. Expected: FAIL, package missing.
- [ ] **Step 4:** Implement. Limit algorithms in the verifier's config; check `azp` and the claims ourselves, since the library leaves those to its caller.
- [ ] **Step 5:** Run `go test -race ./internal/oidc/...`. Expected: PASS. Commit `Check answers from OpenID Connect providers`.

### Task 3: Link an organization to a provider

**Files:** Create `internal/migration/migrations/NNNN_auth_providers.sql`, `internal/platform/auth_providers.go`, `cmd/salescompel/auth_provider.go`, tests. Modify `main.go`, `runtime_privileges.go`.

**Interfaces — Consumes:** `oidc.Config`, `(*oidc.Client).Check`. **Produces:** table `public.auth_providers(name PRIMARY KEY, tenant_id → tenants ON DELETE CASCADE, label, issuer, client_id, match, active)`; `type AuthProvider`; `(*Store).SetAuthProvider`, `ListAuthProviders(ctx, tenant)`, `EnableAuthProvider(ctx, tenant, name, on)`, `RemoveAuthProvider`, `ActiveAuthProviders(ctx) ([]AuthProvider, error)`; `SecretVariable(name string) string`; columns on `oauth_requests`: `provider`, `provider_state_hash`, `provider_nonce`, `provider_verifier`, `provider_cookie_hash`.

- [ ] **Step 1: Failing tests.** `TestAuthProviders`: set, change, list, disable, remove; a name used by another tenant is refused; unknown tenant refused. `TestSecretVariable`: `my-idp` → `SALESCOMPEL_AUTH_SECRET_MY_IDP`. `TestAuthProviderCommand`: bad names (outside `^[a-z][a-z0-9-]{0,39}$`), issuers and match rules are refused; `set` prints the callback URL and variable; output never holds the secret. `TestRuntimeCannotChangeProviders`: records login can't read the table, identity login can't write it.
- [ ] **Step 2:** Run them. Expected: FAIL. **Step 3:** Implement. **Step 4:** Expected: PASS, and `TestDeleteRehearsalTenant` still passes.
- [ ] **Step 5:** Commit `Link an organization to a sign-in provider`.

### Task 4: Sign in

**Files:** Create `internal/platform/oidc_signin.go`, `internal/platform/oidc_signin_test.go`. Modify `oauth_page.go`, `oauth_page.html`, `oauth_page.css`, `http_preauth.go`, `throttle.go`, `cmd/salescompel/serve.go`, `locales/messages/*`.

**Interfaces — Consumes:** everything above, `IssueCode`, `LoadAuthRequest`, `DeleteAuthRequest`. **Produces:** `Options.Providers` (config with secrets, read once by `serve`) and `Options.OIDC *oidc.Client`; route `GET /services/authcallback/<name>`; form field `provider` on `POST /services/oauth2/authorize`.

- [ ] **Step 1: Failing tests** against `oidctest`, with one tenant, user and server for all subtests. Works: button to token, and the token is that user's. Refused, with no code issued: unknown Federation ID; inactive user; the matching user is in another organization; the app belongs to another organization; wrong or missing cookie; wrong state; replayed callback; expired request; the provider answers `error`; disabled provider; user deactivated, or ID changed, while away. `TestSignInTwoTabs`. `TestPasswordWithoutProvider`: password sign-in works while the provider is down and while its secret is missing, and the button is absent in the second case. `TestSignInLog`: the log has the reason, and no address, code or token.
- [ ] **Step 2:** Run them. Expected: FAIL.
- [ ] **Step 3:** Implement. Claim the pending row with one `DELETE … RETURNING` before calling the provider, so that a replay finds nothing. Read the user and `auth_version` after the provider answered, and pass the version to `IssueCode` as the password path does. The callback cookie is `Lax`, `HttpOnly`, `Secure`, on the callback path, one per provider request. The callback counts against the address throttle.
- [ ] **Step 4:** Expected: PASS, with all existing OAuth and session tests. Commit `Sign in with an OpenID Connect provider`.

### Task 5: Through a real zeroauthy, and the docs

**Files:** Create `web/tests/oidc.spec.ts` (or beside the existing browser specs), a zeroauthy seed for it, `docs/sign-in-providers.md`, `openspec/changes/plan-124-openid-sign-in/`. Modify the acceptance workflow and scripts, `docs/deployment.md`, `docs/compatibility.md`, `docs/compat/README.md`, `docs/compat/plan-36-application-shell.md` (close G36-14), `docs/paths/README.md`, `CHANGELOG.md`.

- [ ] **Step 1:** Browser test: press the button, sign in at a seeded zeroauthy pinned by digest, land in the app as the right user; a zeroauthy user without a SalesCompel user sees the refusal. It runs in CI only, in an existing acceptance group.
- [ ] **Step 2:** Guide: set up a provider, zeroauthy as the example, matching and its risk with reused addresses, what to do when it fails. Record decisions, and gaps for provider sign-out, SAML and the Setup page.
- [ ] **Step 3:** File size, migration order, DCO, `gofmt`, `go vet ./...`, licence script, lab check. Commit `Document sign-in providers and test them with zeroauthy`.
- [ ] **Step 4:** Fresh review of the whole branch and a security review; fix what matters; push; PR; merge after green CI.

### Task 6: Turn it on for sales.authrizer.com

- [ ] **Step 1:** Give the maintainer the command that makes `SALESCOMPEL_CLIENT_SECRET`, and the DNS record for `auth-sales`. Wait for both.
- [ ] **Step 2:** Pull request in `authrizer-website` (seed, `.do/auth.yaml`, its deploy workflow, render test). Merge when green. Check that `authrizer.com`'s own sign-in still works and that the new discovery document answers.
- [ ] **Step 3:** After the next release candidate is deployed: set the secret on the server, run `auth-provider set` and `check`, set a Federation ID on a made-up user, and sign in with a Mailinator address.
