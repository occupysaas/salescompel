# Item 3: ISNEW, ISCHANGED and PRIORVALUE on create and update.
import common as c

C = "Contact"
P = c.sobj(C)
F = ["LastName", "Title", "LeadSource", "Department"]


def fixture(title=None, source=None):
    f = {"LastName": "P62 Write Fixture"}
    if title is not None:
        f["Title"] = title
    if source is not None:
        f["LeadSource"] = source
    return c.create(C, f), None


# --- ISNEW ---
r = c.rule("IsNew_Title", "AND(ISNEW(), ISBLANK(Title))", "New contacts need a Title.", "Title")
fx, setup = fixture()            # created before the rule
c.deploy_ok(C, [r])
v = c.rule_view([r])
c.case("isnew-create", C, v, "POST", P, {"LastName": "P62 IsNew"})
c.case("isnew-update", C, v, "PATCH", P + "/" + fx, {"Department": "Ops"}, before=F,
       note="existing row has blank Title; ISNEW() is false on update")
c.destroy_rules(C, [r])
c.delete(C, fx)

# --- ISCHANGED ---
r = c.rule("Title_Locked", "ISCHANGED(Title)", "Title can't change.", "Title")
fxa, sa = fixture(title="Buyer")
fxb, sb = fixture()
c.deploy_ok(C, [r])
v = c.rule_view([r])
c.case("ischanged-create", C, v, "POST", P, {"LastName": "P62 IsChanged", "Title": "Buyer"},
       note="ISCHANGED on create")
c.case("ischanged-same", C, v, "PATCH", P + "/" + fxa, {"Title": "Buyer"}, before=F)
c.case("ischanged-case", C, v, "PATCH", P + "/" + fxa, {"Title": "BUYER"}, before=F,
       note="only letter case differs")
c.case("ischanged-value", C, v, "PATCH", P + "/" + fxa, {"Title": "Seller"}, before=F)
c.case("ischanged-to-blank", C, v, "PATCH", P + "/" + fxa, {"Title": None}, before=F)
c.case("ischanged-blank-to-value", C, v, "PATCH", P + "/" + fxb, {"Title": "Buyer"}, before=F)
c.case("ischanged-blank-to-blank", C, v, "PATCH", P + "/" + fxb, {"Title": None}, before=F)
c.case("ischanged-blank-to-empty", C, v, "PATCH", P + "/" + fxb, {"Title": ""}, before=F,
       note="empty string sent for a blank field")
c.destroy_rules(C, [r])

r = c.rule("Source_Locked", "ISCHANGED(LeadSource)", "Lead Source can't change.", "LeadSource")
fxp, sp = fixture(source="Web")
c.deploy_ok(C, [r])
v = c.rule_view([r])
c.case("ischanged-picklist-same", C, v, "PATCH", P + "/" + fxp, {"LeadSource": "Web"}, before=F)
c.case("ischanged-picklist-value", C, v, "PATCH", P + "/" + fxp, {"LeadSource": "Other"}, before=F)
c.destroy_rules(C, [r])

# --- PRIORVALUE ---
r = c.rule("Prior_Title_X", 'PRIORVALUE(Title) = "X"', "Title was X.", "Title")
fxx, sx = fixture(title="X")
c.deploy_ok(C, [r])
v = c.rule_view([r])
c.case("priorvalue-update", C, v, "PATCH", P + "/" + fxx, {"Title": "Y"}, before=F,
       note="prior value X")
c.case("priorvalue-on-create", C, v, "POST", P, {"LastName": "P62 Prior Create", "Title": "X"},
       note="fails only if PRIORVALUE returns the new value on create")
c.case("priorvalue-on-create-other", C, v, "POST", P, {"LastName": "P62 Prior Create 2", "Title": "Y"})
c.destroy_rules(C, [r])

r = c.rule("Prior_Title_Blank", "ISBLANK(PRIORVALUE(Title))", "Prior Title was blank.", "Title")
c.deploy_ok(C, [r])
v = c.rule_view([r])
c.case("priorvalue-on-create-blank", C, v, "POST", P, {"LastName": "P62 Prior Blank", "Title": "X"},
       note="fails only if PRIORVALUE returns blank on create")
c.case("priorvalue-update-from-blank", C, v, "PATCH", P + "/" + fxb, {"Title": "Z"}, before=F)
c.destroy_rules(C, [r])

r = c.rule("Prior_Source", 'TEXT(PRIORVALUE(LeadSource)) = "Web"', "Lead Source was Web.", "LeadSource")
c.deploy_ok(C, [r])
v = c.rule_view([r])
c.case("priorvalue-picklist", C, v, "PATCH", P + "/" + fxp, {"LeadSource": "Other"}, before=F)
c.destroy_rules(C, [r])

r = c.rule("Prior_Source_Pick", 'ISPICKVAL(PRIORVALUE(LeadSource), "Web")', "Lead Source was Web.", "LeadSource")
c.deploy_ok(C, [r])
v = c.rule_view([r])
c.case("priorvalue-picklist-ispickval", C, v, "PATCH", P + "/" + fxp, {"LeadSource": "Partner Referral"},
       before=F)
c.destroy_rules(C, [r])

for rid in (fxa, fxb, fxp, fxx):
    c.delete(C, rid)
