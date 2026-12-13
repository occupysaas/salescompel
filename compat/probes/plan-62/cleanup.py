# Remove everything the probe created (from the state file), then print the
# org state: record counts, validation rules and live custom fields on the
# three probe objects. Run after every script, or after a script stops early.
import csv
import io
import json
import subprocess

import common as c

JOBS = "/services/data/%s/jobs/ingest/" % c.API

# Bulk jobs first: a job may have inserted rows the probe never tracked (if
# it stopped before downloading results). Delete those rows, then the job.
for jid in list(c.load_state()["jobs"]):
    st, info = c.rest("GET", JOBS + jid)
    if st == 404:
        c.untrack("jobs", jid)
        continue
    if info.get("state") in ("Open", "UploadComplete", "InProgress"):
        c.rest("PATCH", JOBS + jid, {"state": "Aborted"})
    st, ok_csv = c.rest("GET", JOBS + jid + "/successfulResults")
    if st == 200 and isinstance(ok_csv, str):
        for r in csv.DictReader(io.StringIO(ok_csv)):
            c.track("records", [info.get("object", "Contact"), r["sf__Id"]])
    st, _ = c.rest("DELETE", JOBS + jid)
    if st not in (204, 404):
        raise SystemExit("could not delete job %s: %s" % (jid, st))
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
