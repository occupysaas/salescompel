"""Check-only: Literal updates of checkboxes."""
from concurrent.futures import ThreadPoolExecutor
from wf import deploy, upd, rule, crit, FU
def one(c):
    n, obj, f, v = c
    body = [upd("P73_Cb", f, value=v), rule("P73 Cb", "onCreateOnly", crit(f"{obj}.{N[obj]}", "equals", "P73"), FU("P73_Cb"), active=False)]
    return c, deploy("checkbox_" + n, False, {obj: body})
N = {"Lead": "LastName", "Opportunity": "Name"}
cases = [("donotcall_1", "Lead", "DoNotCall", "1"), ("optout_1", "Lead", "HasOptedOutOfEmail", "1"), ("optout_true", "Lead", "HasOptedOutOfEmail", "true"), ("taskreminder_1", "Opportunity", "IsPrivate", "1")]
with ThreadPoolExecutor(4) as p:
    for c, r in p.map(one, cases): print(c, r)
