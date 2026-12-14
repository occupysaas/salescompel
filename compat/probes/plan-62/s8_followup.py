# Follow-ups from s7: a type change on a referenced field with no records
# holding a value, and PRIORVALUE on a bare picklist (it deploys).
import common as c

C = "Contact"
O = "Opportunity"

NUM = c.field_xml("P62_Ref2__c", "P62 Ref2", "Number",
                  extra="    <precision>10</precision>\n    <scale>0</scale>")
NUM2 = c.field_xml("P62_Ref2__c", "P62 Ref2", "Number",
                   extra="    <precision>12</precision>\n    <scale>2</scale>")
TXT = c.field_xml("P62_Ref2__c", "P62 Ref2", "Text", extra="    <length>40</length>")
c.deploy_ok(O, fields=[("P62_Ref2__c", NUM)])
ref = c.rule("P62_Ref2_Rule", "P62_Ref2__c < 0", "Ref2 must not be negative.", "P62_Ref2__c")
c.deploy_ok(O, [ref])
for cid, xml, note in (
    ("deploy-retype-referenced-empty", TXT, "Number to Text; no Opportunity records exist"),
    ("deploy-rescale-referenced", NUM2, "Number(10,0) to Number(12,2) while the rule reads it"),
):
    out = c.deploy(O, fields=[("P62_Ref2__c", xml)])
    st, ok = c.deploy_status(out)
    c.capture(cid, O, c.rule_view([ref]), {"method": "DEPLOY", "path": "CustomField", "body": xml}, None,
              {"status": st, "success": ok, "componentFailures": c.deploy_failures(out)},
              kind="deploy", note=note)
# Retype after the rule is gone, as a control for the first case.
c.destroy_rules(O, [ref])
out = c.deploy(O, fields=[("P62_Ref2__c", TXT)])
st, ok = c.deploy_status(out)
c.capture("deploy-retype-unreferenced", O, [], {"method": "DEPLOY", "path": "CustomField", "body": TXT}, None,
          {"status": st, "success": ok, "componentFailures": c.deploy_failures(out)},
          kind="deploy", note="control: same change with no rule")
c.destroy([("CustomField", "Opportunity.P62_Ref2__c")])

# PRIORVALUE on a bare picklist compared to text deploys; does it evaluate?
fx = c.create(C, {"LastName": "P62 Prior Pick", "LeadSource": "Web"})
r = c.rule("Prior_Pick_Bare", 'PRIORVALUE(LeadSource) = "Web"', "Bare prior picklist was Web.", "LeadSource")
c.deploy_ok(C, [r])
c.case("priorvalue-picklist-bare", C, c.rule_view([r]), "PATCH", c.sobj(C) + "/" + fx,
       {"LeadSource": "Other"}, before=["LastName", "LeadSource"])
c.destroy_rules(C, [r])
c.delete(C, fx)
