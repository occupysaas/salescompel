# Security policy

SalesCompel stores a team's customer and sales data, so we take
vulnerability reports seriously and are grateful for them.

## Supported versions

SalesCompel has not published a release yet. Security fixes land on `main`.
Once the `0.x` early preview is released, fixes will be released for the
latest preview release; older prereleases will not be patched separately.

| Version | Supported |
|---|---|
| `main` (until the first release) | Yes |
| Latest `0.x` preview release, once published | Yes |
| Earlier prereleases and old commits | No |

## Reporting a vulnerability

**Please do not open a public issue, discussion or pull request for a
security problem.**

Report it privately through GitHub's private vulnerability reporting:
open <https://github.com/occupysaas/salescompel/security/advisories/new>
(the **Security** tab of the repository, then **Report a vulnerability**).

If you cannot use GitHub, email **security@occupysaas.com** instead.

Please include:

- the SalesCompel commit and relevant configuration (with secrets removed);
- the steps to reproduce, and what an attacker gains;
- whether you believe it is being exploited.

Never include real customer data, live access tokens or database
credentials.

If you would like to send a fix, attach it to the private advisory (GitHub
offers a temporary private fork there) rather than opening a public pull
request.

## What to expect

- We aim to acknowledge your report within 3 working days.
- We aim to send an initial assessment (confirmed or not, and a severity) within
  10 working days.
- We aim to fix critical and high-severity issues within 30 days of
  confirmation, and keep you informed until then.
- We publish a GitHub security advisory with the fix and credit you, unless
  you prefer otherwise. Please keep the issue confidential until the advisory
  is published.

This is a volunteer-maintained project before its first release, so these
are targets, not contractual guarantees.

## Scope

In scope:

- the SalesCompel server (`cmd/salescompel`, `internal/...`): the REST,
  SOQL, SOSL, Composite and candidate APIs, OAuth login and token issuance,
  tenant isolation, sharing, object and field permissions, and row-level
  security in the database;
- the web app (`web/`);
- database migrations and the roles they create.

Out of scope:

- vulnerabilities in third-party dependencies that SalesCompel does not
  expose (report them upstream; tell us if SalesCompel is affected);
- issues that need a malicious operator or someone who already holds
  database superuser access;
- the compatibility laboratory and test tooling under `compat/` and
  `scripts/`, unless they ship in a release;
- features the README or roadmap lists as not yet supported, or as stored
  but not enforced;
- denial of service by sheer traffic volume. Single requests that cost far more
  to process than to send are in scope.

Behaviour that differs from Salesforce's documentation but is not a security
problem is a normal bug: please open a public issue.
