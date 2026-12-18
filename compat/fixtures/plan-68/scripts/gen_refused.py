#!/usr/bin/env python3
"""Write one refused-element probe as a new version of P65_Obs4_QueryLoop: gen_refused.py KIND STATUS"""
import sys, os
sys.path.insert(0, os.path.dirname(__file__))
import gen_flows as g
L = g.LOC
KINDS = {
 "recordCreates": f'<recordCreates><name>X</name><label>X</label>{L}<inputAssignments><field>Name</field><value><stringValue>P68 X</stringValue></value></inputAssignments><object>Account</object><storeOutputAutomatically>true</storeOutputAutomatically></recordCreates>',
 "recordDeletes": f'<recordDeletes><name>X</name><label>X</label>{L}<filterLogic>and</filterLogic><filters><field>Name</field><operator>EqualTo</operator><value><stringValue>P68 none</stringValue></value></filters><object>Account</object></recordDeletes>',
 "recordUpdatesRecord": f'<recordUpdates><name>X</name><label>X</label>{L}<inputReference>$Record</inputReference></recordUpdates>',
 "recordUpdatesRecordSet": f'<recordUpdates><name>X</name><label>X</label>{L}<inputAssignments><field>Description</field><value><stringValue>via-update</stringValue></value></inputAssignments><inputReference>$Record</inputReference></recordUpdates>',
 "recordUpdatesFilter": f'<recordUpdates><name>X</name><label>X</label>{L}<filterLogic>and</filterLogic><filters><field>Name</field><operator>EqualTo</operator><value><stringValue>P68 none</stringValue></value></filters><inputAssignments><field>Description</field><value><stringValue>x</stringValue></value></inputAssignments><object>Account</object></recordUpdates>',
 "actionCalls": f'<actionCalls><name>X</name><label>X</label>{L}<actionName>chatterPost</actionName><actionType>chatterPost</actionType><inputParameters><name>text</name><value><stringValue>x</stringValue></value></inputParameters><inputParameters><name>subjectNameOrId</name><value><elementReference>$User.Id</elementReference></value></inputParameters></actionCalls>',
 "subflows": f'<subflows><name>X</name><label>X</label>{L}<flowName>P67_Probe</flowName></subflows>',
 "screens": f'<screens><name>X</name><label>X</label>{L}<allowBack>true</allowBack><allowFinish>true</allowFinish><allowPause>false</allowPause><showFooter>true</showFooter><showHeader>true</showHeader></screens>',
 "customErrors": f'<customErrors><name>X</name><label>X</label>{L}<customErrorMessages><errorMessage>P68 custom error</errorMessage><isFieldError>false</isFieldError></customErrorMessages></customErrors>',
 "loops": f'<loops><name>X</name><label>X</label>{L}<collectionReference>accts</collectionReference><iterationOrder>Asc</iterationOrder></loops><variables><name>accts</name><dataType>SObject</dataType><isCollection>true</isCollection><isInput>false</isInput><isOutput>false</isOutput><objectType>Account</objectType></variables>',
 "assignPrior": f'<assignments><name>X</name><label>X</label>{L}<assignmentItems><assignToReference>$Record__Prior.Name</assignToReference><operator>Assign</operator><value><stringValue>x</stringValue></value></assignmentItems></assignments>',
 "assignReadOnly": f'<assignments><name>X</name><label>X</label>{L}<assignmentItems><assignToReference>$Record.ExpectedRevenue</assignToReference><operator>Assign</operator><value><numberValue>1</numberValue></value></assignmentItems></assignments>',
 "assignId": f'<assignments><name>X</name><label>X</label>{L}<assignmentItems><assignToReference>$Record.Id</assignToReference><operator>Assign</operator><value><stringValue>006000000000000AAA</stringValue></value></assignmentItems></assignments>',
 "assignUnknown": f'<assignments><name>X</name><label>X</label>{L}<assignmentItems><assignToReference>$Record.NoSuch__c</assignToReference><operator>Assign</operator><value><stringValue>x</stringValue></value></assignmentItems></assignments>',
 "assignRecordWhole": f'<assignments><name>X</name><label>X</label>{L}<assignmentItems><assignToReference>$Record</assignToReference><operator>Assign</operator><value><elementReference>$Record__Prior</elementReference></value></assignmentItems></assignments>',
}
SCHED = '<scheduledPaths><name>Later</name><label>Later</label><offsetNumber>1</offsetNumber><offsetUnit>Hours</offsetUnit><timeSource>RecordTriggerEvent</timeSource></scheduledPaths>'
kind, status = sys.argv[1], sys.argv[2]
if kind == "scheduledPaths":
    body = g.append("C") + g.tail("P68 C") + g.start("Opportunity", "AppendC", g.NAME_P68, extra="\n        " + SCHED)
else:
    body = g.append("C", "X") + "    " + KINDS[kind] + "\n" + g.tail("P68 C") + g.start("Opportunity", "AppendC", g.NAME_P68)
body = body.replace("<status>Draft</status>", f"<status>{status}</status>")
g.write("P65_Obs4_QueryLoop", body)
