# Items 3 (compile error in a formula field) and 7 (deploy-time errors),
# a referenced custom field, and the order of rules on retrieve.
import glob
import json
import os
import re
import shutil
import subprocess

import common as c

C = "Contact"
O = "Opportunity"


def deploy_case(case_id, obj, rules=(), fields=(), dry=False, note=None):
    out = c.deploy(obj, list(rules), list(fields), dry=dry)
    st, ok = c.deploy_status(out)
    req = {"method": "DEPLOY" + (" (check only)" if dry else ""),
           "path": "ValidationRule" if rules else "CustomField",
           "body": "".join(c.rule_xml(r) for r in rules) + "".join(x for _, x in fields)}
    c.capture(case_id, obj, c.rule_view(rules), req, None,
              {"status": st, "success": ok, "componentFailures": c.deploy_failures(out)},
              kind="deploy", note=note)
    return ok


def bad(case_id, formula, display=None, active=True, note=None):
    r = c.rule("P62_Bad", formula, "Bad rule.", display, active)
    if deploy_case(case_id, C, [r], note=note):
        c.destroy_rules(C, [r])


# --- item 7: invalid rules ---
bad("deploy-syntax-missing-paren", "AND(ISBLANK(Phone)")
bad("deploy-syntax-extra-paren", "ISBLANK(Phone))")
bad("deploy-unknown-field", "ISBLANK(NoSuchField__c)")
bad("deploy-unknown-standard-field", "ISBLANK(Phonee)")
bad("deploy-unknown-function", "FOO(Phone)")
bad("deploy-wrong-type-result", "Phone", note="formula is Text, rule needs a Boolean")
bad("deploy-wrong-type-operand", "Phone > 5")
bad("deploy-wrong-type-argument", 'ISPICKVAL(Title, "x")')
bad("deploy-picklist-bare", 'LeadSource = "Web"')
bad("deploy-priorvalue-picklist-bare", 'PRIORVALUE(LeadSource) = "Web"')
bad("deploy-bad-display-field", "ISBLANK(Phone)", display="NoSuchField__c")
bad("deploy-inactive-invalid", "AND(ISBLANK(Phone)", active=False,
    note="inactive rule with a syntax error")
bad("deploy-global-user", '$User.Username = "nobody@example.invalid"',
    note="globals are Plan 64; recorded to show the deploy is accepted")
bad("deploy-isnew-in-rule", "AND(ISNEW(), ISBLANK(Phone))", note="control: valid in a rule")

# --- item 3: ISNEW / ISCHANGED / PRIORVALUE in a formula field (check only) ---
for cid, fname, ftype, formula in (
    ("isnew-in-field", "P62_IsNew__c", "Checkbox", "ISNEW()"),
    ("isnew-in-field-ischanged", "P62_IsChg__c", "Checkbox", "ISCHANGED(Name)"),
    ("isnew-in-field-priorvalue", "P62_Prior__c", "Text", "PRIORVALUE(Name)"),
):
    xml = c.field_xml(fname, fname[:-3].replace("_", " "), ftype, formula)
    deploy_case(cid, O, fields=[(fname, xml)], dry=True,
                note="formula field, check-only deploy on Opportunity")

# --- item 7: deleting / retyping a custom field a rule references ---
NUM = c.field_xml("P62_Ref__c", "P62 Ref", "Number",
                  extra="    <precision>10</precision>\n    <scale>0</scale>")
TXT = c.field_xml("P62_Ref__c", "P62 Ref", "Text", extra="    <length>40</length>")
ok = c.deploy(O, fields=[("P62_Ref__c", NUM)])
if c.deploy_status(ok)[1]:
    ref = c.rule("P62_Ref_Rule", "P62_Ref__c < 0", "Ref must not be negative.", "P62_Ref__c")
    c.deploy_ok(O, [ref])
    out = c.destroy([("CustomField", "Opportunity.P62_Ref__c")], check=False)
    c.capture("deploy-delete-referenced", O, c.rule_view([ref]),
              {"method": "DEPLOY", "path": "destructiveChanges",
               "body": "CustomField: Opportunity.P62_Ref__c"}, None,
              {"status": c.deploy_status(out)[0], "success": c.deploy_status(out)[1],
               "componentFailures": c.deploy_failures(out)}, kind="deploy")
    deploy_case("deploy-retype-referenced", O, fields=[("P62_Ref__c", TXT)],
                note="Number to Text while P62_Ref_Rule reads it")
    c.destroy_rules(O, [ref])
    c.destroy([("CustomField", "Opportunity.P62_Ref__c")])
else:
    c.capture("deploy-delete-referenced", O, [],
              {"method": "DEPLOY", "path": "CustomField", "body": NUM}, None,
              {"status": c.deploy_status(ok)[0], "success": False,
               "componentFailures": c.deploy_failures(ok)}, kind="deploy",
              note="unobserved: the custom field could not be created")

# --- retrieve order ---
zeta = c.rule("Zeta_Order", "ISBLANK(Title)", "Zeta.", "Title")
alpha = c.rule("Alpha_Order", "ISBLANK(Email)", "Alpha.")
mid = c.rule("Mid_Order", "ISBLANK(Phone)", "<b>Mid</b> & co", "Phone")
for r in (zeta, alpha, mid):
    c.deploy_ok(C, [r])
d = os.path.join(c.WORK, "retrieve")
shutil.rmtree(d, ignore_errors=True)
rp = subprocess.run(["sf", "project", "retrieve", "start", "-o", c.ALIAS, "--json",
                     "-m", "CustomObject:Contact", "--target-metadata-dir", d, "--unzip"],
                    capture_output=True, text=True, cwd=c.WORK, check=True)
retrieved = (json.loads(rp.stdout).get("result") or {}).get("status")
objs = glob.glob(os.path.join(d, "**", "Contact.object"), recursive=True)
xml = open(objs[0]).read()
blocks = re.findall(r"<validationRules>(.*?)</validationRules>", xml, re.S)
order = [re.search(r"<fullName>(.*?)</fullName>", b).group(1) for b in blocks]
mid_xml = next(b for b in blocks if "<fullName>Mid_Order</fullName>" in b)
child_order = []
for m in re.finditer(r"^    <([A-Za-z]+)>", xml, re.M):
    if not child_order or child_order[-1] != m.group(1):
        child_order.append(m.group(1))
c.capture("retrieve-order", C, c.rule_view([zeta, alpha, mid]),
          {"method": "RETRIEVE", "path": "CustomObject:Contact", "body": None}, None,
          {"validationRules": order,
           "childElementOrder": child_order,
           "midOrderXml": "<validationRules>" + mid_xml + "</validationRules>"},
          kind="retrieve", outcome=retrieved, note="rules created in the order Zeta, Alpha, Mid")
c.destroy_rules(C, [zeta, alpha, mid])
