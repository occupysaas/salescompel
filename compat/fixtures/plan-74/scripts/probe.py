#!/usr/bin/env python3
"""Plan 74 runtime probes. Usage: probe.py rerun|values|related|nulls|timed-start|timed-check|off|clean.
Each group deploys its processes, activates them, makes its calls and deactivates
them (timed-start leaves them active for timed-check). Records are named P74...
The IDs of created records and flow versions go to a journal outside the repo's
files; off and clean touch only what it lists."""
import json, re, sys, threading, time, urllib.parse
from concurrent.futures import ThreadPoolExecutor
from contextlib import contextmanager
from datetime import datetime, timedelta, timezone
from pb import *
LOG = []
STATE = HERE.parent.parent.parent / ".superpowers/plan-74/p74-timed.json"
JOURNAL = STATE.with_name("p74-created.json")
LOCK = threading.Lock()
def journal(change=None):
    """Reads what the probes created: records as [object, id] and flow version ids by flow name. change edits it first."""
    with LOCK:
        j = json.loads(JOURNAL.read_text()) if JOURNAL.exists() else {"records": [], "flows": {}}
        if change:
            change(j); new_file = JOURNAL.with_suffix(".tmp"); new_file.write_text(json.dumps(j, indent=1) + "\n"); new_file.replace(JOURNAL)
        return j
def ready():
    """Without a place to keep the IDs, nothing in the org may change."""
    STATE.parent.mkdir(parents=True, exist_ok=True); journal(lambda j: None)
def call(method, path, body=None):
    cmd = ["sf", "api", "request", "rest", "/services/data/v67.0/" + path, "--method", method, "--include", "--target-org", ORG]
    if body is not None: cmd += ["--body", json.dumps(body)]
    raw = subprocess.run(cmd, capture_output=True, text=True).stdout
    m = re.search(r"HTTP/[\d.]+ (\d{3})", raw)
    if not m: raise SystemExit(f"no response from {method} {path}")
    starts = [k for k in (raw.find("\n{"), raw.find("\n[")) if k >= 0]
    code, out = int(m[1]), json.loads(raw[min(starts):]) if starts else None
    if method == "POST" and code == 201 and path.startswith("sobjects/"): journal(lambda j: j["records"].append([path.split("/")[1], out["id"]]))
    LOG.append({"method": method, "path": path, "body": body, "status": code, "response": out}); return code, out
def new(**f):
    c, o = call("POST", "sobjects/Opportunity", {"StageName": "Prospecting", "CloseDate": "2027-06-30", **f}); return o["id"] if c == 201 else (c, o)
def edit(i, **f): c, o = call("PATCH", f"sobjects/Opportunity/{i}", f); return "ok" if c == 204 else (c, o)
def get(i, *fields):
    o = call("GET", f"sobjects/Opportunity/{i}?fields=" + ",".join(fields))[1]; return {k: o.get(k) for k in fields} if isinstance(o, dict) else o
def soql(q, tooling=False): return call("GET", ("tooling/" if tooling else "") + "query?q=" + urllib.parse.quote(q))[1]["records"]
def remove(obj, id, tooling=False):
    """Deletes one journaled record or flow version. True when it is gone, also when it was before."""
    gone = sf("data", "delete", "record", "-o", ORG, "-s", obj, "-i", id, *(["-t"] if tooling else [])).get("status") == 0
    if not gone: gone = call("GET", ("tooling/" if tooling else "") + f"sobjects/{obj}/{id}")[0] == 404
    def drop(j):
        j["records"] = [r for r in j["records"] if r != [obj, id]]
        j["flows"] = {n: left for n, ids in j["flows"].items() if (left := [i for i in ids if i != id])}
    if gone: journal(drop)
    return gone
def say(label, value): LOG.append({"label": label, "value": value}); print(label, "=>", value, flush=True)
def save(name): (HERE / "results" / f"{name}.json").write_text(json.dumps(LOG, indent=1) + "\n")
def activate(names, on=True):
    defs = {d["DeveloperName"]: d for d in soql("SELECT Id,DeveloperName,LatestVersion.VersionNumber,ActiveVersionId FROM FlowDefinition WHERE DeveloperName LIKE 'P74%'", True)}
    def one(n):
        v = defs[n]["LatestVersion"]["VersionNumber"] if on else 0
        c, o = call("PATCH", f"tooling/sobjects/FlowDefinition/{defs[n]['Id']}", {"Metadata": {"activeVersionNumber": v}}); return n, c, None if c == 204 else o
    r = [one(n) for n in names]; say("activate" if on else "deactivate", r); return all(c == 204 for _, c, _ in r)
def versions(names): return {f["Id"]: f["Definition"]["DeveloperName"] for f in soql("SELECT Id,Definition.DeveloperName FROM Flow WHERE Definition.DeveloperName IN (" + ",".join(f"'{n}'" for n in names) + ")", True)}
def put(name, flows):
    """Deploys and journals the new versions. A flow of the same name that the probes didn't create stays untouched."""
    before, ours = versions(flows), journal()["flows"]
    if strange := sorted({n for i, n in before.items() if i not in ours.get(n, [])}): raise SystemExit("not created by these probes: " + ", ".join(strange))
    try: return deploy(name, flows)
    finally:
        made = {i: n for i, n in versions(flows).items() if i not in before}
        def add(j):
            for i, n in made.items(): j["flows"].setdefault(n, []).append(i)
        journal(add)
@contextmanager
def self_flow(version=None):
    """Runs P65_Obs5_SelfUpdate in the given or latest version, then puts back the version that was active, if any."""
    d = soql("SELECT Id,ActiveVersion.VersionNumber,LatestVersion.VersionNumber FROM FlowDefinition WHERE DeveloperName='P65_Obs5_SelfUpdate'", True)[0]
    was = d["ActiveVersion"]["VersionNumber"] if d["ActiveVersion"] else 0
    switch = lambda n: call("PATCH", f"tooling/sobjects/FlowDefinition/{d['Id']}", {"Metadata": {"activeVersionNumber": n}})[0]
    try: say("self flow on", switch(version or d["LatestVersion"]["VersionNumber"])); yield
    finally:
        say(f"self flow back to version {was}", code := switch(was))
        if code != 204: raise SystemExit(f"P65_Obs5_SelfUpdate is not back on version {was}: restore it by hand")
def up(name, flows):
    r = put(name, flows); say("deploy " + name, r)
    if r["status"] != "Succeeded": save(name); raise SystemExit(1)
    return activate(list(flows))
CUR = "myVariable_current."
NAMEIS = lambda p: cond(CUR + "Name", "StartsWith", p)
def simple(label, prefix, fields, extra=(), conds=(), **k):
    return process(label, "Opportunity", "onAllChanges", "myDecision", [decision("myDecision", [rule("myRule_1", [NAMEIS(prefix), *conds], "myRule_1_A1")], index=0.0), update("myRule_1_A1", "Opportunity", fields), *extra], **k)
def rerun():
    plus = formula("f_plus", "{!myVariable_current.P65Count__c} + 1", "Number", 0)
    saw = formula("f_saw", "{!myVariable_current.Description} &amp; &quot;s&quot;", "String")
    flows = {
      "P74_Self": simple("P74 Self", "P74B", {"P65Count__c": "@f_plus"}, [plus]),
      "P74_SelfRec": simple("P74 SelfRec", "P74C", {"P65Count__c": "@f_plus"}, [plus], recursive=True),
      "P74_Set": simple("P74 Set", "P74D", {"P65Note__c": "go"}, conds=[cond(CUR + "P65Note__c", "IsNull", True)]),
      "P74_Saw": simple("P74 Saw", "P74D plain", {"Description": "@f_saw"}, [saw], conds=[cond(CUR + "P65Note__c", "EqualTo", "go")]),
      "P74_SawRec": simple("P74 SawRec", "P74D rec", {"Description": "@f_saw"}, [saw], conds=[cond(CUR + "P65Note__c", "EqualTo", "go")], recursive=True)}
    up("rerun", flows)
    try:
        F = ("P65Count__c", "P65Note__c", "Description")
        for n in ("P74B one", "P74C one"):
            i = new(Name=n, P65Count__c=0); say(n + " create", get(i, *F) if isinstance(i, str) else i)
            if isinstance(i, str): say(n + " edit", (edit(i, Amount=3), get(i, *F)))
        for n in ("P74D plain", "P74D rec"):
            i = new(Name=n); say(n + " create", get(i, *F) if isinstance(i, str) else i)
            if isinstance(i, str): say(n + " edit", (edit(i, Amount=3), get(i, *F)))
    finally: activate(list(flows), False); save("rerun")
def values():
    S = lambda n, t, next=None: update(n, "Opportunity", {"Description": "@" + t}, next)
    # One process: every rule that matches appends its letter, then goes on to the next rule.
    tests = [("a", cond(CUR + "Amount", "LessThan", 5)), ("b", cond(CUR + "NextStep", "NotEqualTo", "x")), ("c", cond(CUR + "NextStep", "Contains", "x")),
      ("d", cond(CUR + "Account.Name", "IsNull", True)), ("e", cond(CUR + "Account.Name", "NotEqualTo", "x")), ("f", cond("myVariable_old", "IsNull", True)),
      ("g", cond("fx_chg", "EqualTo", True)), ("h", cond("fx_new", "EqualTo", True)), ("i", cond("fx_prior", "EqualTo", True)), ("j", cond(CUR + "NextStep", "EqualTo", "MiXed")), ("k", cond(CUR + "Amount", "NotEqualTo", 5)), ("l", cond("myVariable_old.Amount", "NotEqualTo", "@" + CUR + "Amount"))]
    parts = [formula("fx_chg", "ISCHANGED({!myVariable_current.Amount})"), formula("fx_new", "ISNEW()"), formula("fx_prior", "PRIORVALUE({!myVariable_current.Amount}) = 1"), var("trail", "String", value="-")]
    for n, (k, c) in enumerate(tests):
        nxt = f"myDecision{n + 1}" if n + 1 < len(tests) else "write"
        parts += [decision("myDecision" + (str(n) if n else ""), [rule(f"myRule_{n + 1}", [c], f"add_{k}")], nxt, index=float(n)), assign(f"add_{k}", "trail", "Add", k, nxt)]
    parts = [decision("gate", [rule("gateRule", [NAMEIS("P74V")], "myDecision")])] + parts + [update("write", "Opportunity", {"Description": "@trail"})]
    flows = {"P74_Values": process("P74 Values", "Opportunity", "onAllChanges", "gate", parts),
      "P74_Act": process("P74 Act", "Opportunity", "onCreateOnly", "myDecision", [
        decision("myDecision", [rule("myRule_1", [NAMEIS("P74X fault")], "myRule_1_A1")], "myDecision2", 0.0), create("myRule_1_A1", "Contact", {"FirstName": "P74"}),
        decision("myDecision2", [rule("myRule_2", [NAMEIS("P74X parent")], "myRule_2_A1")], "myDecision4", 1.0), update("myRule_2_A1", "Account", {"Description": "x"}, "myRule_2_A2", "@" + CUR + "AccountId"), update("myRule_2_A2", "Opportunity", {"NextStep": "after parent"}),
        decision("myDecision4", [rule("myRule_4", [NAMEIS("P74X stale")], "myRule_4_A1")], None, 3.0), update("myRule_4_A1", "Opportunity", {"NextStep": "one"}, "myRule_4_A2"), update("myRule_4_A2", "Opportunity", {"Description": "@f_seen"}),
        formula("f_seen", "&quot;saw &quot; &amp; {!myVariable_current.NextStep}", "String")])}
    up("values", flows)
    try:
        i = new(Name="P74V one"); say("create, blanks", get(i, "Description") if isinstance(i, str) else i)
        say("edit Amount=1", (edit(i, Amount=1, NextStep="mixed"), get(i, "Description"))); say("edit Amount=7, NextStep MiXed", (edit(i, Amount=7, NextStep="MiXed"), get(i, "Description")))
        say("edit nothing new", (edit(i, Amount=7), get(i, "Description")))
        for n in ("P74X fault", "P74X parent", "P74X stale"):
            j = new(Name=n, NextStep="start"); say(n, get(j, "NextStep", "Description") if isinstance(j, str) else j)
        say("onCreateOnly edited into criteria", (k := new(Name="P74 none", NextStep="start"), edit(k, Name="P74X stale later"), get(k, "NextStep", "Description")))
    finally: activate(list(flows), False); save("values")
def off():
    """Deactivates the journaled processes, such as those timed-start leaves active."""
    if not (names := list(journal()["flows"])): return True
    return activate(names, False)
def clean():
    """Records first: their waiting actions would keep the flow versions from being deleted."""
    left = [[o, i] for o, i in reversed(journal()["records"]) if not remove(o, i)]
    if left: raise SystemExit(f"not deleted, so the flows stay too: {left}")
    if not off(): raise SystemExit("some processes are still active")
    left = [(n, i) for n, ids in journal()["flows"].items() for i in ids if not remove("Flow", i, True)]
    if left: raise SystemExit(f"not deleted: {left}")
    print("everything in the journal is deleted")
def blanks():
    """One comparison per record: "P74V a" runs only test a, so a fault names its test."""
    C = CUR
    tests = {"a": cond(C + "Amount", "LessThan", 5), "b": cond(C + "NextStep", "NotEqualTo", "x"), "c": cond(C + "NextStep", "Contains", "x"), "d": cond(C + "Account.Name", "IsNull", True),
      "e": cond(C + "Account.Name", "NotEqualTo", "x"), "f": cond("myVariable_old", "IsNull", True), "g": cond("fx_chg", "EqualTo", True), "h": cond("fx_new", "EqualTo", True), "i": cond("fx_prior", "EqualTo", True),
      "j": cond(C + "NextStep", "EqualTo", "MiXed"), "k": cond(C + "Amount", "NotEqualTo", 5), "l": cond("myVariable_old.Amount", "NotEqualTo", "@" + C + "Amount"), "m": cond(C + "Amount", "GreaterThan", 5), "n": cond(C + "NextStep", "StartsWith", "mi"), "o": cond("fx_acc", "EqualTo", True), "p": cond("myVariable_old.Amount", "IsNull", True)}
    parts = [formula("fx_chg", "ISCHANGED({!myVariable_current.Amount})"), formula("fx_new", "ISNEW()"), formula("fx_prior", "PRIORVALUE({!myVariable_current.Amount}) = 1"), formula("fx_acc", "ISBLANK({!myVariable_current.Account.Name})"),
      update("yes", "Opportunity", {"Description": "yes"}), update("no", "Opportunity", {"Description": "no"})]
    for n, (k, c) in enumerate(ks := list(tests.items())):
        parts += [decision(f"gate_{k}", [rule(f"gater_{k}", [cond(C + "Name", "EqualTo", f"P74V {k}")], f"test_{k}")], f"gate_{ks[n + 1][0]}" if n + 1 < len(ks) else None), decision(f"test_{k}", [rule(f"testr_{k}", [c], "yes")], "no")]
    flows = {"P74_Blanks": process("P74 Blanks", "Opportunity", "onAllChanges", "gate_a", parts)}
    up("blanks", flows)
    def one(k):
        short = lambda r: re.sub("<[^>]+>", "", r[1][0]["message"])[:330] if isinstance(r, tuple) else r
        i = new(Name=f"P74V {k}"); out = {"create blank": get(i, "Description")["Description"] if isinstance(i, str) else short(i)}
        j = new(Name=f"P74W {k}", Amount=1, NextStep="mixed")
        e = edit(j, Name=f"P74V {k}", Amount=7); out["edit Amount 1 to 7, NextStep mixed"] = get(j, "Description")["Description"] if e == "ok" else short(e)
        e = edit(j, Name=f"P74V {k}", CloseDate="2027-07-01"); out["edit again, Amount same"] = get(j, "Description")["Description"] if e == "ok" else short(e); return k, out
    try:
        with ThreadPoolExecutor(5) as ex:
            for k, out in ex.map(one, tests): say(k, out)
    finally: activate(list(flows), False); save("blanks")
def timed(label, prefix, trigger, events, pmet, obj="Opportunity"):
    w, dec = "myWait_myRule_1", "myRule_1_pmetdec"; first = dec if pmet else w
    old = lambda p: cond("myVariable_old.Name", "StartsWith", p)
    parts = [assign("myVariable_waitStartTimeAssignment", "myVariable_waitStartTimeVariable", "Assign", "@$Flow.CurrentDateTime", "myPreWaitDecision_" + w),
      decision("myPreWaitDecision_" + w, [rule("myPreWaitRule_" + w, [NAMEIS(prefix)], "myDecision")], "myWaitAssignment_" + w), assign("myWaitAssignment_" + w, "cancelWaits", "Add", w, "myDecision"),
      decision("myDecision", [rule("myRule_1", [NAMEIS(prefix)], first)], None, 0.0), wait("myRule_1", events), var("cancelWaits", "String", out=True, coll=True), var("myVariable_waitStartTimeVariable", "DateTime", value="@$Flow.CurrentDateTime"),
      formula("f_ran", "{!myVariable_current.NextStep} &amp; &quot; ran/&quot; &amp; {!myVariable_current.Description}", "String")]
    if pmet: parts.append(decision(dec, [rule("myRule_1_pmetnullrule", [cond("myVariable_old", "IsNull", True)], w, "or"), rule("myRule_1_pmetrule", [old(prefix)], None)], w))
    for n, (_, _, field, o) in enumerate(events):
        e = f"myWaitEvent_{w}_event_{n}"; post = f"{e}_postWaitExecutionAssignment"
        parts += [var(e + "_postActionExecutionVariable", "Boolean", value=False), assign(post, e + "_postActionExecutionVariable", "Assign", True, w), update(e + "_SA1", "Opportunity", {"NextStep": "@f_ran"}, post)]
        parts.append(decision("myPostWaitDecision_" + e, [rule("myPostWaitRule_" + e, [cond(CUR + field, "IsNull", False)], e + "_SA1")]) if field else decision("myPostWaitDecision_" + e, [rule("myPostWaitRule_" + e, [cond(CUR + "Id", "IsNull", False)], e + "_SA1")]))
    return process(label, "Opportunity", trigger, "myVariable_waitStartTimeAssignment", parts)
iso = lambda **k: (datetime.now(timezone.utc) + timedelta(**k)).strftime("%Y-%m-%dT%H:%M:%SZ")
def queue(): return sorted((r["InterviewLabel"], r["InterviewStatus"], r["CurrentElement"], r["CreatedDate"]) for r in soql("SELECT InterviewLabel,InterviewStatus,CurrentElement,CreatedDate FROM FlowInterview WHERE InterviewLabel LIKE 'P74%'"))
def timed_start():
    E1 = [(0, "Hours", "P70When__c", "Opportunity")]
    flows = {"P74_Met": timed("P74 Met", "P74T", "onAllChanges", E1, True), "P74_Once": timed("P74 Once", "P74U", "onCreateOnly", E1, False), "P74_Now": timed("P74 Now", "P74N", "onCreateOnly", [(0, "Hours", None, None)], False), "P74_Off": timed("P74 Off", "P74O", "onCreateOnly", E1, False)}
    up("timed", flows); S, L, P = iso(minutes=6), iso(days=2), iso(hours=-1)
    cases = [("T untouched", S, {}), ("T leaves criteria", S, {"Name": "x P74"}), ("T later", S, {"P70When__c": L}), ("T sooner", L, {"P70When__c": S}), ("T cleared", S, {"P70When__c": None}), ("T past", P, {}), ("T moved to past", L, {"P70When__c": P}), ("T description changed", S, {"Description": "new"}), ("T blank then set", None, {"P70When__c": S}), ("T blank", None, {}), ("T out and in", S, [{"Name": "x P74"}, {"Name": "P74T out and in"}]),
      ("U untouched", S, {}), ("U leaves criteria", S, {"Name": "x P74"}), ("U later", S, {"P70When__c": L}), ("U sooner", L, {"P70When__c": S}), ("N now", None, {}), ("N leaves criteria", None, {"Name": "x P74"}), ("O deactivated", S, {})]
    def one(c):
        n, w, e = c; i = new(Name="P74" + n, P70When__c=w, NextStep="-", Description="old")
        return n, i, [edit(i, **x) for x in (e if isinstance(e, list) else [e] if e else [])] if isinstance(i, str) else None
    with ThreadPoolExecutor(5) as ex: r = list(ex.map(one, cases))
    for x in r: say(x[0], x[1:])
    STATE.write_text(json.dumps({n: i for n, i, _ in r})); activate(["P74_Off"], False); say("queue", queue()); say("time", iso()); save("timed_start")
def timed_check():
    for n, i in json.loads(STATE.read_text()).items():
        if isinstance(i, str): say(n, get(i, "NextStep", "P70When__c", "LastModifiedDate"))
    say("queue", queue()); say("time", iso()); save("timed_check")
def launch(name, next=None):
    return (f"<actionCalls>{meta(ActionCallType='flow', flowSelection='P74 Inv')}<name>{name}</name><label>{name}</label>{LOC}<actionName>P74_Inv</actionName><actionType>flow</actionType>{to('connector', next)}"
        f"<inputParameters><name>SObject</name><value>{val('@myVariable_current')}</value></inputParameters></actionCalls>")
def last():
    """Launched processes, repeats after an after-save flow's update, and two date cases."""
    for n in ("P74_Off", "P74_Blanks", "P74_Now", "P74_Once"):
        for i in journal()["flows"].get(n, []): say("removed " + n, remove("Flow", i, True))
    inv = process("P74 Inv", "Opportunity", "onAllChanges", "myDecision", [decision("myDecision", [rule("myRule_1", [cond("SObject.Name", "Contains", "fault")], "bad")], "note", 0.0), create("bad", "Contact", {"FirstName": "P74"}), update("note", "Opportunity", {"Description": "launched"}, ref="@SObject.Id"),
      var("SObject", "SObject", True, True, obj="Opportunity"), var("SObjectId", "String", True, True)], ptype="InvocableProcess")
    for v in ("myVariable_current", "myVariable_old"): inv = re.sub(f"<variables><name>{v}<.*?</variables>", "", inv)
    inv = re.sub("<processMetadataValues><name>(ObjectVariable|OldObjectVariable|TriggerType)<.*?</processMetadataValues>", "", inv)
    saw = formula("f_saw", "{!myVariable_current.Description} &amp; &quot;s&quot;", "String")
    r = put("inv", {"P74_Inv": inv}); say("deploy inv", r); assert r["status"] == "Succeeded"; activate(["P74_Inv"])
    call_ = process("P74 Call", "Opportunity", "onCreateOnly", "myDecision", [decision("myDecision", [rule("myRule_1", [NAMEIS("P74I")], "myRule_1_A1")], None, 0.0), launch("myRule_1_A1", "myRule_1_A2"), update("myRule_1_A2", "Opportunity", {"NextStep": "then"})])
    up("last", {"P74_Call": call_, "P74_Rec": simple("P74 Rec", "P74R", {"Description": "@f_saw"}, [saw], conds=[cond(CUR + "P65Count__c", "GreaterThan", 0)], recursive=True)}); activate(["P74_Met"])
    for n in ("P74I ok", "P74I fault"): i = new(Name=n); say(n, get(i, "Description", "NextStep") if isinstance(i, str) else i)
    a = new(Name="P74T cleared then set", P70When__c=iso(minutes=30), NextStep="-", Description="old"); say("clear, set", (edit(a, P70When__c=None), edit(a, P70When__c=iso(minutes=2))))
    b = new(Name="P74T moved after it ran", P70When__c=iso(hours=-1), NextStep="-", Description="old")
    try:
        with self_flow(): i = new(Name="P74R one", P65Count__c=0); say("repeat after an after-save flow's update", get(i, "Description", "P65Count__c") if isinstance(i, str) else i)
    finally: activate(["P74_Call", "P74_Rec"], False)
    for _ in range(12):
        if (x := get(b, "NextStep")["NextStep"]) != "-": break
        time.sleep(8)
    say("b ran", x); say("move b", edit(b, P70When__c=iso(minutes=1))); time.sleep(150)
    say("cleared then set", get(a, "NextStep", "P70When__c")); say("moved after it ran", get(b, "NextStep", "P70When__c")); say("queue", queue()); activate(["P74_Met", "P74_Inv"], False); save("last")
def again():
    """A repeat-enabled process and an after-save flow's own update; and the overdue cleared-then-set record."""
    for r in soql("SELECT Id,Name,NextStep,P70When__c,LastModifiedDate FROM Opportunity WHERE Name='P74T cleared then set'"): say("cleared then set, later", {k: r[k] for k in ("NextStep", "P70When__c", "LastModifiedDate")})
    say("queue", queue()); say("time", iso())
    start = soql("SELECT Metadata FROM Flow WHERE Definition.DeveloperName='P65_Obs5_SelfUpdate' ORDER BY VersionNumber DESC LIMIT 1", True)[0]["Metadata"]["start"]; say("self flow start", {k: start.get(k) for k in ("filters", "filterLogic", "recordTriggerType")})
    saw = formula("f_saw", "{!myVariable_current.Description} &amp; &quot;s&quot;", "String")
    for rec in (True, False):
        x = simple("P74 Rec", "P65", {"Description": "@f_saw"}, [saw], conds=[cond(CUR + "P65Count__c", "GreaterThan", 0)], recursive=rec); up(f"again_{rec}", {"P74_Rec": x})
        try:
            with self_flow(1): i = new(Name=f"P65 Obs5 P74 {rec}", P65Count__c=0, P65Note__c="self"); say(f"repeat {rec}", get(i, "Description", "P65Count__c") if isinstance(i, str) else i)
            if isinstance(i, str): say("removed the record", remove("Opportunity", i))
        finally: activate(["P74_Rec"], False)
    save("again")
def related():
    """Fields of a related record: a condition, a value, a formula, the prior record's lookup, a parent changed mid-run."""
    A = "@" + CUR + "Account.Description"
    parts = [decision("myDecision", [rule("myRule_1", [NAMEIS("P74R"), cond(CUR + "Account.Description", "StartsWith", "pa")], "parent")], "gate2", 0.0),
      update("parent", "Account", {"Description": "changed"}, "own", "@" + CUR + "AccountId"), update("own", "Opportunity", {"NextStep": A, "Description": "@f_acc"}),
      decision("gate2", [rule("myRule_2", [NAMEIS("P74R blank")], "blank")], "gate3", 1.0), update("blank", "Opportunity", {"NextStep": A, "Description": "@f_acc"}),
      decision("gate3", [rule("myRule_3", [NAMEIS("P74R old"), cond("myVariable_old.Account.Description", "EqualTo", "first")], "old")], None, 2.0), update("old", "Opportunity", {"NextStep": "@myVariable_old.Account.Description"}),
      formula("f_acc", "&quot;[&quot; &amp; {!myVariable_current.Account.Description} &amp; &quot;]&quot;", "String")]
    flows = {"P74_Related": process("P74 Related", "Opportunity", "onAllChanges", "myDecision", parts)}
    up("related", flows)
    account = lambda n, d: call("POST", "sobjects/Account", {"Name": n, "Description": d})[1]["id"]
    show = lambda i: get(i, "NextStep", "Description") if isinstance(i, str) else i
    try:
        a = account("P74 parent", "parent text"); i = new(Name="P74R set", AccountId=a); say("R1 set parent, changed mid-run", (show(i), call("GET", f"sobjects/Account/{a}?fields=Description")[1]["Description"]))
        say("R2 blank parent, fields had values", show(new(Name="P74R blank", NextStep="start", Description="start")))
        b, c = account("P74 first", "first"), account("P74 second", "second"); j = new(Name="P74 none", AccountId=b); say("R3 old parent", (edit(j, Name="P74R old", AccountId=c), show(j)))
    finally: activate(list(flows), False); save("related")
def nulls():
    """The null choice: Process Builder writes a condition or a field value without a value element."""
    bare = lambda l, op: f"<conditions><leftValueReference>{l}</leftValueReference><operator>{op}</operator></conditions>"
    tests = {"a": bare(CUR + "Amount", "EqualTo"), "b": bare(CUR + "Amount", "NotEqualTo"), "c": bare(CUR + "NextStep", "EqualTo"), "d": bare(CUR + "NextStep", "NotEqualTo"), "e": bare(CUR + "AccountId", "EqualTo"), "f": bare(CUR + "P65Count__c", "EqualTo")}
    clear = update("clear", "Opportunity", {"Description": "x"}).replace("<value><stringValue>x</stringValue></value>", "")
    parts = [update("yes", "Opportunity", {"Description": "yes"}), update("no", "Opportunity", {"Description": "no"}), clear]
    ks = list(tests.items())
    for n, (k, c) in enumerate(ks):
        parts += [decision(f"gate_{k}", [rule(f"gater_{k}", [cond(CUR + "Name", "EqualTo", f"P74N {k}")], f"test_{k}")], f"gate_{ks[n + 1][0]}" if n + 1 < len(ks) else "gate_z"), decision(f"test_{k}", [rule(f"testr_{k}", [c], "yes")], "no")]
    parts.append(decision("gate_z", [rule("gater_z", [NAMEIS("P74N clear")], "clear")]))
    flows = {"P74_Nulls": process("P74 Nulls", "Opportunity", "onCreateOnly", "gate_a", parts)}
    up("nulls", flows)
    show = lambda i: get(i, "Description")["Description"] if isinstance(i, str) else i
    def one(k): return k, {"blank": show(new(Name=f"P74N {k}")), "zero or text": show(new(Name=f"P74N {k}", Amount=0, P65Count__c=0, NextStep="t"))}
    try:
        with ThreadPoolExecutor(4) as ex:
            for k, out in ex.map(one, tests): say("N " + k, out)
        say("N clear", show(new(Name="P74N clear", Description="start")))
    finally: activate(list(flows), False); save("nulls")
if __name__ == "__main__": ready(); globals()[sys.argv[1].replace("-", "_")]()
