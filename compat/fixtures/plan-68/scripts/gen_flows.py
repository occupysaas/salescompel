#!/usr/bin/env python3
"""Write the Plan 68 probe flows. Usage: gen_flows.py ORDER_A ORDER_B ORDER_C [E_VARIANT]
An order of "-" leaves triggerOrder out. E_VARIANT picks flow E's entry condition."""
import sys, os

OUT = os.path.join(os.path.dirname(__file__), "..", "force-app", "main", "default", "flows")
HEAD = '<?xml version="1.0" encoding="UTF-8"?>\n<Flow xmlns="http://soap.sforce.com/2006/04/metadata">\n    <apiVersion>66.0</apiVersion>\n'
LOC = "<locationX>0</locationX><locationY>0</locationY>"

def append(letter, nxt=None):
    c = f'<connector><targetReference>{nxt}</targetReference></connector>' if nxt else ""
    return f"""    <assignments><name>Append{letter}</name><label>Append{letter}</label>{LOC}
        <assignmentItems><assignToReference>$Record.P68Tag__c</assignToReference><operator>Add</operator><value><stringValue>{letter}</stringValue></value></assignmentItems>{c}
    </assignments>
"""

def start(obj, first, filters, trig="CreateAndUpdate", extra=""):
    return f"""    <start>{LOC}
        <connector><targetReference>{first}</targetReference></connector>
{filters}        <object>{obj}</object>
        <recordTriggerType>{trig}</recordTriggerType>{extra}
        <triggerType>RecordBeforeSave</triggerType>
    </start>
"""

NAME_P68 = "        <filterLogic>and</filterLogic>\n        <filters><field>Name</field><operator>StartsWith</operator><value><stringValue>P68</stringValue></value></filters>\n"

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

def flow_a(order):
    # Appends A; in mode "access" also sets a field the user can't read and one the user can't edit.
    body = append("A", "Access")
    body += f"""    <assignments><name>SetAccess</name><label>SetAccess</label>{LOC}
        <assignmentItems><assignToReference>$Record.P68Hidden__c</assignToReference><operator>Assign</operator><value><stringValue>hid</stringValue></value></assignmentItems>
        <assignmentItems><assignToReference>$Record.P68ReadOnly__c</assignToReference><operator>Assign</operator><value><stringValue>ro</stringValue></value></assignmentItems>
    </assignments>
    <decisions><name>Access</name><label>Access</label>{LOC}<defaultConnectorLabel>No</defaultConnectorLabel>
        <rules><name>IsAccess</name><conditionLogic>and</conditionLogic>
            <conditions><leftValueReference>$Record.P68Mode__c</leftValueReference><operator>EqualTo</operator><rightValue><stringValue>access</stringValue></rightValue></conditions>
            <connector><targetReference>SetAccess</targetReference></connector><label>IsAccess</label></rules>
    </decisions>
"""
    body += tail("P68 Z A", order) + start("Opportunity", "AppendA", NAME_P68)
    write("P65_Obs1_BeforeSave", body)

def flow_b(order):
    # Appends B. Mode "lookup": one Get Records. Mode "loop": Get Records P65Loops__c times.
    # Mode "loopfault": the same loop on an element with a fault connector.
    body = append("B", "Mode")
    body += f"""    <assignments><name>Inc</name><label>Inc</label>{LOC}
        <assignmentItems><assignToReference>counter</assignToReference><operator>Add</operator><value><numberValue>1</numberValue></value></assignmentItems>
        <connector><targetReference>Mode</targetReference></connector>
    </assignments>
    <assignments><name>OnFault</name><label>OnFault</label>{LOC}
        <assignmentItems><assignToReference>$Record.P68Tag__c</assignToReference><operator>Add</operator><value><elementReference>faultText</elementReference></value></assignmentItems>
    </assignments>
    <assignments><name>Found</name><label>Found</label>{LOC}
        <assignmentItems><assignToReference>$Record.P68Tag__c</assignToReference><operator>Add</operator><value><stringValue>L</stringValue></value></assignmentItems>
    </assignments>
    <assignments><name>Div</name><label>Div</label>{LOC}
        <assignmentItems><assignToReference>counter</assignToReference><operator>Assign</operator><value><elementReference>divided</elementReference></value></assignmentItems>
    </assignments>
    <decisions><name>Mode</name><label>Mode</label>{LOC}<defaultConnectorLabel>Done</defaultConnectorLabel>
        <rules><name>IsLookup</name><conditionLogic>and</conditionLogic>
            <conditions><leftValueReference>$Record.P68Mode__c</leftValueReference><operator>EqualTo</operator><rightValue><stringValue>lookup</stringValue></rightValue></conditions>
            <connector><targetReference>GetOnce</targetReference></connector><label>IsLookup</label></rules>
        <rules><name>IsLoop</name><conditionLogic>and</conditionLogic>
            <conditions><leftValueReference>$Record.P68Mode__c</leftValueReference><operator>EqualTo</operator><rightValue><stringValue>loop</stringValue></rightValue></conditions>
            <conditions><leftValueReference>counter</leftValueReference><operator>LessThan</operator><rightValue><elementReference>$Record.P65Loops__c</elementReference></rightValue></conditions>
            <connector><targetReference>GetLoop</targetReference></connector><label>IsLoop</label></rules>
        <rules><name>IsLoopFault</name><conditionLogic>and</conditionLogic>
            <conditions><leftValueReference>$Record.P68Mode__c</leftValueReference><operator>EqualTo</operator><rightValue><stringValue>loopfault</stringValue></rightValue></conditions>
            <conditions><leftValueReference>counter</leftValueReference><operator>LessThan</operator><rightValue><elementReference>$Record.P65Loops__c</elementReference></rightValue></conditions>
            <connector><targetReference>GetLoopF</targetReference></connector><label>IsLoopFault</label></rules>
        <rules><name>IsDiv</name><conditionLogic>and</conditionLogic>
            <conditions><leftValueReference>$Record.P68Mode__c</leftValueReference><operator>EqualTo</operator><rightValue><stringValue>div</stringValue></rightValue></conditions>
            <connector><targetReference>Div</targetReference></connector><label>IsDiv</label></rules>
    </decisions>
    <formulas><name>divided</name><dataType>Number</dataType><expression>1 / {{!$Record.P65Loops__c}}</expression><scale>2</scale></formulas>
    <formulas><name>faultText</name><dataType>String</dataType><expression>"F:" &amp; {{!$Flow.FaultMessage}}</expression></formulas>
"""
    def lookup(name, nxt, fault=False):
        f = '<faultConnector><targetReference>OnFault</targetReference></faultConnector>' if fault else ""
        return f"""    <recordLookups><name>{name}</name><label>{name}</label>{LOC}
        <assignNullValuesIfNoRecordsFound>false</assignNullValuesIfNoRecordsFound>
        <connector><targetReference>{nxt}</targetReference></connector>{f}
        <filterLogic>and</filterLogic>
        <filters><field>Name</field><operator>EqualTo</operator><value><stringValue>P68 Anchor</stringValue></value></filters>
        <getFirstRecordOnly>true</getFirstRecordOnly><object>Account</object><storeOutputAutomatically>true</storeOutputAutomatically>
    </recordLookups>
"""
    body += tail("P68 B", order) + lookup("GetLoop", "Inc") + lookup("GetLoopF", "Inc", True) + lookup("GetOnce", "Found")
    body += start("Opportunity", "AppendB", NAME_P68)
    body += "    <variables><name>counter</name><dataType>Number</dataType><isCollection>false</isCollection><isInput>false</isInput><isOutput>false</isOutput><scale>0</scale><value><numberValue>0</numberValue></value></variables>\n"
    write("P65_Obs2_OppStage", body)

def flow_c(order):
    write("P65_Obs4_QueryLoop", append("C") + tail("P68 C", order) + start("Opportunity", "AppendC", NAME_P68))

E_VARIANTS = {
    # name: (filters xml, extra start xml)
    "and": ("        <filterLogic>and</filterLogic>\n        <filters><field>Name</field><operator>StartsWith</operator><value><stringValue>P68</stringValue></value></filters>\n        <filters><field>P68Mode__c</field><operator>EqualTo</operator><value><stringValue>e</stringValue></value></filters>\n", ""),
    "andreq": ("        <filterLogic>and</filterLogic>\n        <filters><field>Name</field><operator>StartsWith</operator><value><stringValue>P68</stringValue></value></filters>\n        <filters><field>P68Mode__c</field><operator>EqualTo</operator><value><stringValue>e</stringValue></value></filters>\n", "\n        <doesRequireRecordChangedToMeetCriteria>true</doesRequireRecordChangedToMeetCriteria>"),
    "custom": ("        <filterLogic>1 AND (2 OR 3)</filterLogic>\n        <filters><field>Name</field><operator>StartsWith</operator><value><stringValue>P68</stringValue></value></filters>\n        <filters><field>P68Mode__c</field><operator>EqualTo</operator><value><stringValue>e</stringValue></value></filters>\n        <filters><field>Amount</field><operator>IsChanged</operator><value><booleanValue>true</booleanValue></value></filters>\n", ""),
    "formula": ("", "\n        <filterFormula>AND(BEGINS({!$Record.Name}, \"P68\"), {!$Record.P68Mode__c} = \"e\", ISCHANGED({!$Record.Amount}))</filterFormula>"),
    "formulareq": ("", "\n        <doesRequireRecordChangedToMeetCriteria>true</doesRequireRecordChangedToMeetCriteria>\n        <filterFormula>AND(BEGINS({!$Record.Name}, \"P68\"), {!$Record.P68Mode__c} = \"e\")</filterFormula>"),
}

def flow_e(variant):
    filters, extra = E_VARIANTS[variant]
    write("P65_Obs5_SelfUpdate", append("E") + tail("P68 E", "2000") + start("Opportunity", "AppendE", filters, extra=extra))

def flow_acct():
    body = f"""    <assignments><name>SetDesc</name><label>SetDesc</label>{LOC}
        <assignmentItems><assignToReference>$Record.Description</assignToReference><operator>Assign</operator><value><elementReference>desc</elementReference></value></assignmentItems>
    </assignments>
    <formulas><name>desc</name><dataType>String</dataType><expression>"flow:" &amp; TEXT({{!$Record.P65Total__c}})</expression></formulas>
"""
    body += tail("P68 Acct") + start("Account", "SetDesc", NAME_P68)
    write("P67_Probe", body)

if __name__ == "__main__":
    a, b, c = sys.argv[1:4]
    flow_a(a); flow_b(b); flow_c(c)
    flow_e(sys.argv[4] if len(sys.argv) > 4 else "and")
    flow_acct()
