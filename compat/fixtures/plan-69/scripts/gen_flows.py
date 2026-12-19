#!/usr/bin/env python3
"""Write the Plan 69 probe flows as new versions of the five existing definitions.
Usage: gen_flows.py [ORDER_X ORDER_Y]   ("-" leaves triggerOrder out)

P65_Obs1_BeforeSave  "P69 BS"      Opportunity before-save: appends "b" to P68Tag__c.
P65_Obs2_OppStage    "P69 X"       Opportunity after-save, modes on P68Mode__c (see flow_x).
P65_Obs4_QueryLoop   "P69 Y"       Opportunity after-save: in mode "order" creates Task "P69 order Y".
P65_Obs5_SelfUpdate  "P69 AcctAS"  Account after-save: Description contains "chain" -> appends "a" to its
                                   P69 Opportunities' P68Tag__c (mutual chain with X's mode "chain").
P67_Probe            "P69 AcctBS"  Account before-save: appends "B" to Description.
Every probe matches only records whose Name starts with P69."""
import sys, os

OUT = os.path.join(os.path.dirname(__file__), "..", "force-app", "main", "default", "flows")
HEAD = '<?xml version="1.0" encoding="UTF-8"?>\n<Flow xmlns="http://soap.sforce.com/2006/04/metadata">\n    <apiVersion>66.0</apiVersion>\n'
LOC = "<locationX>0</locationX><locationY>0</locationY>"
P69 = "        <filterLogic>and</filterLogic>\n        <filters><field>Name</field><operator>StartsWith</operator><value><stringValue>P69</stringValue></value></filters>\n"


def conn(nxt):
    return f"<connector><targetReference>{nxt}</targetReference></connector>" if nxt else ""


def start(obj, first, trig_type, filters=P69, trig="CreateAndUpdate", extra=""):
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


def write(name, body):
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
    out = f"    <decisions><name>{name}</name><label>{name}</label>{LOC}{conn(default)}<defaultConnectorLabel>Other</defaultConnectorLabel>\n"
    for rname, conds, nxt in rules:
        cs = "".join(f"<conditions><leftValueReference>{l}</leftValueReference><operator>{op}</operator><rightValue>{r}</rightValue></conditions>" for l, op, r in conds)
        out += f"        <rules><name>{rname}</name><conditionLogic>and</conditionLogic>{cs}{conn(nxt)}<label>{rname}</label></rules>\n"
    return out + "    </decisions>\n"


def mode(m):
    return ("$Record.P68Mode__c", "EqualTo", s(m))


def flow_bs():
    body = assign("AppendB", "$Record.P68Tag__c", "Add", s("b"))
    write("P65_Obs1_BeforeSave", body + tail("P69 BS") + start("Opportunity", "AppendB", "RecordBeforeSave"))


def flow_x(order):
    """Modes: task (Task with $Record facts), self (Update $Record: Tag+"S", Amount+10),
    selfval (Update $Record: P65Note__c = 'flow-set', which P65_SawFlowValue refuses),
    fail (Create Contact without LastName), failfc (same with a fault connector that creates a Task
    with $Flow.FaultMessage), loop (P65Loops__c passes, Create Records of a Task each pass),
    chain (append "o" to the Account's Description), order (Task "P69 order X")."""
    body = decision("Mode", [
        ("IsTask", [mode("task")], "MakeTask"),
        ("IsSelf", [mode("self")], "SelfUpd"),
        ("IsSelfVal", [mode("selfval")], "SelfVal"),
        ("IsFail", [mode("fail")], "BadContact"),
        ("IsFailFc", [mode("failfc")], "BadContactF"),
        ("IsLoop", [mode("loop"), ("counter", "LessThan", ref("$Record.P65Loops__c"))], "LoopTask"),
        ("IsChain", [mode("chain")], "ChainAcct"),
        ("IsOrder", [mode("order")], "OrderTask"),
    ])
    body += assign("Inc", "counter", "Add", "<numberValue>1</numberValue>", nxt="Mode")
    body += create("MakeTask", "Task", [("Subject", ref("facts")), ("WhatId", ref("$Record.Id"))])
    body += create("BadContact", "Contact", [("FirstName", s("P69 no last"))])
    body += create("BadContactF", "Contact", [("FirstName", s("P69 no last"))], fault="FaultTask")
    body += create("FaultTask", "Task", [("Subject", ref("faultText")), ("WhatId", ref("$Record.Id"))])
    body += create("LoopTask", "Task", [("Subject", s("P69 loop")), ("WhatId", ref("$Record.Id"))], nxt="Inc")
    body += create("OrderTask", "Task", [("Subject", s("P69 order X")), ("WhatId", ref("$Record.Id"))])
    body += update_self("SelfUpd", [("P68Tag__c", ref("tagS")), ("Amount", ref("amt10"))])
    body += update_self("SelfVal", [("P65Note__c", s("flow-set"))])
    body += update_where("ChainAcct", "Account", [("Id", "EqualTo", ref("$Record.AccountId"))], [("Description", ref("descO"))])
    body += """    <formulas><name>facts</name><dataType>String</dataType><expression>"P69|" &amp; {!$Record.Id} &amp; "|" &amp; TEXT({!$Record.CreatedDate}) &amp; "|" &amp; TEXT({!$Record.LastModifiedDate}) &amp; "|" &amp; {!$Record.P68Tag__c} &amp; "|" &amp; TEXT({!$Record__Prior.Amount}) &amp; "|" &amp; {!$Record__Prior.Id}</expression></formulas>
    <formulas><name>tagS</name><dataType>String</dataType><expression>{!$Record.P68Tag__c} &amp; "S"</expression></formulas>
    <formulas><name>amt10</name><dataType>Currency</dataType><expression>BLANKVALUE({!$Record.Amount}, 0) + 10</expression><scale>2</scale></formulas>
    <formulas><name>descO</name><dataType>String</dataType><expression>{!$Record.Account.Description} &amp; "o"</expression></formulas>
    <formulas><name>faultText</name><dataType>String</dataType><expression>LEFT("F:" &amp; {!$Flow.FaultMessage}, 250)</expression></formulas>
"""
    body += tail("P69 X", order) + start("Opportunity", "Mode", "RecordAfterSave")
    body += "    <variables><name>counter</name><dataType>Number</dataType><isCollection>false</isCollection><isInput>false</isInput><isOutput>false</isOutput><scale>0</scale><value><numberValue>0</numberValue></value></variables>\n"
    write("P65_Obs2_OppStage", body)


def flow_y(order):
    body = decision("Mode", [("IsOrder", [mode("order")], "OrderTask")])
    body += create("OrderTask", "Task", [("Subject", s("P69 order Y")), ("WhatId", ref("$Record.Id"))])
    write("P65_Obs4_QueryLoop", body + tail("P69 Y", order) + start("Opportunity", "Mode", "RecordAfterSave"))


def flow_acct_as():
    filt = P69 + "        <filters><field>Description</field><operator>Contains</operator><value><stringValue>chain</stringValue></value></filters>\n"
    body = update_where("TouchOpps", "Opportunity", [("AccountId", "EqualTo", ref("$Record.Id")), ("Name", "StartsWith", s("P69"))], [("P68Tag__c", s("a"))])
    write("P65_Obs5_SelfUpdate", body + tail("P69 AcctAS") + start("Account", "TouchOpps", "RecordAfterSave", filters=filt.replace("<filterLogic>and</filterLogic>", "<filterLogic>and</filterLogic>")))


def flow_acct_bs():
    body = assign("AppendB", "$Record.Description", "Add", s("B"))
    write("P67_Probe", body + tail("P69 AcctBS") + start("Account", "AppendB", "RecordBeforeSave"))


if __name__ == "__main__":
    ox = sys.argv[1] if len(sys.argv) > 1 else "-"
    oy = sys.argv[2] if len(sys.argv) > 2 else "-"
    flow_bs(); flow_x(ox); flow_y(oy); flow_acct_as(); flow_acct_bs()
