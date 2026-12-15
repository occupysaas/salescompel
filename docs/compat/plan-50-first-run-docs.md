# Plan 50 — First-run documentation: observations, decisions and gaps

Status: 2026-12-15 (UTC), in progress on branch `plan-50-first-run-docs`. See
the [design](../superpowers/specs/2026-12-15-plan-50-first-run-docs-design.md)
and the [implementation plan](../superpowers/plans/2026-12-15-plan-50-first-run-docs.md).

## How it was observed

Task 1 walked through a first run by hand on 2026-12-15 at `4df440ee`. It
used a local `go build ./cmd/salescompel`, the `postgres:17` image (default
collation `en_US.utf8`, libc provider), and the role setup from the
[plan 27 operator guide](plan-27-dynamic-schema.md#operator-setup-and-upgrade).
No Salesforce org was involved; this plan documents SalesCompel itself.

## Decisions

| ID | Subject | Decision and evidence |
| --- | --- | --- |
| D50-01 | Quickstart path | A Compose file in the repository. Maintainer, 2026-12-15. |
| D50-02 | Image source | Compose pulls the released `ghcr.io/occupysaas/salescompel` image by default; `compose.build.yaml` builds from the checkout and tags `salescompel:local`. Maintainer, 2026-12-15. |
| D50-03 | Migration URL | The operator URL that runs `migrate up` must set its role to the owner group (`options=-c role=salescompel_owner`). Without it, new schemas would belong to the operator login. The metadata worker and `user create` use the operator URL without the option: they take the owner role themselves where they need it. Observed: `migrate up` exit 0 with the option. |
| D50-04 | First tenant and admin | `salescompel user create` creates the tenant when it doesn't exist and seeds it, so no other setup command is needed. Observed: exit 0, the new user's id printed. |
| D50-05 | Repeated `user create` | A second run fails with "user could not be created; username may already exist" (exit 1). The image has no shell, so Compose can't tolerate that failure. Plan 50 adds `SALESCOMPEL_IF_EXISTS=keep`, which leaves an existing user unchanged and exits 0. |
| D50-06 | Short password | An 11-character password failed with "invalid user configuration". Plan 50 names the 12-character rule in the message. |
| D50-07 | Client sign-in | The client ID `PlatformCLI` works with no OAuth app: the authorization page, sign-in and code exchange gave an access token, and that token created an Account. So `sf org login web --instance-url http://localhost:8080` needs no setup step. The server has no password grant; scripts sign in through the authorization page as a browser does. |
| D50-08 | Readiness | `GET /services/data` answers 401 without a token. A readiness check waits for any HTTP answer from `GET /services/oauth2/authorize`, which serves its page without a token. |
| D50-09 | Stability promise | Covers the Salesforce-compatible APIs, the CLI, environment variables and configuration, and the database upgrade path. Not covered: the web UI, `internal/` packages and the `candidate/*` endpoints. See the [promise](../stability.md). |
| D50-10 | Compatibility page | Lists what's not in the first release, then the gaps a simple org is likely to hit, then every stored-not-enforced item, then what works. Each line links its per-plan record. Every later plan's docs step keeps it current. |

## Gaps

| ID | Gap |
| --- | --- |
| G50-01 | The clean-machine quickstart test by someone other than the docs' author (roadmap exit criterion) is pending. |
| G50-02 | No image exists until `0.1.0` is released, and the GHCR package is private until the one-time step in `RELEASING.md`. Until then the quickstart uses the source build. |
| G50-03 | No rolling `main` image (maintainer, 2026-12-15: later). |
