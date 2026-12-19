#!/usr/bin/env python3
"""Plan 73 time-trigger probes. Usage: timed.py start|check|off. The rules stay
active between start and off; the queue is read on Setup's Time-Based Workflow page."""
import json, subprocess, sys
from concurrent.futures import ThreadPoolExecutor
from run import create, update, get, call, say, use, off, OPP, LOG
from wf import HERE, ORG, rule, upd, NAME, FU, timed
def app(n, t): return upd(n, "NextStep", "Formula", formula=f"NextStep &amp; &quot;{t}&quot;")
R = lambda n, trig, pre, t: rule(n, trig, NAME(pre), timed=t)
PARTS = [app("P73_W1", "w1"), app("P73_W2", "w2"), app("P73_W3", "w3"), app("P73_W4", "w4"), app("P73_W5", "w5"),
  R("P73 W1 create", "onCreateOnly", "P73W1", timed(1, actions=FU("P73_W1"))),
  R("P73 W2 date", "onCreateOrTriggeringUpdate", "P73W2", timed(-1, "Days", "Opportunity.CloseDate", FU("P73_W2"))),
  R("P73 W3 now", "onCreateOrTriggeringUpdate", "P73W3", timed(0, actions=FU("P73_W3"))),
  R("P73 W4 deact", "onCreateOrTriggeringUpdate", "P73W4", timed(1, actions=FU("P73_W4"))),
  R("P73 W5 trig", "onCreateOrTriggeringUpdate", "P73W5", timed(1, actions=FU("P73_W5")))]
OBJ = {"Opportunity": PARTS}; STATE = HERE / "results" / "timed_ids.json"
def start():
    use("timed_start", OBJ); ids = {}
    def mk(key, name, **f): ids[key] = create("Opportunity", Name=name, **{**OPP, **f})
    mk("create keep", "P73W1 keep"); mk("create stops matching", "P73W1 stop"); mk("create stops then matches", "P73W1 back"); mk("create deleted", "P73W1 del")
    mk("date future", "P73W2 future"); mk("date moved", "P73W2 moved"); mk("date past", "P73W2 past", CloseDate="2026-12-01"); mk("date today", "P73W2 today", CloseDate="2026-12-19")
    mk("zero hours", "P73W3 now"); mk("deact untouched", "P73W4 untouched"); mk("deact edited", "P73W4 edited")
    mk("trig back", "P73W5 back")
    STATE.write_text(json.dumps(ids, indent=1) + "\n")
    say("stop", update("Opportunity", ids["create stops matching"], Name="no P73W1 stop"))
    for k, p in (("create stops then matches", "P73W1 back"), ("trig back", "P73W5 back")):
        update("Opportunity", ids[k], Name="no " + p); update("Opportunity", ids[k], Name=p)
    say("delete", subprocess.run(["sf", "data", "delete", "record", "-o", ORG, "-s", "Opportunity", "-i", ids["create deleted"]], capture_output=True).returncode)
    say("move", update("Opportunity", ids["date moved"], CloseDate="2027-08-15"))
    check()
def check():
    ids = json.loads(STATE.read_text())
    with ThreadPoolExecutor(4) as ex:
        for k, v in zip(ids, ex.map(lambda i: get("Opportunity", i, "Name", "NextStep", "CloseDate", "LastModifiedDate", "LastModifiedById"), ids.values())): say(k, v)
if __name__ == "__main__":
    try: {"start": start, "check": check, "off": lambda: off(OBJ)}[sys.argv[1]]()
    finally: (HERE / "results" / f"run_timed_{sys.argv[1]}.json").write_text(json.dumps(LOG, indent=1) + "\n")
