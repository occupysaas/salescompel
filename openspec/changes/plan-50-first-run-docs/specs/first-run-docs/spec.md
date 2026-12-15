# Spec: first-run-docs

## ADDED Requirements

### Requirement: One-command local start

`docker compose up` with a filled-in `.env` SHALL start PostgreSQL, apply the migrations, create the first tenant and administrator, and start the server and the metadata worker, so that the administrator can sign in at `http://localhost:${SALESCOMPEL_PORT}`.

#### Scenario: first start

- **WHEN** a reader fills in `.env` and runs `docker compose up -d`
- **THEN** they can sign in as the administrator from `.env` and create a record.

### Requirement: Repeatable start

A second `docker compose up` SHALL succeed and SHALL leave the administrator's password and profile unchanged.

#### Scenario: second start

- **WHEN** the stack is started again with a different `SALESCOMPEL_ADMIN_PASSWORD`
- **THEN** every one-shot service exits 0 and the first password still signs in.

### Requirement: Local only and no default secrets

The Compose server SHALL publish its port on `127.0.0.1` only, and Compose SHALL refuse to start while a required password is empty.

#### Scenario: empty password

- **WHEN** `.env` leaves `SALESCOMPEL_ADMIN_PASSWORD` empty
- **THEN** `docker compose config` fails and names the variable.

### Requirement: Source build

`compose.build.yaml` SHALL build the image from the checkout and tag it `salescompel:local`.

#### Scenario: before a release exists

- **WHEN** a reader runs `docker compose -f compose.yaml -f compose.build.yaml up --build`
- **THEN** the stack runs from the local build without pulling a SalesCompel image.

### Requirement: First-run pages

The repository SHALL carry a quickstart, a deployment guide, a compatibility page that lists gaps before features, a guide to migrating from Salesforce, and a stability promise, linked from the README's opening.

#### Scenario: a new reader

- **WHEN** a reader opens the README
- **THEN** its opening links all five pages.

### Requirement: Stability promise

Under `0.x`, the Salesforce-compatible APIs, the CLI's commands, flags and exit codes, environment variables and configuration, and the database upgrade path SHALL change only in a new minor version, with a changelog entry and an upgrade path. The web UI, `internal/` packages and `candidate/*` endpoints SHALL be named as not covered.

#### Scenario: renaming a CLI flag

- **WHEN** a change renames a CLI flag
- **THEN** it ships in a new minor version with an "Upgrading" entry in the changelog.
