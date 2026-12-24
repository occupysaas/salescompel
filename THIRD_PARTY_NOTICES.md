# Third-party notices

SalesCompel code and documentation are Apache-2.0 licensed unless a file states otherwise.

The unmodified `compat/fixtures/openapi/salesforce/einstein-bot-v5.yaml` comes from Salesforce's `forcedotcom/einstein-bot-openapi-codegen-maven-plugin` repository. Copyright (c) 2022, Salesforce.com, Inc. All rights reserved. Its BSD 3-Clause license is retained alongside the fixture as `LICENSE.txt`; `provenance.json` pins the source commit, URL and SHA-256. This inclusion does not imply Salesforce endorsement.

No Salesforce product implementation or branding assets are included.

## Go modules in the `salescompel` binary

| Module | Version | Licence |
| --- | --- | --- |
| `github.com/jackc/pgx/v5` | v5.11.0 | MIT, copyright Jack Christensen |
| `github.com/jackc/puddle/v2` | v2.2.2 | MIT, copyright Jack Christensen |
| `github.com/jackc/pgpassfile` | v1.0.0 | MIT, copyright Jack Christensen |
| `github.com/jackc/pgservicefile` | v0.0.0-20240606120523-5a60cdf6a761 | MIT, copyright Jack Christensen |
| `golang.org/x/crypto` | v0.61.0 | BSD 3-Clause, copyright The Go Authors |
| `golang.org/x/sync` | v0.25.0 | BSD 3-Clause, copyright The Go Authors |
| `golang.org/x/sys` | v0.51.0 | BSD 3-Clause, copyright The Go Authors |
| `golang.org/x/text` | v0.45.0 | BSD 3-Clause, copyright The Go Authors |

## Packages in the web app

The web app is built from these packages and the packages they depend on, whose
versions are in `web/package-lock.json`:

| Package | Version | Licence |
| --- | --- | --- |
| `vue` | 3.5.44 | MIT |
| `vue-router` | 4.6.4 | MIT |
| `vue-i18n` | 11.1.12 | MIT |
| `pinia` | 3.0.4 | MIT |

The app also ships the Glacial Indifference fonts, copyright 2019 Alfredo Marco
Pradil, under the SIL Open Font License 1.1
(`web/src/assets/fonts/OFL.txt`).

## Build and test tooling

The other npm packages and the Python packages are build and test tooling. Their
versions are in their lockfiles and their licence texts are in the installed
packages.

No upstream source is copied or modified in this repository, apart from the
fixture above and the fonts. The archives hold the licence texts of everything
they ship in `licenses/`, and the image in `/usr/share/doc/salescompel/licenses/`.
The build collects them with `scripts/go-licenses.sh` and
`web/scripts/licenses.mjs`.
