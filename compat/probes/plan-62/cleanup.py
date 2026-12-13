# Remove everything the probe created (from the state file), then print the
# org state: record counts, validation rules and live custom fields on the
# three probe objects. Run after every script, or after a script stops early.
import csv
import io
import json
import subprocess
import time

import common as c

JOBS = "/services/data/%s/jobs/ingest/" % c.API

# Bulk jobs first: a job may have inserted rows the probe never tracked (if
# it stopped before downloading results). A job stays in the state file, and
# is not deleted, until its successful results were downloaded and every row
# listed there was deleted. Any failure stops here with a non-zero exit and
# leaves the job tracked, so a rerun can finish.
FINAL = ("JobComplete", "Failed", "Aborted")


def fail(jid, why):
    raise SystemExit("job %s: %s; job kept in the state file, rerun cleanup" % (jid, why))


def reconcile(jid):
    st, info = c.rest("GET", JOBS + jid)
    if st == 404:
        if jid in c.load_state()["reconciled"]:
            return  # rows already deleted; only the job delete was left
        raise SystemExit("job %s: not found, and its results were never reconciled; check the "
                         "org by hand for rows it inserted, then remove it from the state file" % jid)
    if st != 200 or not isinstance(info, dict):
        fail(jid, "status read returned %s" % st)
    if info.get("state") not in FINAL:
        st, _ = c.rest("PATCH", JOBS + jid, {"state": "Aborted"})
        if st != 200:
            fail(jid, "abort returned %s" % st)
        for _ in range(60):
            time.sleep(5)
            st, info = c.rest("GET", JOBS + jid)
            if st != 200 or not isinstance(info, dict):
                fail(jid, "status poll returned %s" % st)
            if info.get("state") in FINAL:
                break
        else:
            fail(jid, "not finished after abort")
    if jid not in c.load_state()["reconciled"]:
        st, ok_csv = c.rest("GET", JOBS + jid + "/successfulResults")
        if st != 200 or not isinstance(ok_csv, str):
            fail(jid, "successfulResults download returned %s" % st)
        obj = info.get("object") or "Contact"
        rows = list(csv.DictReader(io.StringIO(ok_csv)))
        if any(not (r.get("sf__Id") or "").strip() for r in rows):
            fail(jid, "a successful-results row has no sf__Id")
        for r in rows:
            c.track("records", [obj, r["sf__Id"]])
            c.delete(obj, r["sf__Id"])  # raises on failure
        c.track("reconciled", jid)
    st, _ = c.rest("DELETE", JOBS + jid)
    if st not in (204, 404):
        fail(jid, "rows removed, but the job delete returned %s" % st)


for jid in list(c.load_state()["jobs"]):
    try:
        reconcile(jid)
    except SystemExit:
        raise
    except Exception as e:  # noqa: BLE001 - report and keep the job tracked
        raise SystemExit("job %s: %s; job kept in the state file, rerun cleanup" % (jid, e))
    c.untrack("jobs", jid)
    c.untrack("reconciled", jid)

s = c.load_state()
for obj, rid in list(s["records"]):
    c.delete(obj, rid)
rules = list(c.load_state()["rules"])
if rules:
    c.destroy([("ValidationRule", n) for n in rules])
fields = list(c.load_state()["fields"])
if fields:
    c.destroy([("CustomField", n) for n in fields])


def query(q, tooling=False):
    cmd = ["sf", "data", "query", "-q", q, "-o", c.ALIAS, "--json"] + (["-t"] if tooling else [])
    return json.loads(subprocess.run(cmd, capture_output=True, text=True, check=True).stdout)["result"]


report = {
    "state": c.load_state(),
    "counts": {o: query("SELECT COUNT() FROM " + o)["totalSize"]
               for o in ("Contact", "Opportunity", "Account")},
    "validationRules": [r["ValidationName"] for r in query(
        "SELECT ValidationName FROM ValidationRule", tooling=True)["records"]],
    "liveCustomFields": [r["TableEnumOrId"] + "." + r["DeveloperName"] for r in query(
        "SELECT DeveloperName, TableEnumOrId FROM CustomField WHERE TableEnumOrId IN "
        "('Contact','Account','Opportunity')", tooling=True)["records"]
        if not r["DeveloperName"].endswith("_del")],
}
print(json.dumps(report, indent=2))
