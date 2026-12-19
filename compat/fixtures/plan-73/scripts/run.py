#!/usr/bin/env python3
"""Plan 73 runtime probes. Usage: run.py GROUP. Deploys the group's rules, makes
its calls only if that deploy succeeded, and deactivates the rules afterwards."""
import json, re, subprocess, sys, urllib.parse
from wf import ORG, HERE, deploy, V, rule, upd, crit, form, NAME, FU, NEXT, timed
org = json.loads(subprocess.run(["sf", "org", "display", "-o", ORG, "--json"], capture_output=True, text=True).stdout)["result"]
LOG = []
def call(method, path, body=None):
    # The CLI signs the request, so this script never sees the access token.
    cmd = ["sf", "api", "request", "rest", "/services/data/v67.0/" + path, "--method", method, "--include", "--target-org", ORG]
    if body is not None: cmd += ["--body", json.dumps(body)]
    raw = subprocess.run(cmd, capture_output=True, text=True).stdout
    m = re.search(r"HTTP/[\d.]+ (\d{3})", raw)
    if not m: raise SystemExit(f"no response from {method} {path}")
    starts = [k for k in (raw.find("\n{"), raw.find("\n[")) if k >= 0]
    code, out = int(m[1]), json.loads(raw[min(starts):]) if starts else None
    LOG.append({"method": method, "path": path, "body": body, "status": code, "response": out}); return code, out
def create(obj, **f): c, o = call("POST", f"sobjects/{obj}", f); return o["id"] if c == 201 else (c, o)
def update(obj, id, **f): c, o = call("PATCH", f"sobjects/{obj}/{id}", f); return "ok" if c == 204 else (c, o)
def get(obj, id, *fields):
    o = call("GET", f"sobjects/{obj}/{id}?fields=" + ",".join(fields))[1]; return {k: o.get(k) for k in fields} if isinstance(o, dict) else o
def soql(q): return [{k: v for k, v in r.items() if k != "attributes"} for r in call("GET", "query?q=" + urllib.parse.quote(q))[1]["records"]]
def say(label, value): LOG.append({"label": label, "value": value}); print(label, "=>", value, flush=True)
OPP = dict(StageName="Prospecting", CloseDate="2027-06-30")
ALL_OFF = []
def use(name, objects):
    r = deploy(name, True, objects); print("deploy", name, r["status"], r["failures"], flush=True)
    if r["status"] != "Succeeded": raise SystemExit("deploy failed: no calls made")
def off(objects):
    r = deploy("off", True, {o: [p.replace("<active>true</active>", "<active>false</active>") for p in ps] for o, ps in objects.items()}); print("deactivated", r["status"], r["failures"], flush=True)

def firing():
    parts = [upd("P73_N", "NextStep", "Formula", formula="NextStep &amp; &quot;c&quot;"), upd("P73_T", "Description", "Formula", formula="Description &amp; &quot;t&quot;"),
      rule("P73 create", "onCreateOnly", NAME("P73F"), FU("P73_N")),
      rule("P73 trig", "onCreateOrTriggeringUpdate", NAME("P73F"), FU("P73_T"))]
    objs = {"Opportunity": parts}; use("firing", objs)
    try:
        g = lambda i: get("Opportunity", i, "NextStep", "Description")
        i = create("Opportunity", Name="P73F one", **OPP); say("create matching (c=create rule, t=triggering)", g(i))
        update("Opportunity", i, Amount=5); say("update while still matching", g(i))
        update("Opportunity", i, Name="x P73"); say("update to not matching", g(i))
        update("Opportunity", i, Name="P73F again"); say("update to matching again", g(i))
        j = create("Opportunity", Name="other P73", **OPP); say("create not matching", g(j))
        update("Opportunity", j, Name="P73F later"); say("then update to matching", g(j))
    finally: off(objs)

def everytime():
    parts = [upd("P73_N", "NextStep", "Formula", formula="NextStep &amp; &quot;e&quot;"), rule("P73 all", "onAllChanges", NAME("P73E"), FU("P73_N")),
      upd("P73_B", "Description", value="blank amount is less than 5"), rule("P73 blank", "onCreateOnly", NAME("P73E") + crit("Opportunity.Amount", "lessThan", "5"), FU("P73_B"))]
    objs = {"Opportunity": parts}; use("everytime", objs)
    try:
        g = lambda i: get("Opportunity", i, "NextStep", "Description")
        i = create("Opportunity", Name="P73E one", **OPP); say("onAllChanges create; blank Amount lessThan 5", g(i))
        update("Opportunity", i, Amount=5); say("onAllChanges update matching", g(i))
        update("Opportunity", i, Amount=5); say("onAllChanges update with no change", g(i))
        j = create("Opportunity", Name="P73E zero", Amount=0, **OPP); say("Amount 0", g(j))
    finally: off(objs)

def order():
    def two(re): return [upd("P73_1", "NextStep", value="go", re=re), upd("P73_2", "Description", value="second fired"),
      rule("P73 1", "onCreateOrTriggeringUpdate", NAME("P73O"), FU("P73_1")), rule("P73 2", "onCreateOrTriggeringUpdate", NAME("P73O") + crit("Opportunity.NextStep", "equals", "go"), FU("P73_2"))]
    for re in (False, True):
        objs = {"Opportunity": two(re)}; use(f"order_re_{re}", objs)
        try: say(f"reevaluate={re}", get("Opportunity", create("Opportunity", Name="P73O", **OPP), "NextStep", "Description"))
        finally: off(objs)
    objs = {"Opportunity": [upd("P73_2", "NextStep", value="from 2 (listed first)"), upd("P73_1", "NextStep", value="from 1 (listed second)"),
      rule("P73 2", "onCreateOnly", NAME("P73O"), FU("P73_2")), rule("P73 1", "onCreateOnly", NAME("P73O"), FU("P73_1"))]}
    use("order_same_field", objs)
    try: say("two rules update one field", get("Opportunity", create("Opportunity", Name="P73O", **OPP), "NextStep"))
    finally: off(objs)

def loop():
    parts = []
    for n in range(8):
        parts.append(upd(f"P73_L{n}", "NextStep", value=str(n + 1), re=True))
        parts.append(rule(f"P73 L{n}", "onCreateOrTriggeringUpdate", NAME("P73L") + crit("Opportunity.NextStep", "equals", str(n)), FU(f"P73_L{n}")))
    objs = {"Opportunity": parts}; use("loop_chain", objs)
    try: say("chain of 8 re-evaluating rules from 0", get("Opportunity", create("Opportunity", Name="P73L", NextStep="0", **OPP), "NextStep"))
    finally: off(objs)
    objs = {"Opportunity": [upd("P73_X", "NextStep", "Formula", formula="NextStep &amp; &quot;x&quot;", re=True), rule("P73 X", "onAllChanges", NAME("P73L"), FU("P73_X"))]}
    use("loop_self", objs)
    try: say("one onAllChanges rule that re-evaluates itself", get("Opportunity", create("Opportunity", Name="P73L self", **OPP), "NextStep"))
    finally: off(objs)

def effects():
    objs = {"Opportunity": [upd("P73_S", "StageName", value="Closed Won"), rule("P73 S", "onCreateOnly", NAME("P73S"), FU("P73_S")),
      upd("P73_Null", "Name", "Null"), rule("P73 Null", "onCreateOnly", NAME("P73Z"), FU("P73_Null"))]}
    use("effects", objs)
    try:
        say("StageName by update", get("Opportunity", create("Opportunity", Name="P73S", **OPP), "StageName", "Probability", "ForecastCategory", "IsWon", "IsClosed"))
        say("required Name set to null", create("Opportunity", Name="P73Z", **OPP))
    finally: off(objs)

def task():
    me = org["username"]  # never logged
    t = lambda n, kind, days, off_="", who="": f"<tasks><fullName>{n}</fullName>{f'<assignedTo>{who}</assignedTo>' if who else ''}<assignedToType>{kind}</assignedToType><description>desc</description><dueDateOffset>{days}</dueDateOffset><notifyAssignee>false</notifyAssignee>{off_}<priority>High</priority><protected>false</protected><status>Not Started</status><subject>{n}</subject></tasks>"
    T = lambda n: [(n, "Task")]
    objs = {"Opportunity": [t("P73_T1", "owner", 3), t("P73_T2", "user", -2, "<offsetFromField>Opportunity.CloseDate</offsetFromField>", me), t("P73_T3", "creator", 0), rule("P73 T", "onCreateOnly", NAME("P73T"), T("P73_T1") + T("P73_T2") + T("P73_T3"))],
            "Lead": [t("P73_T4", "owner", 1), rule("P73 TL", "onCreateOnly", crit("Lead.LastName", "startsWith", "P73T"), T("P73_T4"))]}
    use("task", objs)
    try:
        i = create("Opportunity", Name="P73T", **OPP); l = create("Lead", LastName="P73T", Company="P73")
        q = "SELECT Subject,Status,Priority,ActivityDate,OwnerId,CreatedById,WhoId,WhatId,Description,IsReminderSet,TaskSubtype FROM Task WHERE "
        for r in soql(q + f"WhatId='{i}' ORDER BY Subject") + soql(q + f"WhoId='{l}'"): say("task", r)
    finally: off(objs)

def winner():
    # Which of several updates of one field stands: by rule name, action name or file order?
    cases = {"a": [("P73 Ma", "P73_Mz"), ("P73 Mb", "P73_My")], "b": [("P73 Nb", "P73_Ny"), ("P73 Na", "P73_Nz")],
             "c": [("P73 Oc", "P73_Ob"), ("P73 Oa", "P73_Oc"), ("P73 Ob", "P73_Oa")]}
    objs = {"Opportunity": []}
    for k, pairs in cases.items():
        for r, u in pairs: objs["Opportunity"] += [upd(u, "NextStep", value=f"{r} / {u}"), rule(r, "onCreateOnly", NAME("P73K" + k), FU(u))]
    objs["Opportunity"] += [upd("P73_Qb", "NextStep", value="P73_Qb listed first"), upd("P73_Qa", "NextStep", value="P73_Qa listed second"), rule("P73 Q", "onCreateOnly", NAME("P73Kq"), FU("P73_Qb") + FU("P73_Qa"))]
    use("winner", objs)
    try:
        for k in (*cases, "q"): say(f"listed {cases.get(k, 'one rule: Qb, Qa')}", get("Opportunity", create("Opportunity", Name="P73K" + k, **OPP), "NextStep")["NextStep"])
    finally: off(objs)

def related():
    # Uses Plan 65's roll-up Account.P65Total__c (SUM Opportunity.Amount) and
    # validation rule Opportunity.P65_SawFlowValue, both still active.
    objs = {"Account": [upd("P73_Ac", "Description", "Formula", formula="Description &amp; &quot;r&quot;"), rule("P73 Roll", "onCreateOrTriggeringUpdate", crit("Account.Name", "startsWith", "P73R") + crit("Account.P65Total__c", "greaterThan", "50"), FU("P73_Ac"))],
      "Opportunity": [upd("P73_Am", "Amount", "Formula", formula="30"), rule("P73 Amount", "onCreateOnly", NAME("P73Ra"), FU("P73_Am")),
        upd("P73_Va", "P65Note__c", value="flow-set"), rule("P73 Valid", "onCreateOnly", NAME("P73Rv"), FU("P73_Va")),
        upd("P73_Ea", "Description", value="Ea"), upd("P73_Eb", "Description", value="Eb"), rule("P73 Eab", "onCreateOnly", NAME("P73Re1"), FU("P73_Ea") + FU("P73_Eb")), rule("P73 Eba", "onCreateOnly", NAME("P73Re2"), FU("P73_Eb") + FU("P73_Ea")),
        upd("P73_Re", "NextStep", "Formula", formula="NextStep &amp; &quot;p&quot;"), rule("P73 Parent", "onCreateOrTriggeringUpdate", NAME("P73Rp"), FU("P73_Re"))]}
    use("related", objs)
    try:
        a, b = create("Account", Name="P73R one"), create("Account", Name="P73R two")
        acc = lambda i: get("Account", i, "P65Total__c", "Description")
        o = create("Opportunity", Name="P73Rx", AccountId=a, Amount=60, **OPP); say("child makes the roll-up 60: Account rule on > 50", acc(a))
        say("rule sets Amount 30: opp", get("Opportunity", create("Opportunity", Name="P73Ra", AccountId=b, Amount=5, **OPP), "Amount")); say("its Account's roll-up", acc(b))
        v = create("Opportunity", Name="P73Rv", **OPP); say("update to a value the validation rule forbids", v if not isinstance(v, str) else get("Opportunity", v, "P65Note__c"))
        say("same value sent by the caller", create("Opportunity", Name="P73Rw", P65Note__c="flow-set", **OPP))
        for n in ("1", "2"): say("one rule, updates listed " + ("Ea, Eb" if n == "1" else "Eb, Ea"), get("Opportunity", create("Opportunity", Name="P73Re" + n, **OPP), "Description"))
        p = create("Opportunity", Name="P73Rp", AccountId=a, **OPP); update("Opportunity", p, AccountId=b); say("moved to another account while matching", get("Opportunity", p, "NextStep"))
    finally: off(objs)

def blanks():
    # One record per condition, every tested field left blank: does the rule fire?
    tests = [("Amount", "equals", "0"), ("Amount", "equals", ""), ("Amount", "notEqual", "5"), ("Amount", "notEqual", "0"), ("Amount", "greaterThan", "-1"), ("Amount", "greaterOrEqual", "0"),
      ("P65Count__c", "lessThan", "5"), ("P65Count__c", "equals", "0"), ("P65Note__c", "equals", ""), ("P65Note__c", "notEqual", "x"), ("P65Note__c", "notContain", "x"), ("P65Note__c", "lessThan", "x"),
      ("P70When__c", "lessThan", "1/1/2030"), ("P70When__c", "equals", ""), ("LeadSource", "notEqual", "Other"), ("LeadSource", "equals", "")]
    objs = {"Opportunity": [NEXT] + [rule(f"P73 Bl{n:02}", "onCreateOnly", crit("Opportunity.Name", "equals", f"P73Bl{n:02}") + crit(f"Opportunity.{f}", op, v), FU("P73_Next")) for n, (f, op, v) in enumerate(tests)]}
    use("blanks", objs)
    try:
        call("POST", "composite/sobjects", {"allOrNone": False, "records": [{"attributes": {"type": "Opportunity"}, "Name": f"P73Bl{n:02}", **OPP} for n in range(len(tests))]})
        got = {r["Name"]: r["NextStep"] for r in soql("SELECT Name,NextStep FROM Opportunity WHERE Name LIKE 'P73Bl%' AND CreatedDate = TODAY")}
        for n, t in enumerate(tests): say(f"blank {t[0]} {t[1]} '{t[2]}'", "fires" if got.get(f"P73Bl{n:02}") else "no")
    finally: off(objs)

if __name__ == "__main__":
    name = sys.argv[1]
    try: globals()[name]()
    finally: (HERE / "results" / f"run_{name}.json").write_text(json.dumps([{k: v for k, v in e.items()} for e in LOG], indent=1) + "\n")
