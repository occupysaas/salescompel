"""Finishes `run.py related`: moves a matching record to another account, then deactivates every P73 rule except the timed ones."""
import run
from run import *
ids = [r["Id"] for r in soql("SELECT Id FROM Account WHERE Name IN ('P73R one','P73R two') ORDER BY CreatedDate DESC LIMIT 2")]
p = create("Opportunity", Name="P73Rp", AccountId=ids[0], **OPP); update("Opportunity", p, AccountId=ids[1])
say("moved to another account while matching", get("Opportunity", p, "NextStep"))
NX = upd("P73_Off", "NextStep", value="off")
use("related_off", {"Account": [NX.replace("NextStep", "Description"), rule("P73 Roll", "onCreateOnly", crit("Account.Name", "equals", "P73 off"), FU("P73_Off"), active=False)],
  "Opportunity": [NX] + [rule(n, "onCreateOnly", NAME("P73 off"), FU("P73_Off"), active=False) for n in ("P73 Amount", "P73 Valid", "P73 Parent", "P73 Eab", "P73 Eba")]})
