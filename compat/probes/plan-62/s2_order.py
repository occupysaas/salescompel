# Item 2, second round: which order several failing rules come back in.
# s1 showed field-located errors before top-of-page ones. These six rules
# separate four candidate orders (name, message, field, creation).
import common as c

C = "Contact"
P = c.sobj(C)

e = c.rule("E_Field", "ISBLANK(Phone)", "z: Phone (E).", "Phone")
m = c.rule("M_Top", "ISBLANK(Email)", "b: top (M).")
cf = c.rule("C_Field", "ISBLANK(Title)", "m: Title (C).", "Title")
q = c.rule("Q_Top", "ISBLANK(Email)", "a: top (Q).")
k = c.rule("K_Field", "ISBLANK(Department)", "a: Department (K).", "Department")
a = c.rule("A_Top", "ISBLANK(Email)", "y: top (A).")
order = [e, m, cf, q, k, a]          # creation order
for r in order:
    c.deploy_ok(C, [r])
v = c.rule_view(order)
c.case("multi-order", C, v, "POST", P, {"LastName": "P62 Multi Order"},
       note="rules created one per deploy in the listed order")
c.destroy_rules(C, order)
