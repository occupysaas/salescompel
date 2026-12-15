# Plan 50 — First-run documentation: observations, decisions and gaps

Status: 2026-12-15 (UTC), implemented on branch `plan-50-first-run-docs`:
Tasks 1-10 of the plan are done. The clean-machine test (G50-01) is open. See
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
| D50-11 | Plain HTTP in a container | `serve` refuses plain HTTP on a non-loopback address ("non-loopback listeners require TLS"), and a container must listen on one for its published port to reach it. The Compose server listens on `127.0.0.1:8081`, sharing the network namespace of a `port` service (`alpine/socat`) that owns the published port and forwards it. The `port` service owns the namespace so that a restarted server rejoins it; the other way round, a server restart left the published port dead (found in the final review, pinned by the restart step of `scripts/check-compose.sh`). The server keeps its TLS rule; no server change. Observed: without it the server restarted in a loop with that message. |
| D50-12 | API version for clients | Only API version 65.0 is served (G32-28). The quickstart pins `sf` with `--api-version 65.0`. |

## Gaps

| ID | Gap |
| --- | --- |
| G50-01 | The clean-machine quickstart test by someone other than the docs' author (roadmap exit criterion) is pending. |
| G50-02 | No image exists until `0.1.0` is released, and the GHCR package is private until the one-time step in `RELEASING.md`. Until then the quickstart uses the source build. |
| G50-03 | No rolling `main` image (maintainer, 2026-12-15: later). |

## Test map

| What | Where |
| --- | --- |
| `user create` keeps an existing user; refuses another tenant's; refuses a bad `SALESCOMPEL_IF_EXISTS`; names the 12-character rule | `cmd/salescompel/admin_user_test.go`: `TestUserCreateKeepExisting`, `TestUserCreateKeepOtherTenant`, `TestUserCreateIfExistsInvalid`, `TestUserCreateShortPassword` |
| The Compose stack starts from a source build, signs in as `sf` does, reads the API, starts again with another admin password, which the first one survives, and still answers after `restart server` | `scripts/check-compose.sh`, run by `.github/workflows/compose.yml` and by the full suite (`full.yml`) |
| Every relative link in the new and changed pages resolves | checked by hand with a link script during Tasks 5-9 |

## Clean-machine checklist

The roadmap's exit criterion needs someone other than the docs' author to
follow the [quickstart](../quickstart.md) on a clean machine. The tester
copies this list into a new issue and fills it in.

```markdown
**Clean-machine quickstart test**

- Operating system and version:
- Docker version (`docker version`) and Compose version (`docker compose version`):
- Image: released (`SALESCOMPEL_VERSION=...`) / built from source (commit: ...)

For each step, write ok, or what happened:

1. Get the files:
2. Configure `.env`:
3. Start, and `docker compose ps -a` shows migrate and setup exited 0:
4. Sign in and create an Account:
5. Connect `sf` and run the query:
6. Stop, start again, sign in with the same password:
7. Reset with `docker compose down -v`:

Anything you had to guess, look up elsewhere or work around:
```

A step the tester had to guess fails the test: fix the quickstart and run
that step again. Run the test on the source build before `0.1.0`, and again
on the published image once the GHCR package is public.
