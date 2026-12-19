#!/usr/bin/env python3
"""Write the Plan 70 probe flows as new versions of existing definitions.

Usage:
  gen_flows.py paths MARK            P65_Obs2_OppStage "P70 Paths": Opportunity after-save, created or
                                     updated, only when updated to meet Name StartsWith P70 and
                                     P68Mode__c = path. No immediate path. Scheduled paths:
                                       T1  1 minute after the trigger; Description containing "fail"
                                           creates a Contact without LastName (fault), else a Task.
                                       F1  1 minute after P70When__c: Task.
                                       A1  run asynchronously: Task.
                                     Every Task subject is facts(path) and carries MARK (version marker).
  gen_flows.py sched FREQ DATE TIME  P65_Obs4_QueryLoop "P70 Sched": schedule-triggered, Opportunity
                                     records whose Name starts with P70S; creates a Task per record.
  gen_flows.py probe VARIANT         P67_Probe "P70 R <variant>": activation probes (see VARIANTS).
"""
import sys
from flowxml import LOC, conn, create, decision, ref, s, write


def tail(label):
    return f"""    <environments>Default</environments>
    <interviewLabel>{label} {{!$Flow.CurrentDateTime}}</interviewLabel>
    <label>{label}</label>
    <processType>AutoLaunchedFlow</processType>
    <status>Draft</status>
"""


def filt(*conds, logic="and"):
    out = f"        <filterLogic>{logic}</filterLogic>\n"
    for f, op, v in conds:
        out += f"        <filters><field>{f}</field><operator>{op}</operator><value>{v}</value></filters>\n"
    return out


def path(name, first, unit="Minutes", n=1, source="RecordTriggerEvent", field=None, async_=False, batch=None):
    if async_:
        return f"        <scheduledPaths>{conn(first)}<pathType>AsyncAfterCommit</pathType></scheduledPaths>\n"
    b = f"<maxBatchSize>{batch}</maxBatchSize>" if batch is not None else ""
    fld = f"<recordField>{field}</recordField>" if field else ""
    return (f"        <scheduledPaths><name>{name}</name>{conn(first)}<label>{name}</label>{b}"
            f"<offsetNumber>{n}</offsetNumber><offsetUnit>{unit}</offsetUnit>{fld}<timeSource>{source}</timeSource></scheduledPaths>\n")


def start(obj, filters="", trig="CreateAndUpdate", trig_type="RecordAfterSave", require=True, paths="", first=None,
          schedule="", formula=None):
    req = "<doesRequireRecordChangedToMeetCriteria>true</doesRequireRecordChangedToMeetCriteria>" if require else ""
    fm = f"<filterFormula>{formula}</filterFormula>" if formula else ""
    o = f"<object>{obj}</object>" if obj else ""
    rt = f"<recordTriggerType>{trig}</recordTriggerType>" if trig else ""
    return f"""    <start>{LOC}{conn(first)}{req}{fm}
{filters}        {o}{rt}{schedule}
{paths}        <triggerType>{trig_type}</triggerType>
    </start>
"""


FACTS = ('"P70|{p}|{mark}|" &amp; {{!$Record.Id}} &amp; "|" &amp; TEXT({{!$Flow.CurrentDateTime}}) &amp; "|" &amp; '
         '{{!$Record.Name}} &amp; "|" &amp; {{!$Record.Description}} &amp; "|" &amp; TEXT({{!$Record.Amount}}) &amp; "|" &amp; '
         'TEXT({{!$Record.P70When__c}}) &amp; "|" &amp; {{!$User.Username}}')


def facts(p, mark):
    return f"    <formulas><name>facts{p}</name><dataType>String</dataType><expression>LEFT({FACTS.format(p=p, mark=mark)}, 255)</expression></formulas>\n"


def task(name, p):
    return create(name, "Task", [("Subject", ref(f"facts{p}")), ("WhatId", ref("$Record.Id"))])


def flow_paths(mark):
    body = decision("T1Mode", [("IsFail", [("$Record.Description", "Contains", s("fail"))], "BadContact")], default="T1Task")
    body += create("BadContact", "Contact", [("FirstName", s("P70 no last"))])
    body += task("T1Task", "T1") + task("F1Task", "F1") + task("A1Task", "A1")
    body += facts("T1", mark) + facts("F1", mark) + facts("A1", mark)
    paths = path("T1", "T1Mode") + path("F1", "F1Task", source="RecordField", field="P70When__c") + path("A1", "A1Task", async_=True)
    f = filt(("Name", "StartsWith", s("P70")), ("P68Mode__c", "EqualTo", s("path")))
    write("P65_Obs2_OppStage", body + tail("P70 Paths") + start("Opportunity", f, paths=paths))


def flow_sched(freq, date, time_):
    body = task("STask", "S") + facts("S", freq)
    sch = f"<schedule><frequency>{freq}</frequency><startDate>{date}</startDate><startTime>{time_}</startTime></schedule>"
    f = filt(("Name", "StartsWith", s("P70S")))
    write("P65_Obs4_QueryLoop", body + tail("P70 Sched") + start("Opportunity", f, trig=None, trig_type="Scheduled",
                                                                   require=False, first="STask", schedule=sch))


def probe(v):
    """Activation probes on P67_Probe. Each is a variant of a one-path Opportunity after-save flow."""
    body = task("PTask", "P") + facts("P", v)
    f = filt(("Name", "StartsWith", s("P70R")))
    kw = dict(filters=f)
    p = dict(name="P1", first="PTask")
    if v == "trig_every":           # trigger-time path, created or updated, every time conditions are met
        kw["require"] = False
    elif v == "field_every":        # field-time path, every time
        kw["require"] = False; p.update(source="RecordField", field="P70When__c")
    elif v == "trig_create_nocond":  # trigger-time path, created only, no conditions
        kw.update(trig="Create", require=False, filters="")
    elif v == "trig_update_only":   # updated only, only when updated to meet
        kw["trig"] = "Update"
    elif v == "trig_update_every":
        kw.update(trig="Update", require=False)
    elif v == "delete":
        kw.update(trig="Delete", require=False)
    elif v in ("unit_bogus", "unit_years"):
        p["unit"] = v.split("_")[1].capitalize()
    elif v == "formula_rt":           # record-triggered entry formula, for comparison with sched_*_formula
        kw.update(filters="", formula="BEGINS({!$Record.Name}, 'P70R')")
    elif v == "unit_weeks":
        p["unit"] = "Weeks"
    elif v in ("unit_hours", "unit_days", "unit_months"):
        p.update(unit=v.split("_")[1].capitalize(), source="RecordField", field="CloseDate")
    elif v == "text_field":
        p.update(source="RecordField", field="Name")
    elif v == "date_field_minutes":
        p.update(source="RecordField", field="CloseDate")
    elif v == "trig_before":
        p["n"] = -1
    elif v == "field_before":
        p.update(n=-1, source="RecordField", field="P70When__c")
    elif v == "zero":
        p["n"] = 0
    elif v == "big":
        p["n"] = 1000000
    elif v == "batch_201":
        p["batch"] = 201
    elif v == "batch_0":
        p["batch"] = 0
    elif v == "batch_50":
        p["batch"] = 50
    elif v == "prior":
        body = create("PTask", "Task", [("Subject", ref("$Record__Prior.Name")), ("WhatId", ref("$Record.Id"))]) + facts("P", v)
    elif v == "before_save":
        kw["trig_type"] = "RecordBeforeSave"
    elif v == "two_async":
        kw["paths_extra"] = path("A2", "PTask", async_=True)
        p = None
    elif v.startswith("sched_"):     # sched_<Frequency>[_noobj|_formula]
        parts = v.split("_")
        sch = f"<schedule><frequency>{parts[1]}</frequency><startDate>2027-01-02</startDate><startTime>09:00:00.000Z</startTime></schedule>"
        obj, fl, fm = "Opportunity", filt(("Name", "StartsWith", s("P70R"))), None
        if "noobj" in parts:
            obj, fl = None, ""
            body = create("PTask", "Task", [("Subject", s("P70 noobj"))])
        if "formula" in parts:
            fl, fm = "", "BEGINS({!$Record.Name}, 'P70R')"
        write("P67_Probe", body + tail("P70 R " + v) + start(obj, fl, trig=None, trig_type="Scheduled", require=False,
                                                              first="PTask", schedule=sch, formula=fm))
        return
    else:
        raise SystemExit("unknown variant " + v)
    extra = kw.pop("paths_extra", "")
    paths = (path(**p) if p else "") + extra
    if v == "two_async":
        paths = path("A1", "PTask", async_=True) + extra
    write("P67_Probe", body + tail("P70 R " + v) + start("Opportunity", paths=paths, **kw))


if __name__ == "__main__":
    a = sys.argv[1:]
    {"paths": lambda: flow_paths(a[1]), "sched": lambda: flow_sched(a[1], a[2], a[3]), "probe": lambda: probe(a[1])}[a[0]]()
