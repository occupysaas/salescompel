# Go packages

What each Go package in this repository contains, for people finding their way
around the code. `go doc ./internal/<name>` prints a package's exported API.
When you add, rename or remove a package, update this page.

If you are new, start with these four:

1. `cmd/salescompel` starts the server and holds the command-line tools.
2. `internal/platform` receives HTTP requests and runs the background workers.
3. `internal/records` saves, deletes and restores records.
4. `internal/metadata` describes the objects and fields all the others work on.

A record request usually goes from `platform` to `records`, which checks
access with `policy` and runs automation (`validation`, `workflow`,
`assignment`, `duplicates`, `flow/run`) in the order of its save stages. A
query goes from `platform` through `records` to `soql`.

## Commands

| Package | Contents |
|---|---|
| `cmd/salescompel` | The `salescompel` program: `serve`, `migrate`, and the tools for provisioning, metadata, bulk jobs, sharing, import, extract and export |
| `cmd/ci-select` | Chooses the acceptance groups a pull request has to run |
| `cmd/demand-tally` | Ranks roadmap items from shared dry-run reports and votes on issues |
| `cmd/release-check` | Checks the tag and changelog of a release commit |

## HTTP and storage foundation

| Package | Contents |
|---|---|
| `internal/oidc` | Signs people in with an OpenID Connect provider: sends them there and checks the ID token that comes back. Its `oidctest` is a made-up provider for tests |
| `internal/platform` | The HTTP API (REST, Composite, Bulk, SOAP, OAuth, setup and web app routes), the store behind it, and the bulk, metadata, mail, bounce and scheduler workers |
| `internal/migration` | Database migrations, numbered and forward-only. The SQL is in `migrations/` |
| `internal/migration/legacy` | Frozen rules for adopting databases from schema versions 1 to 3 |
| `internal/contract` | The API error type and the helpers that build errors |
| `internal/credkeys` | The operator's credential keys, and sealing credential secrets with them |
| `internal/callout` | Sends HTTP requests to outside endpoints through a Named Credential: which addresses it may reach, its limits, and the request it builds |
| `internal/recordid` | Creates and checks 15- and 18-character record IDs |
| `internal/jsonstrict` | Decodes JSON requests by exact field name |
| `internal/ratelimit` | Token buckets for short-term throttling |
| `internal/buildinfo` | The version of the running program |
| `api` | The OpenAPI document, embedded in the program |
| `locales` | The translated messages, embedded for the server and the browser |

## Objects, fields and access

| Package | Contents |
|---|---|
| `internal/metadata` | The catalog of objects, fields, relationships and picklists, the standard objects it starts with, and the table changes for custom ones |
| `internal/fieldtype` | How values of each field type are parsed, rounded, validated and written out |
| `internal/policy` | Who may do what: profiles, permission sets, object and field access, and organization-wide sharing defaults |
| `internal/credentials` | Named and External Credentials: their metadata, tables, secrets, principal access, conversion and key rotation |
| `internal/policy/policytest` | Builds permissions for tests that have no database |
| `internal/layout` | Page layouts: where fields, sections and related lists appear |
| `internal/uiapi` | The User Interface API without a database: parameters, field-path checks, the record query tree, and the record, object info, picklist, layout and record-ui shapes; list, related-list and lookup parameters, paging and limits, their query trees, and the list, List Info, related-list and lookup shapes |

## Records and queries

| Package | Contents |
|---|---|
| `internal/records` | Create, update, upsert, delete and undelete, with the save stages, roll-up calculation, record sharing, the recycle bin and the special rules of standard objects such as leads, quotes and campaigns |
| `internal/rollup` | Decides whether a roll-up summary definition can be calculated, and runs its recalculation jobs |
| `internal/soql` | Parses SOQL and SOSL, applies access rules and compiles them to SQL |
| `internal/graphql` | A small read-only GraphQL engine without a database: parser, typed schema, executor and introspection |
| `internal/search` | Fills and queries the full-text search index |
| `internal/searchindex` | The lowest layer of the search index, separate so that `metadata` can use it too |
| `internal/recentviews` | Each user's recently viewed records, and a list of one user's recent ids, newest first |
| `internal/files` | Stores attachment and file contents in PostgreSQL, once per distinct content |
| `internal/bulk` | Bulk API 2.0 jobs: uploads, processing, results and usage limits |
| `internal/bulk/bulkstore` | Stores bulk uploads and query result pages |

## Lists and reports

| Package | Contents |
|---|---|
| `internal/listviews` | Saved list views and their filters, found by id or by API name |
| `internal/listviewseed` | Creates the built-in list views, separate so that `metadata` can use it |
| `internal/reports` | Saved report definitions and running them |
| `internal/dashboards` | Saved dashboards, run as the person viewing them |

## Automation

| Package | Contents |
|---|---|
| `internal/formula` | Parses, checks and evaluates formulas, by compiling them to SQL |
| `internal/validation` | Validation rules |
| `internal/workflow` | Workflow rules and their actions as stored metadata. `records` runs them |
| `internal/outbound` | Outbound messages: the SOAP notifications, the endpoint's acknowledgment, the WSDL, the queue, its retry schedule and the worker that sends |
| `internal/assignment` | Lead assignment rules, and the filter logic that other rules share |
| `internal/duplicates` | Matching rules and duplicate rules |
| `internal/approval` | Approval process definitions. `records` runs them |
| `internal/flow` | Stores flow versions, checks and compiles them, and activates them |
| `internal/flow/run` | Runs flows, including record-triggered and screen flows |
| `internal/flow/value` | The typed values a running flow works with |
| `internal/flow/interviews` | Saves screen flows between steps |
| `internal/flow/schedule` | The worker for scheduled flows, scheduled paths and time-based workflow |
| `internal/flow/runlog` | Records failed flow runs and queues their error emails |
| `internal/flow/richtext` | Turns the rich text of flow screens into what the browser may show |

## Email

| Package | Contents |
|---|---|
| `internal/mail` | Email messages, attachments and sending over SMTP |
| `internal/mail/gate` | The only way to the mail transport. It checks the organization's email access level for every message |
| `internal/mail/outbox` | The queue of email waiting to be sent, and its worker |
| `internal/mail/bounce` | One-time return addresses, and reading the delivery reports sent to them |
| `internal/mail/pop3` | A small POP3 client for the bounce mailbox |
| `internal/emailtemplate` | Reads email template metadata and fills in merge fields |
| `internal/mail/mailtest` | An SMTP server for tests |
| `internal/mail/pop3/pop3test` | A POP3 server for tests |

## Moving from Salesforce

| Package | Contents |
|---|---|
| `internal/extract` | Reads a Salesforce org and writes a bundle |
| `internal/bundle` | Finds and reads the files of a bundle or backup |
| `internal/cutover` | Runs a cutover rehearsal's steps and reports their times |
| `internal/dryrun` | Reports what an import would do, without writing to the database |
| `internal/load` | Plans and runs the data load, and later delta loads |
| `internal/reconcile` | Compares the loaded data with its source |
| `internal/canonical` | The common form of field values that loading and comparing share |
| `internal/mdapi` | The Metadata API's formats: zip archives, `package.xml` and SOAP messages |
| `internal/metadeploy` | Deploys, retrieves and lists metadata, with a handler for each supported type |

## Project tooling and experiments

The server uses none of these.

| Package | Contents |
|---|---|
| `internal/ciselect` | The rules behind `cmd/ci-select`, and the list of quarantined tests |
| `internal/demand` | The ranking behind `cmd/demand-tally` |
| `internal/release` | The checks behind `cmd/release-check` |
| `compat/candidatecheck` | Checks the connection to a server under test and its version |
| `compat/schemafixture` | Prepares the schema for acceptance tests |
| `internal/compat/apex` | An isolated experiment in running Apex. SalesCompel does not run Apex |
| `internal/compat/externalid` | An offline experiment in comparing external IDs |
