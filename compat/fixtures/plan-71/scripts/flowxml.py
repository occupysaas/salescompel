"""Flow XML helpers shared by the Plan 70 probe generators (from Plan 69's gen_flows.py)."""
import os
import re


OUT = os.path.join(os.path.dirname(__file__), "..", "force-app", "main", "default", "flows")
HEAD = '<?xml version="1.0" encoding="UTF-8"?>\n<Flow xmlns="http://soap.sforce.com/2006/04/metadata">\n    <apiVersion>66.0</apiVersion>\n'
LOC = "<locationX>0</locationX><locationY>0</locationY>"
P69_UNUSED = "        <filterLogic>and</filterLogic>\n        <filters><field>Name</field><operator>StartsWith</operator><value><stringValue>P69</stringValue></value></filters>\n"


def conn(nxt):
    return f"<connector><targetReference>{nxt}</targetReference></connector>" if nxt else ""


def start(obj, first, trig_type, filters="", trig="CreateAndUpdate", extra=""):
    return f"""    <start>{LOC}
        {conn(first)}
{filters}        <object>{obj}</object>
        <recordTriggerType>{trig}</recordTriggerType>{extra}
        <triggerType>{trig_type}</triggerType>
    </start>
"""


def tail(label, order="-"):
    o = f"    <triggerOrder>{order}</triggerOrder>\n" if order != "-" else ""
    return f"""    <environments>Default</environments>
    <interviewLabel>{label} {{!$Flow.CurrentDateTime}}</interviewLabel>
    <label>{label}</label>
    <processType>AutoLaunchedFlow</processType>
    <status>Draft</status>
{o}"""


def group(body):
    """The Metadata API wants elements of one type side by side."""
    parts, order = {}, []
    for m in re.finditer(r"^    <(\w+)>.*?</\1>\n", body, re.S | re.M):
        if m.group(1) not in parts:
            order.append(m.group(1))
        parts.setdefault(m.group(1), []).append(m.group(0))
    assert sum(len(x) for v in parts.values() for x in v) == len(body), "unparsed flow XML"
    return "".join("".join(parts[k]) for k in order)


def write(name, body):
    body = group(body)
    with open(os.path.join(OUT, name + ".flow-meta.xml"), "w") as f:
        f.write(HEAD + body + "</Flow>\n")


def assign(name, ref, op, val, nxt=None):
    return f"""    <assignments><name>{name}</name><label>{name}</label>{LOC}
        <assignmentItems><assignToReference>{ref}</assignToReference><operator>{op}</operator><value>{val}</value></assignmentItems>{conn(nxt)}
    </assignments>
"""


def create(name, obj, fields, nxt=None, fault=None):
    f = f"<faultConnector><targetReference>{fault}</targetReference></faultConnector>" if fault else ""
    items = "".join(f"<inputAssignments><field>{k}</field><value>{v}</value></inputAssignments>" for k, v in fields)
    return f"""    <recordCreates><name>{name}</name><label>{name}</label>{LOC}{conn(nxt)}{f}
        {items}<object>{obj}</object><storeOutputAutomatically>true</storeOutputAutomatically>
    </recordCreates>
"""


def update_self(name, fields, nxt=None):
    items = "".join(f"<inputAssignments><field>{k}</field><value>{v}</value></inputAssignments>" for k, v in fields)
    return f"""    <recordUpdates><name>{name}</name><label>{name}</label>{LOC}{conn(nxt)}
        {items}<inputReference>$Record</inputReference>
    </recordUpdates>
"""


def update_where(name, obj, filters, fields, nxt=None):
    flt = "".join(f"<filters><field>{k}</field><operator>{op}</operator><value>{v}</value></filters>" for k, op, v in filters)
    items = "".join(f"<inputAssignments><field>{k}</field><value>{v}</value></inputAssignments>" for k, v in fields)
    return f"""    <recordUpdates><name>{name}</name><label>{name}</label>{LOC}{conn(nxt)}
        <filterLogic>and</filterLogic>{flt}{items}<object>{obj}</object>
    </recordUpdates>
"""


def ref(r):
    return f"<elementReference>{r}</elementReference>"


def s(v):
    return f"<stringValue>{v}</stringValue>"


def decision(name, rules, default=None):
    out = f"    <decisions><name>{name}</name><label>{name}</label>{LOC}{("<defaultConnector><targetReference>" + default + "</targetReference></defaultConnector>") if default else ""}<defaultConnectorLabel>Other</defaultConnectorLabel>\n"
    for rname, conds, nxt in rules:
        cs = "".join(f"<conditions><leftValueReference>{l}</leftValueReference><operator>{op}</operator><rightValue>{r}</rightValue></conditions>" for l, op, r in conds)
        out += f"        <rules><name>{rname}</name><conditionLogic>and</conditionLogic>{cs}{conn(nxt)}<label>{rname}</label></rules>\n"
    return out + "    </decisions>\n"


