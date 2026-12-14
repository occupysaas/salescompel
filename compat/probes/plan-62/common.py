# Shared helpers for the Plan 62 validation-rule probe.
#
# Everything raw (responses, record IDs, the state file) goes under the
# directory named by P62_CAPTURES, which must be outside the repository.
# Nothing here reads Salesforce CLI source; it runs `sf` as a client and
# calls the public REST, Bulk 2.0 and Metadata APIs.
import datetime
import json
import os
import shutil
import subprocess
import time
import re

ALIAS = os.environ.get("P62_ALIAS", "salescompel-reference-admin-fresh")
API = "v65.0"
NS = "http://soap.sforce.com/2006/04/metadata"

CAPTURES = os.environ.get("P62_CAPTURES")
if not CAPTURES:
    raise SystemExit("set P62_CAPTURES to a private directory outside the repository")
RAW = os.path.join(CAPTURES, "raw")
WORK = os.path.join(CAPTURES, "work")
STATE = os.path.join(CAPTURES, "state.json")
os.makedirs(RAW, exist_ok=True)
os.makedirs(WORK, exist_ok=True)

# ---------- state (what the probe created, so cleanup can remove it) ----------

def load_state():
    if os.path.exists(STATE):
        with open(STATE) as f:
            s = json.load(f)
    else:
        s = {}
    for k in ("records", "rules", "fields", "jobs", "reconciled"):
        s.setdefault(k, [])
    return s


def save_state(s):
    with open(STATE, "w") as f:
        json.dump(s, f, indent=2)


def track(kind, value):
    s = load_state()
    if value not in s[kind]:
        s[kind].append(value)
    save_state(s)


def untrack(kind, value):
    s = load_state()
    if value in s[kind]:
        s[kind].remove(value)
    save_state(s)


# ---------- REST ----------

def rest(method, path, body=None, content_type="application/json", raw_body=None):
    """One request through `sf api request rest -i`, as an unmodified client.

    Returns (status, parsed body). The CLI handles authentication, so no
    token passes through this script."""
    data = None
    if raw_body is not None:
        data = raw_body
    elif body is not None:
        data = json.dumps(body)
    cmd = ["sf", "api", "request", "rest", path, "-X", method, "-i", "-o", ALIAS,
           "-H", "Accept: application/json"]
    if method == "DELETE":
        # This CLI version refuses -X DELETE without a body entry; a request
        # file with an empty raw body works.
        fn = os.path.join(WORK, "request.json")
        with open(fn, "w") as f:
            json.dump({"url": path, "method": "DELETE", "header": [],
                       "body": {"mode": "raw", "raw": ""}}, f)
        cmd = ["sf", "api", "request", "rest", "-f", fn, "-i", "-o", ALIAS]
    elif data is not None:
        fn = os.path.join(WORK, "body.tmp")
        with open(fn, "w") as f:
            f.write(data)
        cmd += ["-H", "Content-Type: " + content_type, "-b", "@" + fn]
    env = dict(os.environ, NO_COLOR="1", FORCE_COLOR="0")
    p = subprocess.run(cmd, capture_output=True, text=True, env=env)
    out = re.sub(r"\x1b\[[0-9;]*m", "", p.stdout)
    lines = out.split("\n")
    m = re.match(r"HTTP/\S+ (\d+)", lines[0] if lines else "")
    if not m:
        raise RuntimeError("no status from sf: %s %s" % (p.stdout[-500:], p.stderr[-500:]))
    status = int(m.group(1))
    i = 1
    while i < len(lines) and re.match(r"^[A-Za-z0-9-]+: ", lines[i]):
        i += 1
    text = "\n".join(lines[i:]).strip()
    try:
        parsed = json.loads(text) if text else None
    except ValueError:
        parsed = "\n".join(lines[i:])
    return status, parsed


def sobj(obj):
    return "/services/data/%s/sobjects/%s" % (API, obj)


def create(obj, fields):
    """Create a fixture record (not a case); fails loudly."""
    st, b = rest("POST", sobj(obj), fields)
    if st != 201:
        raise RuntimeError("fixture create failed: %s %s" % (st, b))
    track("records", [obj, b["id"]])
    return b["id"]


def delete(obj, rid):
    p = subprocess.run(["sf", "data", "delete", "record", "-s", obj, "-i", rid,
                        "-o", ALIAS, "--json"], capture_output=True, text=True)
    out = json.loads(p.stdout)
    if out.get("status") != 0 and "NOT_FOUND" not in p.stdout and "ENTITY_IS_DELETED" not in p.stdout:
        raise RuntimeError("delete %s %s: %s" % (obj, rid, p.stdout[-500:]))
    untrack("records", [obj, rid])


def note_created(obj, status, body):
    """Track any record a case request created, success or not."""
    if status == 201 and isinstance(body, dict) and body.get("id"):
        track("records", [obj, body["id"]])
    if isinstance(body, list):
        for r in body:
            if isinstance(r, dict) and r.get("success") and r.get("id"):
                track("records", [obj, r["id"]])


# ---------- capture ----------

def capture(case_id, obj, rules, request, status, body, kind="rest", setup=None, note=None,
            outcome=None):
    """Write one raw case.

    status: the HTTP status for rest cases; for bulk, null at the top level
    with the result downloads' HTTP statuses in body.resultStatus; for
    deploy and retrieve, null, with the Metadata API outcome
    ("Succeeded"/"Failed") in outcome."""
    if kind == "deploy":
        status, outcome = None, (body or {}).get("status")
    elif kind == "retrieve":
        status = None
    elif kind == "bulk":
        status = None
    c = {
        "id": case_id,
        "kind": kind,
        "object": obj,
        "rules": rules,
        "request": request,
        "status": status,
        "body": body,
        "captured": datetime.date.today().isoformat(),
    }
    if outcome is not None:
        c["outcome"] = outcome
    if setup is not None:
        c["setup"] = setup
    if note is not None:
        c["note"] = note
    with open(os.path.join(RAW, case_id + ".json"), "w") as f:
        json.dump(c, f, indent=2)
    print("captured", case_id, status)
    return c


def current(obj, rid, fields):
    """The stored values of fields on one record, read before an update."""
    st, b = rest("GET", sobj(obj) + "/" + rid + "?fields=" + ",".join(fields))
    if st != 200:
        raise RuntimeError("read %s %s: %s %s" % (obj, rid, st, b))
    return {f: b.get(f) for f in fields}


def case(case_id, obj, rules, method, path, body=None, setup=None, note=None, before=None):
    if before:
        setup = {"existing": current(obj, path.rsplit("/", 1)[1], before)}
    st, b = rest(method, path, body)
    note_created(obj, st, b)
    return capture(case_id, obj, rules,
                   {"method": method, "path": path, "body": body}, st, b,
                   setup=setup, note=note)


# ---------- metadata ----------

def rule(name, formula, message, display=None, active=True, description=None):
    return {"name": name, "formula": formula, "message": message,
            "displayField": display, "active": active,
            **({"description": description} if description else {})}


def _esc(s):
    return (s.replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")
            .replace('"', "&quot;"))


def rule_xml(r):
    parts = ['<?xml version="1.0" encoding="UTF-8"?>',
             '<ValidationRule xmlns="%s">' % NS,
             "    <fullName>%s</fullName>" % r["name"],
             "    <active>%s</active>" % ("true" if r["active"] else "false")]
    if r.get("description"):
        parts.append("    <description>%s</description>" % _esc(r["description"]))
    parts.append("    <errorConditionFormula>%s</errorConditionFormula>" % _esc(r["formula"]))
    if r.get("displayField"):
        parts.append("    <errorDisplayField>%s</errorDisplayField>" % r["displayField"])
    parts.append("    <errorMessage>%s</errorMessage>" % _esc(r["message"]))
    parts.append("</ValidationRule>")
    return "\n".join(parts) + "\n"


def field_xml(name, label, ftype, formula=None, extra=""):
    parts = ['<?xml version="1.0" encoding="UTF-8"?>',
             '<CustomField xmlns="%s">' % NS,
             "    <fullName>%s</fullName>" % name]
    if formula is not None:
        parts.append("    <formula>%s</formula>" % _esc(formula))
        parts.append("    <formulaTreatBlanksAs>BlankAsZero</formulaTreatBlanksAs>")
    parts.append("    <label>%s</label>" % label)
    parts.append(extra)
    parts.append("    <type>%s</type>" % ftype)
    parts.append("</CustomField>")
    return "\n".join(p for p in parts if p) + "\n"


def _project(tag):
    d = os.path.join(WORK, tag)
    shutil.rmtree(d, ignore_errors=True)
    os.makedirs(d)
    with open(os.path.join(d, "sfdx-project.json"), "w") as f:
        json.dump({"packageDirectories": [{"path": "force-app", "default": True}],
                   "name": "p62probe", "namespace": "", "sourceApiVersion": "65.0"}, f)
    return d


def _sf_deploy(args, cwd):
    p = subprocess.run(["sf", "project", "deploy", "start", "-o", ALIAS, "--json",
                        "-w", "30"] + args, capture_output=True, text=True, cwd=cwd)
    try:
        return json.loads(p.stdout)
    except ValueError:
        raise RuntimeError("deploy output not JSON: %s %s" % (p.stdout[-2000:], p.stderr[-2000:]))


def deploy_failures(out):
    """Component failures from a deploy result, in a stable shape."""
    res = out.get("result") or out.get("data") or {}
    det = res.get("details") or {}
    fails = det.get("componentFailures") or []
    if isinstance(fails, dict):
        fails = [fails]
    keep = ("componentType", "fullName", "problem", "problemType",
            "lineNumber", "columnNumber", "success")
    return [{k: f[k] for k in keep if k in f} for f in fails]


def deploy_status(out):
    res = out.get("result") or out.get("data") or {}
    return res.get("status"), res.get("success")


def deploy(obj, rules=(), fields=(), dry=False, tag="deploy"):
    """Source-format deploy of ValidationRules and CustomFields on obj."""
    d = _project(tag)
    base = os.path.join(d, "force-app", "main", "default", "objects", obj)
    for r in rules:
        os.makedirs(os.path.join(base, "validationRules"), exist_ok=True)
        with open(os.path.join(base, "validationRules", r["name"] + ".validationRule-meta.xml"), "w") as f:
            f.write(rule_xml(r))
    for name, xml in fields:
        os.makedirs(os.path.join(base, "fields"), exist_ok=True)
        with open(os.path.join(base, "fields", name + ".field-meta.xml"), "w") as f:
            f.write(xml)
    args = ["-d", "force-app"] + (["--dry-run"] if dry else [])
    out = _sf_deploy(args, d)
    status, ok = deploy_status(out)
    if ok and not dry:
        for r in rules:
            track("rules", obj + "." + r["name"])
        for name, _ in fields:
            track("fields", obj + "." + name)
    return out


def deploy_ok(obj, rules=(), fields=()):
    out = deploy(obj, rules, fields)
    status, ok = deploy_status(out)
    if not ok:
        raise RuntimeError("deploy failed: %s" % json.dumps(deploy_failures(out)))
    time.sleep(2)
    return out


def destroy(members, check=True):
    """members: list of (type, fullName). Destructive deploy, empty package."""
    d = os.path.join(WORK, "destroy")
    shutil.rmtree(d, ignore_errors=True)
    os.makedirs(d)
    with open(os.path.join(d, "package.xml"), "w") as f:
        f.write('<?xml version="1.0" encoding="UTF-8"?>\n<Package xmlns="%s"><version>65.0</version></Package>\n' % NS)
    by_type = {}
    for t, n in members:
        by_type.setdefault(t, []).append(n)
    body = "".join("<types>%s<name>%s</name></types>" % (
        "".join("<members>%s</members>" % n for n in ns), t) for t, ns in by_type.items())
    with open(os.path.join(d, "destructiveChanges.xml"), "w") as f:
        f.write('<?xml version="1.0" encoding="UTF-8"?>\n<Package xmlns="%s">%s<version>65.0</version></Package>\n' % (NS, body))
    out = _sf_deploy(["--metadata-dir", d], WORK)
    status, ok = deploy_status(out)
    if ok:
        for t, n in members:
            untrack("rules" if t == "ValidationRule" else "fields", n)
    elif check:
        raise RuntimeError("destroy failed: %s" % json.dumps(deploy_failures(out)))
    return out


def destroy_rules(obj, rules):
    destroy([("ValidationRule", obj + "." + r["name"]) for r in rules])
    time.sleep(2)


def rule_view(rules):
    """The rules as recorded in a case: name, formula, message, display field, active."""
    return [{"name": r["name"], "formula": r["formula"], "message": r["message"],
             "displayField": r["displayField"], "active": r["active"]} for r in rules]
