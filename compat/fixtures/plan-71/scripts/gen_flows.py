#!/usr/bin/env python3
"""Write Plan 71's probes as new versions of existing definitions.

gen_flows.py child            P65_Obs5_SelfUpdate, "P71 Child": autolaunched, no trigger.
                              Inputs mode, text, num; outputs outText, outNum, outNull.
                              mode "fail" creates an Account, then a Contact without LastName.
                              mode "query" runs one Get Records.
gen_flows.py parent VARIANT   P67_Probe, "P71 <variant>": see VARIANTS.
"""
import sys
from flowxml import LOC, assign, conn, create, decision, ref, s, write

CHILD = "P65_Obs5_SelfUpdate"


def tail(label):
    return f"""    <environments>Default</environments>
    <interviewLabel>{label} {{!$Flow.CurrentDateTime}}</interviewLabel>
    <label>{label}</label>
    <processType>AutoLaunchedFlow</processType>
    <status>Draft</status>
"""


def var(name, typ="String", inp=False, out=False, value=None):
    v = f"<value>{value}</value>" if value else ""
    sc = "<scale>2</scale>" if typ == "Number" else ""
    return (f"    <variables><name>{name}</name><dataType>{typ}</dataType><isCollection>false</isCollection>"
            f"<isInput>{str(inp).lower()}</isInput><isOutput>{str(out).lower()}</isOutput>{sc}{v}</variables>\n")


def start(first):
    return f"    <start>{LOC}{conn(first)}</start>\n"


def get_account(name, nxt=None):
    return (f"    <recordLookups><name>{name}</name><label>{name}</label>{LOC}<assignNullValuesIfNoRecordsFound>false</assignNullValuesIfNoRecordsFound>{conn(nxt)}"
            f"<filterLogic>and</filterLogic><filters><field>Name</field><operator>StartsWith</operator><value>{s('P71')}</value></filters>"
            f"<getFirstRecordOnly>true</getFirstRecordOnly><object>Account</object><storeOutputAutomatically>true</storeOutputAutomatically></recordLookups>\n")


def subflow(name="Call", flow=CHILD, inputs=(), outputs=(), nxt=None, auto=False, fault=None):
    i = "".join(f"<inputAssignments><name>{n}</name><value>{v}</value></inputAssignments>" for n, v in inputs)
    o = "".join(f"<outputAssignments><assignToReference>{t}</assignToReference><name>{n}</name></outputAssignments>" for n, t in outputs)
    a = "<storeOutputAutomatically>true</storeOutputAutomatically>" if auto else ""
    f = f"<faultConnector><targetReference>{fault}</targetReference></faultConnector>" if fault else ""
    return f"    <subflows><name>{name}</name><label>{name}</label>{LOC}{conn(nxt)}{f}<flowName>{flow}</flowName>{i}{o}{a}</subflows>\n"


def action(name="Mail", typ="emailSimple", act=None, inputs=(), nxt=None, fault=None, auto=False):
    i = "".join(f"<inputParameters><name>{n}</name><value>{v}</value></inputParameters>" for n, v in inputs)
    f = f"<faultConnector><targetReference>{fault}</targetReference></faultConnector>" if fault else ""
    a = "<storeOutputAutomatically>true</storeOutputAutomatically>" if auto else ""
    return (f"    <actionCalls><name>{name}</name><label>{name}</label>{LOC}<actionName>{act or typ}</actionName><actionType>{typ}</actionType>"
            f"{conn(nxt)}{f}<flowTransactionModel>CurrentTransaction</flowTransactionModel>{i}{a}</actionCalls>\n")


def child():
    body = assign("Echo", "outText", "Assign", ref("text")) + assign("Set_Num", "outNum", "Assign", ref("num"), "Route")
    body = body.replace("</assignmentItems>\n", "</assignmentItems><connector><targetReference>Set_Num</targetReference></connector>\n", 1) if "Set_Num</target" not in body else body
    body += decision("Route", [("isFail", [("mode", "EqualTo", s("fail"))], "Kept_Account"),
                               ("isQuery", [("mode", "EqualTo", s("query"))], "Child_Get")])
    body += create("Kept_Account", "Account", [("Name", s("P71 child wrote {!text}"))], "Bad_Contact")
    body += create("Bad_Contact", "Contact", [("FirstName", s("P71"))])
    body += get_account("Child_Get")
    body += tail("P71 Child") + start("Echo")
    body += var("mode", inp=True) + var("text", inp=True) + var("num", "Number", inp=True)
    body += var("outText", out=True) + var("outNum", "Number", out=True) + var("outNull", out=True) + var("hidden")
    write(CHILD, body)


SAFE = [("text", s("hello"))]
USER_MAIL = [("emailAddresses", ref("$User.Email")), ("emailSubject", s("P71 probe")), ("emailBody", s("P71 probe body"))]
MODES = [("mode", ref("mode")), ("text", ref("text")), ("num", ref("num"))]
OUT = [("outText", "gotText"), ("outNum", "gotNum")]
MSG = assign("Caught", "faultText", "Assign", ref("$Flow.FaultMessage"), "After")
AFTER = create("After", "Account", [("Name", s("P71 parent after"))])
BEFORE = create("Before", "Account", [("Name", s("P71 parent before {!text}"))], "Call")
VARS = (var("mode", inp=True) + var("text", inp=True) + var("num", "Number", inp=True) + var("gotText", out=True)
        + var("gotNum", "Number", out=True) + var("faultText", out=True))
VARIANTS = {
    # activation
    "missing": ("Call", subflow(flow="P71_Nowhere")),
    "triggered": ("Call", subflow(flow="P65_Obs2_OppStage")),
    "badinput": ("Call", subflow(inputs=[("nope", s("x"))])),
    "noninput": ("Call", subflow(inputs=[("hidden", s("x"))])),
    "badoutput": ("Call", subflow(outputs=[("nope", "gotText")])),
    "typemismatch": ("Call", subflow(inputs=[("num", s("abc"))])),
    "self": ("Call", subflow(flow="P67_Probe")),
    "faultconn": ("Call", subflow(inputs=SAFE, fault="Caught") + MSG + AFTER),
    "auto_outputs": ("Call", subflow(inputs=SAFE, auto=True, nxt="Use") + assign("Use", "gotText", "Assign", ref("Call.Outputs.outText"))),
    "auto_plain": ("Call", subflow(inputs=SAFE, auto=True, nxt="Use") + assign("Use", "gotText", "Assign", ref("Call.outText"))),
    "mail_norecipient": ("Mail", action(inputs=USER_MAIL[1:])),
    "mail_nosubject": ("Mail", action(inputs=[USER_MAIL[0], USER_MAIL[2]])),
    "mail_badinput": ("Mail", action(inputs=USER_MAIL + [("nope", s("x"))])),
    # run
    "run": ("Before", BEFORE + subflow(inputs=MODES, outputs=OUT, nxt="After") + AFTER),
    "mail_ok": ("Mail", action(inputs=USER_MAIL, nxt="After") + AFTER),
    "mail_rollback": ("Mail", action(inputs=USER_MAIL, nxt="Bad") + create("Bad", "Contact", [("FirstName", s("P71"))])),
    "mail_bad": ("Mail", action(inputs=[("emailAddresses", s("not-an-address"))] + USER_MAIL[1:], fault="Caught") + MSG + AFTER),
}


def parent(v):
    first, body = VARIANTS[v]
    write("P67_Probe", body + tail("P71 " + v) + start(first) + VARS)


if __name__ == "__main__":
    child() if sys.argv[1] == "child" else parent(sys.argv[2])
