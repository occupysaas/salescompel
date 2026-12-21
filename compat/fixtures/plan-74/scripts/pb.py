"""Plan 74 probes: builds synthetic Process Builder files, deploys and activates them."""
import json, pathlib, re, subprocess, tempfile
ORG = "salescompel-reference-admin-fresh"
HERE = pathlib.Path(__file__).resolve().parent.parent
def sf(*a, cwd=None):
    out = subprocess.run(["sf", *a, "--json"], capture_output=True, text=True, cwd=cwd).stdout
    return json.loads(out[out.index("{"):])
def val(v):
    if isinstance(v, bool): return f"<booleanValue>{str(v).lower()}</booleanValue>"
    if isinstance(v, (int, float)): return f"<numberValue>{float(v)}</numberValue>"
    if v.startswith("@"): return f"<elementReference>{v[1:]}</elementReference>"
    return f"<stringValue>{v}</stringValue>"
def meta(**k): return "".join(f"<processMetadataValues><name>{n}</name><value>{val(v)}</value></processMetadataValues>" for n, v in k.items())
LOC = "<locationX>50</locationX><locationY>0</locationY>"
def cond(l, op, r): return f"<conditions><leftValueReference>{l}</leftValueReference><operator>{op}</operator><rightValue>{val(r)}</rightValue></conditions>"
def to(tag, name): return f"<{tag}><targetReference>{name}</targetReference></{tag}>" if name else ""
def rule(name, conds, target, logic="and"):
    return f"<rules><name>{name}</name><conditionLogic>{logic}</conditionLogic>{''.join(conds)}{to('connector', target)}<label>{name}</label></rules>"
def decision(name, rules, default=None, index=None):
    return f"<decisions>{meta(index=index) if index is not None else ''}<name>{name}</name><label>{name}</label>{LOC}{to('defaultConnector', default)}<defaultConnectorLabel>default</defaultConnectorLabel>{''.join(rules)}</decisions>"
def update(name, obj, fields, next=None, ref="@myVariable_current.Id", extra=""):
    f = "".join(f"<inputAssignments><field>{k}</field><value>{val(v)}</value></inputAssignments>" for k, v in fields.items())
    return f"<recordUpdates><name>{name}</name><label>{name}</label>{LOC}{to('connector', next)}<filters><field>Id</field><operator>EqualTo</operator><value>{val(ref)}</value></filters>{extra}{f}<object>{obj}</object></recordUpdates>"
def create(name, obj, fields, next=None):
    f = "".join(f"<inputAssignments><field>{k}</field><value>{val(v)}</value></inputAssignments>" for k, v in fields.items())
    return f"<recordCreates><name>{name}</name><label>{name}</label>{LOC}{to('connector', next)}{f}<object>{obj}</object></recordCreates>"
def formula(name, expr, dt="Boolean", scale=None):
    return f"<formulas><name>{name}</name><dataType>{dt}</dataType><expression>{expr}</expression>{f'<scale>{scale}</scale>' if scale is not None else ''}</formulas>"
def var(name, dt, inp=False, out=False, coll=False, obj=None, value=None, scale=None):
    b = lambda x: str(x).lower()
    return f"<variables><name>{name}</name><dataType>{dt}</dataType><isCollection>{b(coll)}</isCollection><isInput>{b(inp)}</isInput><isOutput>{b(out)}</isOutput>{f'<objectType>{obj}</objectType>' if obj else ''}{f'<scale>{scale}</scale>' if scale is not None else ''}{f'<value>{val(value)}</value>' if value is not None else ''}</variables>"
def assign(name, target, op, value, next):
    return f"<assignments><name>{name}</name><label>{name}</label>{LOC}<assignmentItems><assignToReference>{target}</assignToReference><operator>{op}</operator><value>{val(value)}</value></assignmentItems>{to('connector', next)}</assignments>"
def wait(rulename, events):
    """events: (offset, unit, field, object) or, with field None, from the rule's time."""
    w = f"myWait_{rulename}"; body = ""
    for i, (n, unit, field, obj) in enumerate(events):
        e = f"myWaitEvent_{w}_event_{i}"
        ps = ({"TimeTableColumnEnumOrId": obj, "EntityObjectId": "@myVariable_current.Id", "TimeFieldColumnEnumOrId": field} if field else {"AlarmTime": "@myVariable_waitStartTimeVariable"})
        ps |= {"TimeOffsetUnit": unit, "TimeOffset": n}
        body += f"<waitEvents>{meta(actionGroupIndex=float(i))}<name>{e}</name><conditionLogic>and</conditionLogic>{cond(e + '_postActionExecutionVariable', 'EqualTo', False)}{to('connector', 'myPostWaitDecision_' + e)}<eventType>{'DateRefAlarmEvent' if field else 'AlarmEvent'}</eventType>" + "".join(f"<inputParameters><name>{k}</name><value>{val(v)}</value></inputParameters>" for k, v in ps.items()) + f"<label>{e}</label></waitEvents>"
    return f"<waits><name>{w}</name><label>{w}</label>{LOC}<defaultConnectorLabel>defaultLabel</defaultConnectorLabel>{body}</waits>"
ORDER = ["actionCalls", "assignments", "decisions", "formulas", "recordCreates", "recordUpdates", "variables", "waits"]
def process(label, obj, trigger, start, parts, recursive=False, status="Active", ptype="Workflow"):
    parts = parts + [var("myVariable_current", "SObject", True, True, obj=obj), var("myVariable_old", "SObject", True, obj=obj)]
    if recursive: parts.append(var("RecursiveCountVariable", "Number", True, scale=2))
    g = {k: "".join(p for p in parts if p.startswith(f"<{k}>")) for k in ORDER}
    m = dict(ObjectType=obj, ObjectVariable="@myVariable_current", OldObjectVariable="@myVariable_old", TriggerType=trigger)
    if recursive: m["RecursiveCountVariable"] = "@RecursiveCountVariable"
    return ('<?xml version="1.0" encoding="UTF-8"?><Flow xmlns="http://soap.sforce.com/2006/04/metadata">' + g["actionCalls"] + "<apiVersion>49.0</apiVersion>" + g["assignments"] + g["decisions"] + g["formulas"]
        + f"<interviewLabel>{label}_InterviewLabel</interviewLabel><label>{label}</label>" + meta(**m) + f"<processType>{ptype}</processType>" + g["recordCreates"] + g["recordUpdates"]
        + f"<startElementReference>{start}</startElementReference><status>{status}</status>" + g["variables"] + g["waits"] + "</Flow>")
def deploy(name, flows, real=True):
    """flows: {api name: xml}. Saves each file and the result under compat/fixtures/plan-74."""
    with tempfile.TemporaryDirectory() as t:
        d = pathlib.Path(t); (d / "flows").mkdir()
        for n, x in flows.items(): (d / "flows" / f"{n}.flow").write_text(x)
        (d / "package.xml").write_text('<?xml version="1.0" encoding="UTF-8"?><Package xmlns="http://soap.sforce.com/2006/04/metadata"><types>' + "".join(f"<members>{n}</members>" for n in flows) + "<name>Flow</name></types><version>60.0</version></Package>")
        r = sf("project", "deploy", "start" if real else "validate", *([] if real else []), "--metadata-dir", t, "-o", ORG, "--wait", "5")
    res = r.get("result") or {}; det = res.get("details", {}) if isinstance(res, dict) else {}
    f = det.get("componentFailures", []); f = f if isinstance(f, list) else [f]
    out = {"status": res.get("status") if isinstance(res, dict) else None, "failures": [{"name": x.get("fullName"), "problem": x.get("problem")} for x in f if x], "message": r.get("message")}
    (HERE / "results" / f"deploy_{name}.json").write_text(json.dumps({"flows": flows, **out}, indent=1)); return out
