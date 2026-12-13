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


def reconcile(jid):
    st, info = c.rest("GET", JOBS + jid)
    if st == 404:
        return  # already gone
    if st != 200 or not isinstance(info, dict):
        raise SystemExit("job %s: status read failed (%s); job kept, rerun cleanup" % (jid, st))
    if info.get("state") not in FINAL:
        c.rest("PATCH", JOBS + jid, {"state": "Aborted"})
        for _ in range(60):
            time.sleep(5)
            st, info = c.rest("GET", JOBS + jid)
            if st == 200 and info.get("state") in FINAL:
                break
        else:
            raise SystemExit("job %s: not finished; job kept, rerun cleanup" % jid)
    st, ok_csv = c.rest("GET", JOBS + jid + "/successfulResults")
    if st != 200 or not isinstance(ok_csv, str):
        raise SystemExit("job %s: successfulResults download failed (%s); job kept, rerun cleanup"
                         % (jid, st))
    obj = info.get("object") or "Contact"
    for r in csv.DictReader(io.StringIO(ok_csv)):
        if r.get("sf__Id"):
            c.track("records", [obj, r["sf__Id"]])
            c.delete(obj, r["sf__Id"])  # raises on failure; the job stays tracked
    st, _ = c.rest("DELETE", JOBS + jid)
    if st not in (204, 404):
        raise SystemExit("job %s: delete failed (%s); rows removed, job kept, rerun cleanup"
                         % (jid, st))


for jid in list(c.load_state()["jobs"]):
    try:
        reconcile(jid)
    except SystemExit:
        raise
    except Exception as e:  # noqa: BLE001 - report and keep the job tracked
        raise SystemExit("job %s: %s; job kept, rerun cleanup" % (jid, e))
    c.untrack("jobs", jid)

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
