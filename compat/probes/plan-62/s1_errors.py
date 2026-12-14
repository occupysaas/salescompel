# Items 1, 2 and 8: error bodies, several failing rules, no-op updates.
import common as c

C = "Contact"
P = c.sobj(C)

# Fixture made before any rule exists: a Contact with no Phone and no Title.
fx = c.create(C, {"LastName": "P62 Fixture One"})
fx_setup = {"existing": {"LastName": "P62 Fixture One", "Phone": None, "Title": None}}

# --- item 1: one rule, field-located then top-of-page ---
field_rule = c.rule("Phone_Required", "ISBLANK(Phone)", "Phone is required for every contact.", "Phone")
c.deploy_ok(C, [field_rule])
v = c.rule_view([field_rule])
c.case("error-field", C, v, "POST", P, {"LastName": "P62 Error Field"})
c.case("error-field-update", C, v, "PATCH", P + "/" + fx, {"Title": "Buyer"}, setup=fx_setup)
c.case("error-field-pass", C, v, "POST", P, {"LastName": "P62 Error Field Pass", "Phone": "555-0100"})

# --- item 8: rules on an update that changes nothing ---
c.case("noop-update", C, v, "PATCH", P + "/" + fx, {"LastName": "P62 Fixture One"}, setup=fx_setup,
       note="same value as stored; the existing row already breaks the rule")
c.case("noop-update-empty", C, v, "PATCH", P + "/" + fx, {}, setup=fx_setup,
       note="empty body")
c.destroy_rules(C, [field_rule])

top_rule = c.rule("Phone_Required_Top", "ISBLANK(Phone)", "Phone is required (top of page).")
c.deploy_ok(C, [top_rule])
v = c.rule_view([top_rule])
c.case("error-top", C, v, "POST", P, {"LastName": "P62 Error Top"})
c.case("error-top-update", C, v, "PATCH", P + "/" + fx, {"Title": "Buyer"}, setup=fx_setup)
c.destroy_rules(C, [top_rule])

# Message with markup and ampersand, returned verbatim?
markup = c.rule("Markup_Message", "ISBLANK(Phone)", "<b>Close</b> & date \"quoted\"", "Phone")
c.deploy_ok(C, [markup])
c.case("error-message-markup", C, c.rule_view([markup]), "POST", P, {"LastName": "P62 Markup"})
c.destroy_rules(C, [markup])

# --- item 2: several failing rules; deployed one at a time so creation
# order (Zeta, Alpha, Mid, Beta) differs from name order ---
zeta = c.rule("Zeta_Title", "ISBLANK(Title)", "Zeta: Title is required.", "Title")
alpha = c.rule("Alpha_Top", "ISBLANK(Department)", "Alpha: Department is required (top).")
mid = c.rule("Mid_Phone", "ISBLANK(Phone)", "Mid: Phone is required.", "Phone")
beta = c.rule("Beta_Title_Too", "ISBLANK(Title)", "Beta: Title again.", "Title")
for r in (zeta, alpha, mid, beta):
    c.deploy_ok(C, [r])
v = c.rule_view([zeta, alpha, mid, beta])
c.case("multi-all-fail", C, v, "POST", P, {"LastName": "P62 Multi All"})
c.case("multi-some-fail", C, v, "POST", P, {"LastName": "P62 Multi Some", "Phone": "555-0101"},
       note="Phone set, so Mid_Phone passes")
c.case("multi-update", C, v, "PATCH", P + "/" + fx, {"Email": "p62.fixture@example.com"}, setup=fx_setup)
c.destroy_rules(C, [zeta, alpha, mid, beta])

# noop-update with a rule that only fires on change, for contrast
chg = c.rule("Title_Locked", "ISCHANGED(Title)", "Title can't change.", "Title")
c.deploy_ok(C, [chg])
c.case("noop-update-ischanged", C, c.rule_view([chg]), "PATCH", P + "/" + fx, {"Title": None},
       setup=fx_setup, note="Title stays blank")
c.destroy_rules(C, [chg])

c.delete(C, fx)
