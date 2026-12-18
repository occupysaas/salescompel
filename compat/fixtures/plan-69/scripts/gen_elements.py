#!/usr/bin/env python3
"""Write one after-save element probe as a new version of P65_Obs4_QueryLoop ("P69 Y").
Usage: gen_elements.py VARIANT  (assign_name | assign_prior | update_nofields | scheduled | custom_error)"""
import sys, os
sys.path.insert(0, os.path.dirname(__file__))
from gen_flows import tail, start, write, assign, s, LOC, conn

V = sys.argv[1]
extra_start = ""
if V == "assign_name":
    body = assign("X", "$Record.Name", "Assign", s("P69 renamed"))
elif V == "assign_prior":
    body = assign("X", "$Record__Prior.Name", "Assign", s("P69 renamed"))
elif V == "update_nofields":
    body = f"    <recordUpdates><name>X</name><label>X</label>{LOC}<inputReference>$Record</inputReference></recordUpdates>\n"
elif V == "scheduled":
    body = assign("X", "$Record.Name", "Assign", s("P69 renamed"))
    extra_start = "\n        <scheduledPaths><name>Later</name><label>Later</label><offsetNumber>1</offsetNumber><offsetUnit>Days</offsetUnit><recordField>CloseDate</recordField><timeSource>RecordField</timeSource></scheduledPaths>"
elif V == "custom_error":
    body = f"    <customErrors><name>X</name><label>X</label>{LOC}<customErrorMessages><errorMessage>P69 custom error</errorMessage><isFieldError>false</isFieldError></customErrorMessages></customErrors>\n"
body += tail("P69 Y " + V) + start("Opportunity", "X", "RecordAfterSave", extra=extra_start)
write("P65_Obs4_QueryLoop", body)
