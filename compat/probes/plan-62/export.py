# Export the private captures to internal/validation/testdata/observed.json.
#
#   P62_CAPTURES=<private dir> python3 export.py ../../../internal/validation/testdata/observed.json
#
# The output depends only on the files in $P62_CAPTURES/raw, so running it
# twice gives the same bytes. Scrubbing:
#   - record, job, org and user IDs become stable placeholders per key
#     prefix, numbered in order of first appearance (003000000000001AAA);
#   - session IDs, instance hosts, usernames and the help link's
#     instance/release become fixed tokens;
#   - Bulk result CSVs end in exactly one newline (the CLI adds one when it
#     prints a body).
import json
import os
import re
import sys

SOURCE = {
    "org": "reference org, Base Edition trial (standard objects only)",
    "apiVersion": "v65.0",
    "client": "Salesforce CLI 2.160.6 (sf api request rest, sf project deploy start, sf project retrieve start)",
    "probe": "compat/probes/plan-62",
    "record": "docs/compat/plan-62-validation-rules.md",
    "fields": {
        "status": "rest: the HTTP status. bulk: null; the result downloads' HTTP statuses are in body.resultStatus when captured. deploy and retrieve: null.",
        "outcome": "deploy and retrieve only: the Metadata API outcome, Succeeded or Failed.",
    },
}

# Case ids renamed after capture (raw file id -> exported id).
RENAMES = {"bulk-insert-one-failing": "bulk-insert-two-failing"}
NO_RESULT_STATUS = ("the HTTP statuses of the result downloads were not saved in "
                    "this capture; both downloads returned CSV bodies")

ID_RE = re.compile(r"\b(00D|005|001|003|006|750|03d|0Af)([A-Za-z0-9]{12})([A-Za-z0-9]{3})?\b")
SESSION_RE = re.compile(r"\b00D[A-Za-z0-9]{12,15}![A-Za-z0-9._]+")
HOST_RE = re.compile(r"\b[a-z0-9-]+(\.(my|lightning|develop))?\.(my\.)?salesforce\.com\b")
EMAIL_RE = re.compile(r"\b[A-Za-z0-9._%+-]+@(?!example\.(com|invalid)\b)[A-Za-z0-9.-]+\.[a-z]{2,}\b")
HELP_RE = re.compile(r"(release|instance)=[A-Za-z0-9.]+")


class Scrubber:
    def __init__(self):
        self.ids = {}
        self.counts = {}

    def _id(self, m):
        key = m.group(1) + m.group(2)  # 15-char form; 18-char IDs share it
        if key not in self.ids:
            n = self.counts.get(m.group(1), 0) + 1
            self.counts[m.group(1)] = n
            self.ids[key] = "%s%012dAAA" % (m.group(1), n)
        return self.ids[key]

    def text(self, s):
        s = SESSION_RE.sub("SESSION_ID", s)
        s = ID_RE.sub(self._id, s)
        s = HOST_RE.sub(lambda m: m.group(0) if m.group(0) == "help.salesforce.com"
                        else "instance.example.my.salesforce.com", s)
        s = EMAIL_RE.sub("user@example.invalid", s)
        s = HELP_RE.sub(lambda m: m.group(1) + "=" + m.group(1).upper(), s)
        return s

    def value(self, v):
        if isinstance(v, str):
            return self.text(v)
        if isinstance(v, list):
            return [self.value(x) for x in v]
        if isinstance(v, dict):
            return {self.text(k): self.value(x) for k, x in v.items()}
        return v


def main():
    raw = os.path.join(os.environ["P62_CAPTURES"], "raw")
    out = sys.argv[1]
    cases = []
    for name in sorted(os.listdir(raw)):
        if name.endswith(".json"):
            with open(os.path.join(raw, name)) as f:
                cases.append(json.load(f))
    sc = Scrubber()
    result = []
    for c in cases:
        c["id"] = RENAMES.get(c["id"], c["id"])
    cases.sort(key=lambda c: c["id"])
    for c in cases:
        kind = c.get("kind")
        if kind in ("deploy", "retrieve", "bulk"):
            c["status"] = None
        if kind == "deploy":
            c["outcome"] = c["body"].get("status")
        elif kind == "retrieve" and "outcome" not in c:
            # s7 ran the retrieve with check=True, so a capture exists only
            # if the command succeeded.
            c["outcome"] = "Succeeded"
        if kind == "bulk" and "resultStatus" not in c["body"]:
            c["note"] = c.get("note", "") + "; " + NO_RESULT_STATUS
        if kind == "bulk":
            for k in ("failedResults", "successfulResults"):
                if isinstance(c["body"].get(k), str):
                    c["body"][k] = c["body"][k].rstrip("\n") + "\n"
        e = {k: c[k] for k in ("id", "kind", "object", "rules", "request", "status")}
        if "outcome" in c:
            e["outcome"] = c["outcome"]
        e["body"] = c["body"]
        e["captured"] = c["captured"]
        for k in ("setup", "note"):
            if k in c:
                e[k] = c[k]
        result.append(sc.value(e))
    doc = {"source": SOURCE, "cases": result}
    text = json.dumps(doc, indent=2, ensure_ascii=False) + "\n"
    os.makedirs(os.path.dirname(os.path.abspath(out)), exist_ok=True)
    with open(out, "w") as f:
        f.write(text)
    print("wrote %d cases to %s" % (len(result), out))


if __name__ == "__main__":
    main()
