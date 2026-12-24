# SalesCompel

SalesCompel is an open-source sales CRM that speaks the Salesforce APIs, so
standard Salesforce clients and tools work with it. You host it yourself: it
needs one server and PostgreSQL.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/pics/dashboard-dark.png">
  <img src="docs/pics/dashboard-light.png" alt="A SalesCompel dashboard: the pipeline's total, and bar charts by stage and by opportunity">
</picture>

SalesCompel is an early `0.x` preview for new teams and simple Salesforce
orgs. Some things don't work yet, Apex and Lightning components among them, so
read [Compatibility](docs/compatibility.md) before you move an org.

## What you get

- **A sales app in the browser:** leads, accounts, contacts, opportunities,
  quotes, campaigns, email, forecasts, reports and dashboards, in five
  languages and light and dark themes.
- **Salesforce-compatible APIs:** OAuth, REST, SOQL, Bulk API 2.0 and parts of
  SOAP and the Metadata API, at version 65.0. The Salesforce CLI, JSforce and
  simple-salesforce connect to it.
- **Your own setup:** custom objects and fields, formulas, validation rules,
  permissions and sharing, flows and approvals, where SalesCompel supports what
  they use.
- **A way to move:** check a Salesforce org first with a dry run that names
  what won't carry over, then load it and rehearse the switch.

## Try it

You need Docker with Compose. It takes about ten minutes:

```sh
git clone https://github.com/occupysaas/salescompel.git
cd salescompel
cp .env.example .env    # then fill in every password
docker compose up -d
```

Open <http://localhost:8080> and sign in with the username and password from
`.env`. The [quickstart](docs/quickstart.md) explains each step and connects
the Salesforce CLI.

## Learn more

- [Deployment](docs/deployment.md): run it for your team.
- [Compatibility](docs/compatibility.md): what doesn't work yet, then what
  does.
- [Migrating from Salesforce](docs/migrating-from-salesforce.md): move an org.
- [Sign-in providers](docs/sign-in-providers.md): sign in with zeroauthy or
  another OpenID Connect provider.
- [Stability](docs/stability.md): what may change between releases.
- [Changelog](CHANGELOG.md): what's new.

## Contribute

Start with [Contributing](CONTRIBUTING.md) and the
[clean-room policy](CLEAN_ROOM.md). See
[what's being worked on](docs/paths/README.md), the
[roadmap](docs/plans/2026-12-12-parity-roadmap-and-estimates.md) and
[what each Go package contains](docs/packages.md). You can also
[vote for what comes next](https://github.com/occupysaas/salescompel/issues?q=is%3Aissue%20state%3Aopen%20label%3Aroadmap-vote).

To report a security problem, follow the [security policy](SECURITY.md).

## License

[Apache License 2.0](LICENSE). SalesCompel isn't affiliated with or endorsed
by Salesforce.
