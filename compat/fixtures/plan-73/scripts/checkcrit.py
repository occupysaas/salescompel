"""Check-only: which values a checkbox criterion takes."""
from concurrent.futures import ThreadPoolExecutor
from wf import deploy, upd, rule, crit, FU
def one(v):
    body = [upd("P73_Cc", "Description", value="x"), rule("P73 Cc", "onCreateOnly", crit("Lead.DoNotCall", "equals", v), FU("P73_Cc"), active=False)]
    r = deploy("checkcrit_" + v, False, {"Lead": body}); return v, r["status"], [f["problem"] for f in r["failures"]]
with ThreadPoolExecutor(4) as p:
    for r in p.map(one, ("True", "true", "1", "0")): print(r, flush=True)
