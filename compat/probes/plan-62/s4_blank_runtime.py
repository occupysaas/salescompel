# Items 4 and 5: blank numbers and text in rules; runtime errors in a rule.
# Opportunity hosts these because it has a standard currency field (Amount).
import common as c

O = "Opportunity"
P = c.sobj(O)
BASE = {"Name": "P62 Opp", "StageName": "Prospecting", "CloseDate": "2027-01-31"}


def opp(**kw):
    b = dict(BASE)
    b.update(kw)
    return b


# --- item 4: blanks. All rules are active together; each message names
# its rule, so one save shows which conditions were true. ---
blank = [
    c.rule("B01_Lt_Zero", "Amount < 0", "B01 Amount < 0"),
    c.rule("B02_Not_Ge_Zero", "NOT(Amount >= 0)", "B02 NOT(Amount >= 0)"),
    c.rule("B03_IsBlank", "ISBLANK(Amount)", "B03 ISBLANK(Amount)"),
    c.rule("B04_IsNull", "ISNULL(Amount)", "B04 ISNULL(Amount)"),
    c.rule("B05_Eq_Zero", "Amount = 0", "B05 Amount = 0"),
    c.rule("B06_Plus_One", "Amount + 1 = 1", "B06 Amount + 1 = 1"),
    c.rule("B07_Ne_Five", "Amount <> 5", "B07 Amount <> 5"),
    c.rule("B08_Text_Eq_Empty", 'NextStep = ""', 'B08 NextStep = ""'),
    c.rule("B09_Len_Zero", "LEN(NextStep) = 0", "B09 LEN(NextStep) = 0"),
    c.rule("B10_Text_Ne_X", 'NextStep <> "x"', 'B10 NextStep <> "x"'),
    c.rule("B11_Closed_Won_No_Step",
           'AND(ISPICKVAL(StageName, "Closed Won"), ISBLANK(NextStep))',
           "B11 Closed Won needs a next step", "NextStep"),
    c.rule("B12_Blankvalue", "BLANKVALUE(Amount, -1) < 0", "B12 BLANKVALUE(Amount, -1) < 0"),
]
c.deploy_ok(O, blank)
v = c.rule_view(blank)
c.case("blank-amount-blank", O, v, "POST", P, opp(), note="Amount and NextStep blank")
c.case("blank-amount-zero", O, v, "POST", P, opp(Amount=0, NextStep="x"))
c.case("blank-amount-five", O, v, "POST", P, opp(Amount=5, NextStep="x"),
       note="control: no rule should fire")
c.case("blank-closed-won", O, v, "POST", P, opp(Amount=5, StageName="Closed Won"),
       note="B11 and the NextStep text rules")
c.destroy_rules(O, blank)

# --- item 5: runtime errors ---
div = c.rule("R_Div_Amount", "100 / Amount > 1", "R: 100 / Amount > 1", "Amount")
c.deploy_ok(O, [div])
v = c.rule_view([div])
c.case("runtime-div-zero", O, v, "POST", P, opp(Amount=0))
c.case("runtime-div-blank", O, v, "POST", P, opp())
c.case("runtime-div-control", O, v, "POST", P, opp(Amount=50), note="100/50 = 2 > 1, fires")
c.destroy_rules(O, [div])

lit = c.rule("R_Div_Literal", "1/0 > 0", "R: 1/0 > 0")
out = c.deploy(O, [lit])
st, ok = c.deploy_status(out)
c.capture("runtime-literal-deploy", O, c.rule_view([lit]),
          {"method": "DEPLOY", "path": "ValidationRule", "body": c.rule_xml(lit)},
          None, {"status": st, "success": ok, "componentFailures": c.deploy_failures(out)},
          kind="deploy")
if ok:
    c.case("runtime-literal", O, c.rule_view([lit]), "POST", P, opp(Amount=5))
    c.destroy_rules(O, [lit])

sq = c.rule("R_Sqrt", "SQRT(Amount) > 1", "R: SQRT(Amount) > 1")
val = c.rule("R_Value", "VALUE(NextStep) > 0", "R: VALUE(NextStep) > 0")
other = c.rule("R_Other", "Amount < 0", "R: Amount < 0 (plain)")
c.deploy_ok(O, [sq, val, other])
v = c.rule_view([sq, val, other])
c.case("runtime-sqrt-negative", O, v, "POST", P, opp(Amount=-4, NextStep="7"),
       note="SQRT of a negative; R_Other also true")
c.case("runtime-value-text", O, v, "POST", P, opp(Amount=4, NextStep="abc"),
       note="VALUE of non-numeric text; SQRT(4) = 2 > 1 also true")
c.destroy_rules(O, [sq, val, other])

div2 = c.rule("R_Div_Amount", "100 / Amount > 1", "R: 100 / Amount > 1", "Amount")
plain = c.rule("R_Plain_Top", "ISBLANK(NextStep)", "R: NextStep blank (plain)")
c.deploy_ok(O, [div2, plain])
c.case("runtime-with-other-rule", O, c.rule_view([div2, plain]), "POST", P, opp(Amount=0),
       note="division by zero in one rule while another plain rule is true")
c.destroy_rules(O, [div2, plain])
