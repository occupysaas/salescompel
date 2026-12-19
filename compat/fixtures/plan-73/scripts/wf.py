#!/usr/bin/env python3
"""Builds and deploys the Plan 73 probe workflows. Usage: wf.py NAME... [--go]
Without --go every deploy is check-only. Each result goes to results/NAME.json."""
import json, pathlib, subprocess, sys, tempfile
from concurrent.futures import ThreadPoolExecutor
ORG = "salescompel-reference-admin-fresh"
HERE = pathlib.Path(__file__).resolve().parent.parent

def crit(f, op, v): return f"<criteriaItems><field>{f}</field><operation>{op}</operation><value>{v}</value></criteriaItems>"
NAME = lambda v: crit("Opportunity.Name", "startsWith", v)
def rule(name, trigger="onCreateOrTriggeringUpdate", when="", actions=(), active=True, timed=""):
    acts = "".join(f"<actions><name>{n}</name><type>{t}</type></actions>" for n, t in actions)
    return f"<rules><fullName>{name}</fullName>{acts}<active>{str(active).lower()}</active>{when}<triggerType>{trigger}</triggerType>{timed}</rules>"
def timed(n, unit="Hours", field="", actions=()):
    acts = "".join(f"<actions><name>{a}</name><type>{t}</type></actions>" for a, t in actions)
    off = f"<offsetFromField>{field}</offsetFromField>" if field else ""
    return f"<workflowTimeTriggers>{acts}{off}<timeLength>{n}</timeLength><workflowTimeTriggerUnit>{unit}</workflowTimeTriggerUnit></workflowTimeTriggers>"
def upd(name, field, op="Literal", value="", formula="", re=False, target=""):
    v = f"<literalValue>{value}</literalValue>" if op == "Literal" else ""
    f = f"<formula>{formula}</formula>" if op == "Formula" else ""
    t = f"<targetObject>{target}</targetObject>" if target else ""
    return f"<fieldUpdates><fullName>{name}</fullName><field>{field}</field>{f}{v}<name>{name}</name><notifyAssignee>false</notifyAssignee><operation>{op}</operation><protected>false</protected><reevaluateOnChange>{str(re).lower()}</reevaluateOnChange>{t}</fieldUpdates>"
def form(x): return f"<formula>{x}</formula>"
FU = lambda n: [(n, "FieldUpdate")]
NEXT = upd("P73_Next", "NextStep", value="P73 done")

V = {
 "ok": [NEXT, rule("P73 A", when=NAME("P73"), actions=FU("P73_Next"))],
 "ischanged_create": [NEXT, rule("P73 A", "onCreateOnly", form("ISCHANGED(Amount)"), FU("P73_Next"))],
 "ischanged_triggering": [NEXT, rule("P73 A", "onCreateOrTriggeringUpdate", form("ISCHANGED(Amount)"), FU("P73_Next"))],
 "ischanged_all": [NEXT, rule("P73 A", "onAllChanges", form("ISCHANGED(Amount)"), FU("P73_Next"))],
 "prior_triggering": [NEXT, rule("P73 A", "onCreateOrTriggeringUpdate", form("PRIORVALUE(Amount) = 1"), FU("P73_Next"))],
 "isnew_triggering": [NEXT, rule("P73 A", "onCreateOrTriggeringUpdate", form("ISNEW()"), FU("P73_Next"))],
 "missing_action": [rule("P73 A", when=NAME("P73"), actions=FU("P73_Nope"))],
 "readonly_field": [upd("P73_Ro", "ExpectedRevenue", value="1"), rule("P73 A", when=NAME("P73"), actions=FU("P73_Ro"))],
 "bad_picklist": [upd("P73_Bad", "StageName", value="No Such Stage"), rule("P73 A", when=NAME("P73"), actions=FU("P73_Bad"))],
 "no_actions": [rule("P73 A", when=NAME("P73"))],
 "no_criteria": [NEXT, rule("P73 A", actions=FU("P73_Next"))],
 "criteria_and_formula": [NEXT, rule("P73 A", when=NAME("P73") + form("true"), actions=FU("P73_Next"))],
 "timed_allchanges_inactive": [NEXT, rule("P73 A", "onAllChanges", NAME("P73"), active=False, timed=timed(1, actions=FU("P73_Next")))],
 "timed_1000_inactive": [NEXT, rule("P73 A", when=NAME("P73"), active=False, timed=timed(1000, actions=FU("P73_Next")))],
 "timed_999_inactive": [NEXT, rule("P73 A", when=NAME("P73"), active=False, timed=timed(999, actions=FU("P73_Next")))],
 "timed_field_inactive": [NEXT, rule("P73 A", when=NAME("P73"), active=False, timed=timed(-5, "Days", "Opportunity.CloseDate", FU("P73_Next")))],
 "timed_textfield_inactive": [NEXT, rule("P73 A", when=NAME("P73"), active=False, timed=timed(1, "Days", "Opportunity.NextStep", FU("P73_Next")))],
 **{f"literal_{k}": [upd("P73_Lit", f, value=v), rule("P73 A", when=NAME("P73"), actions=FU("P73_Lit"))] for k, f, v in (("number", "P65Count__c", "3"), ("date", "CloseDate", "2027-01-01"), ("checkbox", "IsPrivate", "1"), ("text_long", "P65Note__c", "x" * 81))},
 **{f"datecrit_{n}": [NEXT, rule("P73 A", when=crit(f, "lessThan", v), actions=FU("P73_Next"))] for n, f, v in (("iso", "Opportunity.CloseDate", "2030-01-01"), ("us", "Opportunity.CloseDate", "1/1/2030"), ("today", "Opportunity.CloseDate", "TODAY"), ("dt_dateonly", "Opportunity.P70When__c", "1/1/2030"))},
 **{f"dtcrit_{n}": [NEXT, rule("P73 A", when=crit("Opportunity.P70When__c", "lessThan", v), actions=FU("P73_Next"))] for n, v in (("space", "1/1/2030 12:00 AM"), ("nnbsp", "1/1/2030, 12:00\u202fAM"))},
 "stored_action": [rule("P73 Stored", when=NAME("P73"), actions=FU("P73_Next"), active=False)],
 "stored_action_case": [rule("P73 Stored", when=NAME("P73"), actions=FU("p73_next"), active=False)],
 **{f"updformula_{k}_{t}": [upd("P73_Uf", "Amount", "Formula", formula=x), rule("P73 Uf", t, NAME("P73"), FU("P73_Uf"), active=False)] for t in ("onCreateOnly", "onCreateOrTriggeringUpdate") for k, x in (("prior", "PRIORVALUE(Amount)"), ("changed", "IF(ISCHANGED(Amount), 1, 2)"), ("isnew", "IF(ISNEW(), 1, 2)"))},
 "updformula_text_on_number": [upd("P73_Uf", "Amount", "Formula", formula="Name"), rule("P73 Uf", when=NAME("P73"), actions=FU("P73_Uf"), active=False)],
 "task_bad_offset": ["<tasks><fullName>P73_Tb</fullName><assignedToType>owner</assignedToType><dueDateOffset>1</dueDateOffset><notifyAssignee>false</notifyAssignee><offsetFromField>Opportunity.NextStep</offsetFromField><priority>High</priority><protected>false</protected><status>Not Started</status><subject>x</subject></tasks>", rule("P73 Uf", when=NAME("P73"), actions=[("P73_Tb", "Task")], active=False)],
 "merge_two": [NEXT, rule("P73 A", when=NAME("P73"), actions=FU("P73_Next"), active=False), rule("P73 B", when=NAME("P73"), actions=FU("P73_Next"), active=False)],
 "merge_one": [NEXT, rule("P73 A", when=NAME("P73x"), actions=FU("P73_Next"), active=False)],
}
ORDER = ["fieldUpdates", "rules", "tasks"]
def deploy(name, go, objects=None, members=None):
    objects = objects or {"Opportunity": V[name]}
    with tempfile.TemporaryDirectory() as d:
        d = pathlib.Path(d); (d / "workflows").mkdir()
        for o, parts in objects.items():
            parts = sorted(parts, key=lambda p: ORDER.index(p[1:p.index(">")]))
            (d / "workflows" / f"{o}.workflow").write_text('<?xml version="1.0" encoding="UTF-8"?>\n<Workflow xmlns="http://soap.sforce.com/2006/04/metadata">' + "".join(parts) + "</Workflow>")
        types = members or "<types>" + "".join(f"<members>{o}</members>" for o in objects) + "<name>Workflow</name></types>"
        (d / "package.xml").write_text(f'<?xml version="1.0" encoding="UTF-8"?>\n<Package xmlns="http://soap.sforce.com/2006/04/metadata">{types}<version>67.0</version></Package>')
        cmd = ["sf", "project", "deploy", "start", "-o", ORG, "--metadata-dir", str(d), "--json"] + ([] if go else ["--dry-run"])
        r = json.loads(subprocess.run(cmd, capture_output=True, text=True).stdout)
    x = r.get("result", {}); fails = x.get("details", {}).get("componentFailures", [])
    fails = fails if isinstance(fails, list) else [fails]
    out = {"variant": name, "checkOnly": not go, "status": x.get("status", r.get("message")), "failures": [{k: f.get(k) for k in ("componentType", "fullName", "problemType", "problem")} for f in fails]}
    (HERE / "results" / f"{name}.json").write_text(json.dumps(out, indent=1) + "\n")
    return out
if __name__ == "__main__":
    go = "--go" in sys.argv; names = [a for a in sys.argv[1:] if a != "--go"]
    with ThreadPoolExecutor(1 if go else 6) as ex:
        for o in ex.map(lambda n: deploy(n, go), names):
            print(o["variant"], o["status"], [f'{f["fullName"]}: {f["problem"]}' for f in o["failures"]], flush=True)
            if go and o["status"] != "Succeeded": sys.exit(1)
