# Item 6: Collections with allOrNone true and false, and a Bulk 2.0 ingest
# job with failing rows.
import csv
import io
import time

import common as c

C = "Contact"
API = c.API
COLL = "/services/data/%s/composite/sobjects" % API

phone = c.rule("Phone_Required", "ISBLANK(Phone)", "Phone is required.", "Phone")
title = c.rule("Title_Required", "ISBLANK(Title)", "Title is required (top).")
c.deploy_ok(C, [phone, title])
v = c.rule_view([phone, title])


def rows(prefix):
    return [
        {"attributes": {"type": C}, "LastName": prefix + " OK", "Phone": "555-0100", "Title": "Buyer"},
        {"attributes": {"type": C}, "LastName": prefix + " No Phone", "Title": "Buyer"},
        {"attributes": {"type": C}, "LastName": prefix + " Neither"},
    ]


for flag in (True, False):
    name = "collections-allornone-%s-create" % ("true" if flag else "false")
    c.case(name, C, v, "POST", COLL, {"allOrNone": flag, "records": rows("P62 Coll %s" % flag)})

# Update through Collections: one existing record that passes, one that fails.
ok_id = c.create(C, {"LastName": "P62 Coll Upd OK", "Phone": "555-0102", "Title": "Buyer"})
bad_id = c.create(C, {"LastName": "P62 Coll Upd Bad", "Phone": "555-0103", "Title": "Buyer"})
for flag in (True, False):
    name = "collections-allornone-%s-update" % ("true" if flag else "false")
    body = {"allOrNone": flag, "records": [
        {"attributes": {"type": C}, "id": ok_id, "Department": "Ops"},
        {"attributes": {"type": C}, "id": bad_id, "Phone": None},
    ]}
    c.case(name, C, v, "PATCH", COLL, body)
c.delete(C, ok_id)
c.delete(C, bad_id)

# --- Bulk API 2.0 ingest ---
CSV = ("LastName,Phone,Title\n"
       "P62 Bulk OK,555-0104,Buyer\n"
       "P62 Bulk No Phone,,Buyer\n"
       "P62 Bulk Neither,,\n")
JOBS = "/services/data/%s/jobs/ingest" % API
st, job = c.rest("POST", JOBS, {"object": C, "operation": "insert", "contentType": "CSV",
                                "lineEnding": "LF", "columnDelimiter": "COMMA"})
assert st == 200, (st, job)
jid = job["id"]
c.track("jobs", jid)  # kept until cleanup.py has deleted its rows and the job
st, up = c.rest("PUT", JOBS + "/" + jid + "/batches", content_type="text/csv", raw_body=CSV)
assert st == 201, (st, up)
st, _ = c.rest("PATCH", JOBS + "/" + jid, {"state": "UploadComplete"})
assert st == 200, st
for _ in range(120):
    st, info = c.rest("GET", JOBS + "/" + jid)
    if info.get("state") in ("JobComplete", "Failed", "Aborted"):
        break
    time.sleep(5)
st_f, failed = c.rest("GET", JOBS + "/" + jid + "/failedResults")
st_s, succeeded = c.rest("GET", JOBS + "/" + jid + "/successfulResults")
if st_s == 200 and isinstance(succeeded, str):
    for r in csv.DictReader(io.StringIO(succeeded)):
        c.track("records", [C, r["sf__Id"]])
else:
    print("successfulResults download failed (%s); the job stays tracked for cleanup.py" % st_s)
keep = ("object", "operation", "state", "numberRecordsProcessed", "numberRecordsFailed",
        "contentType", "lineEnding", "columnDelimiter")
c.capture("bulk-insert-two-failing", C, v,
          {"method": "BULK2", "path": JOBS, "body": {"operation": "insert", "csv": CSV}},
          None, {"job": {k: info.get(k) for k in keep}, "jobId": jid,
                "failedResults": failed, "successfulResults": succeeded,
                "resultStatus": {"failedResults": st_f, "successfulResults": st_s}},
          kind="bulk", note="three rows: passes, breaks the field rule, breaks both rules")
c.destroy_rules(C, [phone, title])
