# Remove everything the probe created (from the state file), then print the
# org state: record counts, validation rules and live custom fields on the
# three probe objects. Run after every script, or after a script stops early.
import json
import subprocess

import common as c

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
