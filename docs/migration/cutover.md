# Rehearsing a cutover

`salescompel cutover rehearse` runs a whole cutover into a new staging tenant:
full extract, dry run, load, delta extract, delta load and reconcile. It times
each step and writes one report with the blockers, the differences, the
projected freeze window, the commands for the real run and a checklist.

It never writes to Salesforce, and no copied flow or email runs.

## Run it

You need the same access as for [loading](load.md): `MIGRATION_DATABASE_URL`
and a source. Use the server and the machine you will use for the real
cutover, so the times mean something.

From an org, with a Salesforce CLI alias:

```sh
salescompel cutover rehearse --tenant acme-rehearsal --sf-org prod --out ./rehearsal
```

Or with `--instance-url <url>` and a token in `SALESCOMPEL_SOURCE_TOKEN`. The
session has to last until the delta extract. If it ends sooner, the rehearsal
stops there and the report says so.

From bundles you already have, a full one and optionally a delta made from it
with `extract --since ./full`:

```sh
salescompel cutover rehearse --tenant acme-rehearsal --out ./rehearsal ./full ./delta
```

| Flag | Meaning |
| --- | --- |
| `--tenant` | Required. A new tenant: up to 50 letters, digits, hyphens and underscores. An existing one is refused. |
| `--accept-blockers` | Go on although the dry run found blockers, as for `import load`. |
| `--out` | The folder for the bundles and reports. Default `./cutover-rehearsal`. |
| `--force` | Replace an earlier rehearsal's bundles and reports there. |
| `--api-version` | The source's API version. Default 65.0. |

The output folder holds the bundles, with your real records in them. Keep it
as safe as the org itself.

| Exit code | Meaning |
| --- | --- |
| 0 | No step failed, lost rows or found differences. |
| 4 | It ran to the end, but rows were lost or reconcile found unexplained differences. |
| 2 | Blockers stopped it. |
| 3 | The input is invalid. |
| 1 | It could not run, or a step failed. |

## Read the report

`rehearsal.md` is for people and `rehearsal.json` for scripts. Both hold
counts, names and times, never record values. If a step fails, the command
prints the full error, and the report only its kind. Each step's own report is in a
folder beside them. The report is rewritten after every step, so a stopped
rehearsal leaves one too.

**The freeze window** is the time of the delta extract, the delta load and
reconcile. It was measured on that run and is not a promise. Two things make
the real one longer:

- A delta taken right after the full copy holds almost nothing. The report
  warns when it covers less than a day. For a better estimate, extract in
  full, wait as many days as you will before the real cutover, extract a delta
  with `--since`, and rehearse with both bundles.
- With given bundles, the delta extract isn't timed, and the report says that
  the sum is incomplete.

## Look around

The staging tenant's administrator has a random password that nobody knows.
To sign in, create a user there with
[`salescompel user create`](../deployment.md#the-first-administrator).

Flows run when someone saves a record there by hand, but scheduled flows and
timed actions don't, and no email leaves the tenant, whatever its email
access setting says.

## Clean up

```sh
salescompel cutover cleanup --tenant acme-rehearsal --confirm acme-rehearsal
```

This deletes the tenant with its users, records, files, custom fields and
custom objects, and can't be undone. It deletes only tenants that a rehearsal
made. It refuses while a load is running there. The folder on disk stays.

Other tenants keep working meanwhile. If cleanup stops halfway, for example
because the server is too busy, run it again to finish.

Don't rehearse a large org again and again on the same database. Custom fields
become columns of shared tables, and PostgreSQL counts dropped columns towards
its limit of 1,600 a table
([G85-06](../compat/plan-85-cutover-rehearsal.md#gaps)). For many rehearsals,
use a separate database.

**Clean up before the real load.** Usernames are unique across a server, so
while the staging tenant exists its users hold the real usernames. Clean up
before another rehearsal with the same tenant name, too.

Never use a rehearsal's tenant as the real one: its flows and email stay off,
and the next cleanup deletes it. `import load` warns about this.

## The checklist

The report ends with this list. It ticks what the rehearsal showed and fills
in the commands.

1. **Before the weekend.** No blockers, a full load without losses, the
   staging tenant deleted, the full copy loaded into the real tenant.
2. **Freeze.** Users know the times, integrations that write to Salesforce are
   stopped, and nobody can change records there.
3. **Final delta.** Extract it, load it and reconcile. Decide about
   [kept conflicts](load.md#review-changes-and-conflicts) before going on.
4. **Users.** Review and activate the created users, make sure they can sign
   in, and set email access.
5. **Clients.** Point integrations at the new URL with new credentials, and
   check one read and one write each.
6. **Rollback point.** Back up the database before the full load and before
   the delta. Name who decides, and by when, whether to go back. Keep
   Salesforce unchanged until then.
