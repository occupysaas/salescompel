#!/usr/bin/env python3
"""Print a Collections body. bulk.py create N PREFIX MODE LOOPS | bulk.py update IDFILE MODE LOOPS [BADINDEX BADLOOPS] [allOrNone]"""
import json, sys
a = sys.argv
if a[1] == "create":
    n, prefix, mode, loops = int(a[2]), a[3], a[4], int(a[5])
    recs = [{"attributes": {"type": "Opportunity"}, "Name": f"{prefix} {i:03d}", "StageName": "Prospecting", "CloseDate": "2027-01-31", "P68Mode__c": mode, "P65Loops__c": loops} for i in range(n)]
    print(json.dumps({"allOrNone": False, "records": recs}))
else:
    ids = [l.strip() for l in open(a[2]) if l.strip()]
    mode, loops = a[3], int(a[4])
    bad = int(a[5]) if len(a) > 5 else -1
    badloops = int(a[6]) if len(a) > 6 else loops
    aon = len(a) > 7 and a[7] == "true"
    recs = [{"attributes": {"type": "Opportunity"}, "id": i, "P68Mode__c": (a[8] if len(a) > 8 else "loop") if k == bad else mode, "P65Loops__c": badloops if k == bad else loops, "Description": "u"} for k, i in enumerate(ids)]
    print(json.dumps({"allOrNone": aon, "records": recs}))
