# Migrating from Salesforce

Moving an org to SalesCompel takes six steps: get your org into a bundle,
check it with a dry run, fix what blocks it, load it, check the result, and
switch your users over. Each step has its own page with every flag; this
guide puts them in order.

Before you start, read [Compatibility](compatibility.md). Apex, Flow and
other automation, custom UI and formula field values don't come across in
the first release. The dry run tells you which of them your org uses.

You need a running SalesCompel (see [Deployment](deployment.md)), a tenant
with an administrator, and the operator connection in
`MIGRATION_DATABASE_URL` on the machine where you run these commands.

## 1. Get your org out

Choose one:

- **Connected extraction.** `salescompel extract` signs in to an org you
  authorize and writes a bundle with its data, metadata and files:

  ```sh
  export SALESCOMPEL_SOURCE_TOKEN=...   # an access token for the org
  salescompel extract --instance-url https://example.my.salesforce.com --out ./acme-bundle
  ```

  See [Extract from an org](migration/extract.md) for signing in, limits and
  what the bundle holds.
- **Your own export.** Use the Data Export ZIPs from Salesforce Setup, or
  CSV files, plus a metadata retrieve. See the
  [bundle format](migration/bundle-format.md) if you build one yourself.

## 2. Run the dry run

The dry run reads everything you'd load and changes nothing:

```sh
salescompel import dry-run --tenant acme --out ./dry-run-report ./acme-bundle
```

Its report lists every item that won't carry over, as a blocker, a warning
or for information, with a reason code. See [Import dry run](migration/dry-run.md)
for the report and [the reason codes](migration/dry-run-codes.md) for what
each one means and how to remove it.

## 3. Fix the blockers

Each blocker's reason code says what to do: change the source, remove the
item from the input, or accept the loss. Run the dry run again until the
blockers left are ones you accept. Typical ones:

- `apex-not-run`, `flow-*` and `automation-*`: decide how you'll do that
  work without automation for now.
- `formula-not-live`: the formula's values won't be calculated.
- `security-not-enforced`: set up SalesCompel's own roles and sharing
  after the load.

## 4. Load

```sh
salescompel import load --tenant acme --as admin@acme.example \
  --users users.csv --out ./load-report ./acme-bundle
```

The load keeps record IDs where it can, maps owners through the users file,
and keeps audit values. Run it again to resume after a failure: rows
already loaded are skipped. See [Loading data](migration/load.md) for the
flags, the users mapping file and the report.

## 5. Reconcile

Compare what was loaded with what you exported:

```sh
salescompel import reconcile --tenant acme --out ./load-check ./acme-bundle
```

The verdict lists every difference and explains the expected ones, such
as a remapped ID. Investigate anything it can't explain. See
[Checking a load or export](migration/reconcile.md).

## 6. Cut over

1. Tell users when the source org becomes read-only, and stop writes there.
2. Export or extract again, then run steps 2 to 5 on that final copy. A
   load skips rows it already has but doesn't update them, so start the
   final load in a fresh tenant if records changed after your rehearsal.
3. Create or invite your users, and give each a password with
   `salescompel user set-password`.
4. Point API clients and integrations at SalesCompel: its URL as the
   instance URL, and API version 65.0.
5. Keep the source org until you've checked the first days of work in
   SalesCompel.

## What doesn't come across

The dry run's report is the list for your org. In general:

- automation, Apex and custom UI are stored, not run;
- formula values, and fields SalesCompel keeps without a column;
- sharing rules and roles (stored, not enforced); territories of Enterprise
  Territory Management are loaded, and enforced once you activate the model
  in Setup → Territories;
- reports, dashboards, list views and layouts (stored, rebuilt by hand);
- the recycle bin, history beyond `OpportunityHistory`, and feeds.

See [Compatibility](compatibility.md) for the full list.

## Moving between SalesCompel servers

To move a tenant from one SalesCompel to another, export it and load the
bundle: see [Exporting a SalesCompel tenant](migration/export.md).
